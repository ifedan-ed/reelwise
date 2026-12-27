import Foundation
import Observation
import UIKit
import MovieNightKit
import MovieNightPlayback

/// The films and episodes saved on this phone ("Save offline"): the list,
/// and the downloading.
///
/// The rules (what to fetch next, what to do after trouble) and the files
/// are MovieNightKit's (Saved.swift). Here is what needs iOS: a background
/// URLSession, so the system goes on downloading while the app is in the
/// background, the phone is locked or the app was closed by the system, and
/// starts it again when there is something to do. All the missing parts of
/// one film are asked for at once, so iOS needn't start the app for each;
/// the server makes them in order, and a later one waits there for its turn.
/// One film after another.
///
/// Each profile sees, fetches and plays only its own copies; another
/// profile's wait until it is back.
@MainActor
@Observable
final class SavedFilms: NSObject {
    static let shared = SavedFilms()
    nonisolated static let shelf = SavedShelf(root: FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        .appendingPathComponent("Saved", isDirectory: true))

    /// Every copy on this phone, whoever's.
    private(set) var all: [SavedCopy] = []
    /// The copy being fetched, how far it is, and whether the server asked to wait.
    private(set) var activeId: String?
    private(set) var percent = 0
    private(set) var waitsForServer = false
    /// Parts may come over mobile data too.
    private(set) var mobileData = UserDefaults.standard.bool(forKey: "saved.mobile")

    private struct Owner: Equatable { var server: String; var profile: Int }
    /// The download of one part, and the bytes it has.
    private struct Running { var tag: PartTag; var task: URLSessionTask; var received: Int64 = 0 }
    private var owner: Owner?
    @ObservationIgnored private weak var model: AppModel?
    // Of the copy being fetched, by part: the downloads, the parts waiting
    // beside the film, and when one that failed may be asked for again.
    @ObservationIgnored private var running: [Int: Running] = [:]
    @ObservationIgnored private var kept: Set<Int> = []
    @ObservationIgnored private var notBefore: [Int: Date] = [:]
    @ObservationIgnored private var working = false
    @ObservationIgnored private var again = false
    @ObservationIgnored private var hold = UIBackgroundTaskIdentifier.invalid
    /// The system's "all done" for a start in the background: called once
    /// what is next has been asked for.
    @ObservationIgnored private var backgroundDone: (() -> Void)?
    @ObservationIgnored private var eventsOver = false
    @ObservationIgnored private var completing: Set<String> = []

    nonisolated static let sessionId = "com.example.movienight.saved"
    @ObservationIgnored private lazy var session: URLSession = {
        let c = URLSessionConfiguration.background(withIdentifier: Self.sessionId)
        c.sessionSendsLaunchEvents = true
        c.isDiscretionary = false
        // Over HTTP/2 one connection carries all the parts; over HTTP/1.1
        // the later ones then wait here, in order, not on the server.
        c.httpMaximumConnectionsPerHost = 1
        // The server may be converting: the bytes come in bursts. A part
        // waiting for its turn gets a few every 30 seconds.
        c.timeoutIntervalForRequest = 300
        c.urlCache = nil
        return URLSession(configuration: c, delegate: self, delegateQueue: nil)
    }()

    // ------------------------------------------------------------ whose

    /// At launch: what is on the phone, and the downloads the system may
    /// still be doing from before.
    func attach(_ model: AppModel) {
        self.model = model
        all = Self.shelf.load()
        for c in all { Self.shelf.tidy(c) }
        working = true
        Task {
            let tasks = await session.allTasks.filter { $0.state != .completed } // a finished one's news is on the way
            let goOn = SavedCopy.goOn(tasks.map { PartTag($0.taskDescription) }, copies: all) { Set(Self.shelf.kept($0).keys) }
            // One film at a time: this profile's first unfinished one.
            let film = mine.first { $0.state == .saving }?.id
            for (t, stays) in zip(tasks, goOn) {
                guard stays, let tag = PartTag(t.taskDescription), tag.copy == film else { t.cancel(); continue }
                running[tag.part] = Running(tag: tag, task: t, received: t.countOfBytesReceived)
                notBefore[tag.part] = t.earliestBeginDate
                if t.state == .suspended { t.resume() }
            }
            activeId = film
            working = false
            pump()
        }
    }

    /// The profile in use changed (nil: signed out).
    func use(server: String, profile: Int?) {
        let now = profile.map { Owner(server: server, profile: $0) }
        guard now != owner else { return }
        owner = now
        pump()
    }

    /// This profile's copies, oldest first.
    var mine: [SavedCopy] {
        guard let owner else { return [] }
        return all.filter { $0.belongs(server: owner.server, profile: owner.profile) }
    }

    func copy(media: String, tmdbId: Int, season: Int?, episode: Int?) -> SavedCopy? {
        mine.first { $0.isOf(media: media, tmdbId: tmdbId, season: season, episode: episode) }
    }

    private func copy(_ id: String) -> SavedCopy? { all.first { $0.id == id } }

    /// Changes a copy and notes it on the phone.
    private func change(_ id: String, _ f: (inout SavedCopy) -> Void) {
        guard let i = all.firstIndex(where: { $0.id == id }) else { return }
        f(&all[i])
        try? Self.shelf.write(all[i])
    }

    // ------------------------------------------------------------ saving and removing

    /// What the server offers for a title, with a smaller quality or its own.
    func ask(media: String, tmdbId: Int, season: Int?, episode: Int?, quality: String?, replace: String? = nil) async throws -> SaveOut {
        guard let api = model?.api else { throw APIError.noConnection }
        return try await api.post(API.titlePath(media, tmdbId) + "/save",
                                  SaveIn(caps: Caps.saving(), season: season, episode: episode, quality: quality, replace: replace))
    }

    /// Why a copy of this size can't be saved now; nil: there is room.
    func noRoom(size: Int64, parts: Int) -> String? {
        // What the unfinished ones still need; their parts here are paid for.
        let queued = all.filter { $0.state == .saving }.reduce(Int64(0)) { sum, c in
            sum + max(0, c.size - c.have - Self.shelf.kept(c).values.reduce(0, +))
        }
        let needs = SaveRules.room(size: size, parts: parts) + queued
        let free = Self.free
        guard free < needs else { return nil }
        return "This needs \(Self.bytes(needs)) and this phone has \(Self.bytes(free)) free."
    }

    static var free: Int64 {
        let home = URL(fileURLWithPath: NSHomeDirectory())
        return (try? home.resourceValues(forKeys: [.volumeAvailableCapacityForImportantUsageKey]))?.volumeAvailableCapacityForImportantUsage ?? .max
    }

    static func bytes(_ n: Int64) -> String { n.formatted(.byteCount(style: .file)) }

    /// Starts a copy, after the ones already waiting.
    func add(_ answer: SaveOut, _ t: SaveTarget, quality: String?) throws {
        guard let me = model?.me, let owner, owner.profile == me.profile.id else { return }
        if let old = copy(media: t.media, tmdbId: t.tmdbId, season: t.season, episode: t.episode) { remove(old.id) }
        // The page's own details, without what only the title page shows.
        var info = t.info
        info?.seasons = []
        let cast = info?.cast ?? []
        info?.cast = Array(cast.prefix(20))
        let c = SavedCopy(server: owner.server, account: me.user, profile: owner.profile, media: t.media, tmdbId: t.tmdbId,
                          season: t.season, episode: t.episode, title: t.title, episodeName: t.episodeInfo?.name, year: t.info?.year,
                          poster: t.info?.poster, still: t.episodeInfo?.still, info: info, episodeInfo: t.episodeInfo,
                          quality: quality, answer: answer)
        try Self.shelf.create(c)
        all.append(c)
        Task { await fetchExtras(c.id) }
        pump()
    }

    func retry(_ id: String) {
        change(id) { $0.retry() }
        pump()
    }

    func remove(_ id: String) {
        all.removeAll { $0.id == id }
        if activeId == id { stopTasks() }
        Self.shelf.remove(id)
        pump()
    }

    /// How many copies signing out would remove: the account's, all its profiles'.
    func count(server: String, account: String?) -> Int { all.filter { $0.server == server && (account == nil || $0.account == account) }.count }

    func removeAll(server: String, account: String?) {
        for c in all where c.server == server && (account == nil || c.account == account) { remove(c.id) }
    }

    func setMobileData(_ on: Bool) {
        mobileData = on
        UserDefaults.standard.set(on, forKey: "saved.mobile")
        stopTasks() // asked for again, as now allowed
        pump()
    }

    // ------------------------------------------------------------ fetching

    /// Online again, or the app is back: what waited goes on.
    func wake() {
        pump()
        for c in mine where c.state == .done && c.extraTries < 5 && !missing(c).isEmpty { complete(c.id) }
    }

    /// Does what is next until the parts are on their way or nothing is left.
    private func pump() {
        guard !working else { again = true; return }
        working = true
        hold = UIApplication.shared.beginBackgroundTask(withName: "saved") { [weak self] in self?.letGo() }
        Task {
            repeat {
                again = false
                while await step() {}
            } while again
            working = false
            tellSystem()
            letGo()
        }
    }

    /// The system's time for this in the background is over, or not needed any more.
    private func letGo() {
        guard hold != .invalid else { return }
        UIApplication.shared.endBackgroundTask(hold)
        hold = .invalid
    }

    /// One thing for the first unfinished copy; true: there is more to do now.
    private func step() async -> Bool {
        guard let c = mine.first(where: { $0.state == .saving }) else {
            stopTasks()
            activeId = nil
            return false
        }
        if activeId != c.id { stopTasks(); activeId = c.id }
        kept = Set(Self.shelf.kept(c).keys)
        // Downloads under an old ticket, of an old version, or of a part that came.
        for (part, r) in running where !c.wants(r.tag) || kept.contains(part) {
            r.task.cancel()
            running[part] = nil
        }
        show(c)
        switch c.step(kept: kept) {
        case let .append(part):
            await append(c, part)
            return true
        case .finish:
            await finish(c)
            return true
        case let .ask(replace):
            return await renew(c, replace: replace)
        case let .fetch(parts):
            for part in parts where running[part] == nil {
                guard let url = model?.api.absolute(c.address(part: part)) else {
                    change(c.id) { $0.stop("The server's address for this film is broken.") }
                    return true
                }
                start(c.tag(part: part), url)
            }
            show(c)
            return false
        }
    }

    private func start(_ tag: PartTag, _ url: URL) {
        var req = URLRequest(url: url)
        req.setValue("movienight", forHTTPHeaderField: "X-Requested-With")
        req.allowsCellularAccess = mobileData
        let task = session.downloadTask(with: req)
        task.taskDescription = tag.text
        if let at = notBefore[tag.part], at > Date() { task.earliestBeginDate = at }
        running[tag.part] = Running(tag: tag, task: task)
        task.resume()
    }

    private func append(_ c: SavedCopy, _ part: Int) async {
        let shelf = Self.shelf, id = c.id, round = c.round, have = c.have
        do {
            let length = try await Task.detached(priority: .utility) { try shelf.append(id, part: part, round: round, have: have) }.value
            change(id) { $0.appended(length: length) }
        } catch is SavedShelf.Damaged {
            change(id) { $0.restart() }
        } catch {
            change(id) { $0.stop(SavedShelf.isFull(error) ? Self.full : "The film couldn't be written on this phone.") }
        }
        if let now = copy(id) { shelf.tidy(now) }
    }

    private func finish(_ c: SavedCopy) async {
        let shelf = Self.shelf, id = c.id
        do {
            if c.parts > 0 { try await Task.detached(priority: .utility) { try shelf.number(id) }.value }
            change(id) { $0.finish() }
            Task { await fetchExtras(id) }
        } catch {
            change(id) { $0.stop("The film couldn't be written on this phone.") }
        }
    }

    /// A new ticket for the same copy, or the copy anew.
    private func renew(_ c: SavedCopy, replace: String?) async -> Bool {
        do {
            let s = try await ask(media: c.media, tmdbId: c.tmdbId, season: c.season, episode: c.episode, quality: c.quality, replace: replace)
            change(c.id) { $0.answered(s) }
            if let now = copy(c.id) { Self.shelf.tidy(now) }
            return true
        } catch let e as APIError where !e.isOffline && e.status != 401 {
            var wait: Double?
            change(c.id) { wait = $0.failed(status: e.status, message: e.message) }
            // nil: stopped, and the next film's turn. 0: another question.
            guard let wait, wait > 0 else { return true }
            Task {
                try? await Task.sleep(for: .seconds(wait))
                pump()
            }
            return false
        } catch {
            return false // no connection: wake() goes on
        }
    }

    private func stopTasks() {
        for r in running.values { r.task.cancel() }
        running = [:]
        kept = []
        notBefore = [:]
    }

    private func show(_ c: SavedCopy) {
        let received = running.values.map(\.received)
        let p = Int(c.share(kept: kept, received: received) * 100)
        if p != percent { percent = p }
        let w = c.waits(kept: kept, received: received, notBefore: notBefore)
        if w != waitsForServer { waitsForServer = w }
    }

    private func tellSystem() {
        guard eventsOver, !working, let done = backgroundDone else { return }
        eventsOver = false
        backgroundDone = nil
        done()
    }

    /// AppDelegate: the system started the app for this session's news.
    func background(_ done: @escaping () -> Void) {
        eventsOver = false
        backgroundDone = done
        _ = session
    }

    static let full = "This phone is full. Make some room, then try again."

    // ------------------------------------------------------------ subtitles and pictures

    /// The files beside the film that aren't here yet.
    private func missing(_ c: SavedCopy) -> [(file: String, url: URL)] {
        guard let api = model?.api else { return [] }
        var out = c.subtitleFiles.compactMap { x in api.absolute(x.address).map { (file: x.file, url: $0) } }
        if let u = api.image(c.poster, size: "w342") { out.append((file: "poster", url: u)) }
        if let u = api.image(c.still, size: "w300") { out.append((file: "still", url: u)) }
        if let u = api.image(c.watch.backdrop, size: "w1280") { out.append((file: "backdrop", url: u)) }
        return out.filter { !Self.shelf.has(c.id, $0.file) }
    }

    /// One that doesn't come is asked for again at the end, then by wake().
    private func fetchExtras(_ id: String) async {
        guard let api = model?.api, let c = copy(id) else { return }
        for x in missing(c) {
            guard let data = try? await api.fetch(x.url), !data.isEmpty else { continue }
            try? data.write(to: Self.shelf.file(id, x.file), options: .atomic)
        }
    }

    /// A finished copy whose subtitles or pictures didn't all come: a new
    /// ticket, and those again.
    private func complete(_ id: String) {
        guard completing.insert(id).inserted, let c = copy(id) else { return }
        Task {
            defer { completing.remove(id) }
            do {
                let s = try await ask(media: c.media, tmdbId: c.tmdbId, season: c.season, episode: c.episode, quality: c.quality, replace: c.watch.ticket)
                change(id) { $0.refreshed(s) }
                await fetchExtras(id)
            } catch let e as APIError where !e.isOffline {
                change(id) { $0.extraTries += 1 }
            } catch {}
        }
    }

    // ------------------------------------------------------------ playing

    /// The finished copy of what is to be played, ready for the player,
    /// from the place this phone or a newer one elsewhere left; nil: it
    /// plays from the server.
    func playback(_ r: PlayRequest) async -> SavedPlayback? {
        guard let c = copy(media: r.media, tmdbId: r.tmdbId, season: r.season, episode: r.episode), c.state == .done,
              Self.shelf.has(c.id, "film.mp4") else { return nil }
        let at = r.fromStart || r.startAt != nil ? 0 : await place(c)
        return SavedPlayback(c, from: at, films: self)
    }

    /// Where a play of this copy starts. The server is given 3 seconds.
    func place(_ c: SavedCopy) async -> Double {
        guard let model, model.online else { return c.position }
        var path = API.titlePath(c.media, c.tmdbId) + "/saved-play"
        if let s = c.season, let e = c.episode { path += "?season=\(s)&episode=\(e)" }
        let other: SavedPlaceOut? = try? await model.api.get(path, timeout: 3)
        return c.place(other: other)
    }

    func canPlay(_ c: SavedCopy, _ n: WatchNext) -> Bool {
        model?.online == true || copy(media: c.media, tmdbId: c.tmdbId, season: n.season, episode: n.episode)?.state == .done
    }

    func moved(_ id: String, to position: Double, duration: Double) {
        change(id) { $0.moved(to: position, duration: duration) }
    }

    /// Kept here, and told to the server as soon as there is a connection.
    func stopped(_ id: String, viewing: String, at position: Double, duration: Double) {
        let now = Date()
        change(id) { $0.moved(to: position, duration: duration, now: now) }
        guard let c = copy(id) else { return }
        model?.send("POST", API.titlePath(c.media, c.tmdbId) + "/saved-play",
                    SavedPlayIn(id: viewing, season: c.season, episode: c.episode, positionS: position, durationS: duration,
                                creditsS: c.watch.creditsStart, at: now))
    }

    func chose(_ id: String, _ s: SubChoice?) { change(id) { $0.chose(s) } }

    /// An online subtitle's delay is the household's: the server gets it too.
    func delayed(_ id: String, _ onlineId: Int, by seconds: Double) {
        change(id) { $0.delayed(onlineId, by: seconds) }
        model?.send("PUT", "/api/v1/subtitles/\(onlineId)/delay", SubtitleDelayIn(delayS: seconds), key: "subdelay:\(onlineId)")
    }
}

// The session's own queue calls these.
extension SavedFilms: URLSessionDownloadDelegate {
    nonisolated func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didFinishDownloadingTo location: URL) {
        // The file is gone once this returns, so it is moved here. A refusal
        // comes as a "file" too (its sentence), and so does a café's sign-in page.
        guard let tag = PartTag(downloadTask.taskDescription), let r = downloadTask.response as? HTTPURLResponse,
              r.statusCode == 200, r.mimeType?.hasPrefix("video/") == true else { return }
        try? Self.shelf.keep(location, tag)
    }

    nonisolated func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        guard let tag = PartTag(task.taskDescription) else { return }
        let r = task.response as? HTTPURLResponse
        let end = PartEnd(tag: tag, task: task.taskIdentifier, status: error == nil ? r?.statusCode ?? 0 : 0,
                          retryAfter: r?.value(forHTTPHeaderField: "Retry-After").flatMap(Double.init),
                          cancelled: (error as? URLError)?.code == .cancelled,
                          full: error.map { SavedShelf.isFull($0) || Self.cantWrite($0) } ?? false)
        Task { @MainActor in self.ended(end) }
    }

    nonisolated func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didWriteData bytesWritten: Int64,
                                totalBytesWritten: Int64, totalBytesExpectedToWrite: Int64) {
        let task = downloadTask.taskIdentifier
        Task { @MainActor in self.progress(task, totalBytesWritten) }
    }

    nonisolated func urlSessionDidFinishEvents(forBackgroundURLSession session: URLSession) {
        Task { @MainActor in
            self.eventsOver = true
            self.tellSystem()
        }
    }

    private struct PartEnd: Sendable {
        var tag: PartTag
        var task: Int
        var status: Int
        var retryAfter: Double?
        var cancelled: Bool
        var full: Bool
    }

    nonisolated private static func cantWrite(_ error: Error) -> Bool {
        guard let code = (error as? URLError)?.code else { return false }
        return code == .cannotCreateFile || code == .cannotWriteToFile
    }

    private func progress(_ task: Int, _ bytes: Int64) {
        guard let part = running.first(where: { $0.value.task.taskIdentifier == task })?.key, let c = activeId.flatMap(copy) else { return }
        running[part]?.received = bytes
        show(c)
    }

    private func ended(_ e: PartEnd) {
        let part = e.tag.part
        if let r = running[part], r.tag.copy == e.tag.copy {
            // One the app had given up, whose part is being fetched again.
            guard r.task.taskIdentifier == e.task else { return }
            running[part] = nil
        }
        // None is noted when the app was started again for this very news.
        // A part that is here is put behind the film by step, in its turn.
        guard !e.cancelled, let c = copy(e.tag.copy), c.wants(e.tag) else { pump(); return }
        let here = Set(Self.shelf.kept(c).keys)
        if here.contains(part) { pump(); return }
        if e.full {
            change(c.id) { $0.stop(Self.full) }
        } else {
            // 200 without a file: something else answered (a sign-in page).
            var wait: Double?
            change(c.id) { wait = $0.failed(part: part, kept: here, status: e.status == 200 ? 0 : e.status, retryAfter: e.retryAfter) }
            if c.id == activeId, let wait, wait > 0 { notBefore[part] = Date().addingTimeInterval(wait) }
        }
        pump()
    }
}

/// A finished copy, as the player takes it.
@MainActor
final class SavedPlayback: SavedFilm {
    let watch: WatchOut
    let film: URL
    let info: TitleDetail?
    let episode: Episode?
    let poster: URL?
    let still: URL?
    private let copy: SavedCopy
    private let films: SavedFilms

    init(_ c: SavedCopy, from place: Double, films: SavedFilms) {
        let shelf = SavedFilms.shelf
        copy = c
        self.films = films
        watch = c.offlineWatch(from: place) { shelf.has(c.id, $0) }
        film = shelf.film(c.id)
        info = c.info
        episode = c.episodeInfo
        poster = SavedFilms.picture(c, "poster")
        still = SavedFilms.picture(c, "still")
    }

    func subtitle(_ c: SubChoice) -> URL { SavedFilms.shelf.file(copy.id, SavedCopy.file(c)) }
    func canOpen(_ next: WatchNext) -> Bool { films.canPlay(copy, next) }
    func moved(to position: Double, duration: Double) { films.moved(copy.id, to: position, duration: duration) }
    func stopped(_ id: String, at position: Double, duration: Double) { films.stopped(copy.id, viewing: id, at: position, duration: duration) }
    func chose(_ c: SubChoice?) { films.chose(copy.id, c) }
    func delayed(_ onlineId: Int, by seconds: Double) { films.delayed(copy.id, onlineId, by: seconds) }
}

extension SavedFilms {
    /// A picture kept with a copy, when it is here.
    static func picture(_ c: SavedCopy, _ name: String) -> URL? {
        shelf.has(c.id, name) ? shelf.file(c.id, name) : nil
    }
}
