import Foundation

// "Save offline": a film or episode kept on the phone (iPhone and iPad
// only). The server's answers, one copy's own record with the rules for
// fetching it part by part, and its files. Foundation only, so all of it is
// tested on Linux; the app does the downloading (App/SavedFilms.swift).

// ---- The API

/// POST /api/v1/title/{media}/{id}/save. `replace` is the ticket of a save
/// that goes on because its ticket ran out.
public struct SaveIn: Codable, Hashable, Sendable {
    public var caps: WatchCaps
    public var season: Int?
    public var episode: Int?
    public var quality: String?
    public var replace: String?

    public init(caps: WatchCaps, season: Int?, episode: Int?, quality: String? = nil, replace: String? = nil) {
        self.caps = caps
        self.season = season
        self.episode = episode
        self.quality = quality
        self.replace = replace
    }
}

public struct SaveOut: Codable, Hashable, Sendable {
    public var watch: WatchOut
    /// The file's size, or about what a converted copy takes at most.
    public var sizeBytes: Int64
    /// 0: watch.url is the file itself; else how many parts make the MP4.
    @Default.Zero public var parts: Int
    /// A part's address, "{n}" for its number from 0.
    @Default.Blank public var partUrl: String
}

/// POST .../saved-play: where a saved copy was stopped.
public struct SavedPlayIn: Codable, Hashable, Sendable {
    /// One per viewing: told twice, it counts once.
    public var id: String
    public var season: Int?
    public var episode: Int?
    public var positionS: Double
    public var durationS: Double
    public var creditsS: Double?
    public var at: String

    public init(id: String, season: Int?, episode: Int?, positionS: Double, durationS: Double, creditsS: Double?, at: Date) {
        self.id = id
        self.season = season
        self.episode = episode
        self.positionS = positionS
        self.durationS = durationS
        self.creditsS = creditsS
        self.at = ISO8601DateFormatter().string(from: at)
    }
}

/// GET .../saved-play: the place on any device; at is nil when there is none.
public struct SavedPlaceOut: Codable, Hashable, Sendable {
    @Default.ZeroDouble public var positionS: Double
    public var at: String?
}

// ---- Choosing

/// One line of the sheet: the file's own quality (nil) or a smaller one.
public struct SaveChoice: Hashable, Sendable, Identifiable {
    public var quality: String?
    public var size: Int64
    public var id: String { quality ?? "" }
}

public enum SaveRules {
    /// The original first, then the smaller ones the server offers: about
    /// bitrate x length, never more than the original.
    public static func choices(_ s: SaveOut) -> [SaveChoice] {
        [SaveChoice(quality: nil, size: s.sizeBytes)] + s.watch.qualities.map {
            SaveChoice(quality: $0.id, size: min(s.sizeBytes, Int64(Double($0.bitrate) * s.watch.durationS / 8)))
        }
    }

    /// The room a copy needs while it is made: itself (each part is either
    /// behind the film or waiting beside it), the one part that is in both
    /// places while it is appended, as much again as parts differ in size,
    /// and some to spare.
    public static func room(size: Int64, parts: Int) -> Int64 {
        size + (parts > 1 ? 2 * size / Int64(parts) : 0) + 200_000_000
    }

    /// The server's rule for a watch (playback.WatchedAtEnd): in the end
    /// credits, or past nine tenths.
    public static func watched(position: Double, duration: Double, credits: Double?) -> Bool {
        guard position > 0 else { return false }
        if let c = credits, c > 0, duration <= 0 || c >= duration / 2, position >= c { return true }
        return duration > 0 && position >= duration * 0.9
    }
}

extension WatchOut {
    /// Where the end credits start, when the server marked them.
    public var creditsStart: Double? {
        segments.last { $0.kind == "credits" && $0.startS > durationS / 2 }?.startS
    }
}

// ---- One copy

/// What to do next for a copy that isn't finished.
public enum SaveStep: Hashable, Sendable {
    /// POST save (again): the ticket ran out (replace), or start over (nil).
    case ask(replace: String?)
    /// This part is here and next: behind the film with it.
    case append(part: Int)
    /// Every part that isn't here, in order: all are asked for at once.
    case fetch(parts: [Int])
    case finish
}

/// Which part of which copy a download is, kept in the task itself, which
/// outlives the app: the copy, the part, the copy's round (up by one each
/// time it starts over) and its lease (each new ticket).
public struct PartTag: Hashable, Sendable {
    public var copy: String
    public var part: Int
    public var round: Int
    public var lease: Int

    public init(copy: String, part: Int, round: Int, lease: Int) {
        self.copy = copy
        self.part = part
        self.round = round
        self.lease = lease
    }

    public init?(_ text: String?) {
        let bits = (text ?? "").split(separator: " ")
        guard bits.count == 4, let part = Int(bits[1]), let round = Int(bits[2]), let lease = Int(bits[3]) else { return nil }
        self.init(copy: String(bits[0]), part: part, round: round, lease: lease)
    }

    public var text: String { "\(copy) \(part) \(round) \(lease)" }
}

/// One film or episode on the phone: everything its page and the player
/// need without a connection, and how far the download is. Kept as
/// copy.json in the copy's folder.
public struct SavedCopy: Codable, Hashable, Sendable, Identifiable {
    public enum State: String, Codable, Sendable { case saving, failed, done }

    /// The folder's name.
    public var id: String
    // Whose it is: each profile sees only its own.
    public var server: String
    public var account: String
    public var profile: Int

    public var media: String
    public var tmdbId: Int
    public var season: Int?
    public var episode: Int?
    public var title: String
    public var episodeName: String?
    public var year: Int?
    public var poster: String?
    public var still: String?
    public var info: TitleDetail?
    public var episodeInfo: Episode?
    public var addedAt: Date

    /// The quality asked for; nil is the original.
    public var quality: String?
    public var watch: WatchOut
    public var parts: Int
    public var partUrl: String
    /// The server's estimate, then the real size.
    public var size: Int64

    public private(set) var state: State = .saving
    /// Why it failed, for the person.
    public private(set) var note: String?
    /// The part to fetch next, and how much of the film file is good.
    public private(set) var nextPart = 0
    public private(set) var have: Int64 = 0
    /// Failures in a row.
    public private(set) var tries = 0
    /// Up by one at each start from part 0: parts of two versions never mix.
    public private(set) var round = 0
    /// Up by one with each ticket.
    public private(set) var lease = 0
    private var renew = false
    private var again = false
    /// How often the subtitles and pictures still missing were asked for.
    public var extraTries = 0

    /// Where the person stopped on this phone, and when.
    public private(set) var position: Double
    public private(set) var placeAt: Date

    public init(id: String = UUID().uuidString, server: String, account: String, profile: Int, media: String, tmdbId: Int,
                season: Int? = nil, episode: Int? = nil, title: String, episodeName: String? = nil, year: Int? = nil,
                poster: String? = nil, still: String? = nil, info: TitleDetail? = nil, episodeInfo: Episode? = nil,
                quality: String?, answer: SaveOut, now: Date = Date()) {
        self.id = id
        self.server = server
        self.account = account
        self.profile = profile
        self.media = media
        self.tmdbId = tmdbId
        self.season = season
        self.episode = episode
        self.title = title
        self.episodeName = episodeName
        self.year = year
        self.poster = poster
        self.still = still
        self.info = info
        self.episodeInfo = episodeInfo
        addedAt = now
        self.quality = quality
        watch = answer.watch
        parts = answer.parts
        partUrl = answer.partUrl
        size = answer.sizeBytes
        position = answer.watch.resumeS
        placeAt = now
    }

    public func belongs(server: String, profile: Int) -> Bool { self.server == server && self.profile == profile }

    public func isOf(media: String, tmdbId: Int, season: Int?, episode: Int?) -> Bool {
        self.media == media && self.tmdbId == tmdbId && (media == "movie" || (self.season == season && self.episode == episode))
    }

    // ------------------------------------------------------------ fetching

    /// How many downloads the film takes: the parts, or the file itself.
    public var count: Int { max(1, parts) }

    /// What is next, with the parts in `kept` waiting beside the film.
    public func step(kept: Set<Int> = []) -> SaveStep {
        if again { return .ask(replace: nil) }
        if nextPart < count, kept.contains(nextPart) { return .append(part: nextPart) }
        let parts = missing(kept: kept)
        if parts.isEmpty { return .finish }
        return renew ? .ask(replace: watch.ticket) : .fetch(parts: parts)
    }

    /// The parts neither in the film nor waiting beside it, in order.
    public func missing(kept: Set<Int>) -> [Int] {
        nextPart < count ? (nextPart..<count).filter { !kept.contains($0) } : []
    }

    public func address(part: Int) -> String {
        parts == 0 ? watch.url : partUrl.replacingOccurrences(of: "{n}", with: String(part))
    }

    public func tag(part: Int) -> PartTag { PartTag(copy: id, part: part, round: round, lease: lease) }

    /// Whether a download still counts: of this copy as it is now, under the
    /// ticket in use, and of a part not in the film yet.
    public func wants(_ t: PartTag) -> Bool {
        state == .saving && !renew && !again && t.copy == id && t.round == round && t.lease == lease && t.part >= nextPart && t.part < count
    }

    /// After a start of the app: which of the downloads the system still has
    /// go on, one for each part (true), and which are cancelled (false).
    public static func goOn(_ tags: [PartTag?], copies: [SavedCopy], kept: (SavedCopy) -> Set<Int>) -> [Bool] {
        var seen: Set<PartTag> = []
        return tags.map { t in
            guard let t, let c = copies.first(where: { $0.id == t.copy }), c.wants(t), !kept(c).contains(t.part) else { return false }
            return seen.insert(t).inserted
        }
    }

    /// The server's answer to `ask`: go on at the same part, or from the
    /// start when the copy is no longer the same.
    public mutating func answered(_ s: SaveOut) {
        if again || s.parts != parts { restart() }
        again = false
        renew = false
        lease += 1
        watch = s.watch
        parts = s.parts
        partUrl = s.partUrl
        if nextPart == 0 { size = s.sizeBytes }
    }

    /// A finished copy's subtitles are asked for again: their new addresses.
    /// The person's own choices stay.
    public mutating func refreshed(_ s: SaveOut) {
        extraTries += 1
        guard s.parts == parts else { return } // another file by now
        watch.ticket = s.watch.ticket
        watch.subtitles = s.watch.subtitles
        watch.onlineSubtitles = s.watch.onlineSubtitles
        watch.backdrop = s.watch.backdrop
    }

    /// Part `nextPart` is in the film file, which is now `length` long.
    public mutating func appended(length: Int64) {
        have = length
        nextPart += 1
        tries = 0
    }

    public mutating func finish() {
        state = .done
        note = nil
        size = have
    }

    /// The download of `part`, or a question to the server (nil), went wrong
    /// (status 0: the connection broke off). The seconds to wait before it is
    /// asked for again; nil: the copy stopped, and `note` says why.
    ///
    /// Only the first part missing counts towards giving up: when the
    /// connection goes, every download breaks off at once.
    public mutating func failed(part: Int? = nil, kept: Set<Int> = [], status: Int, message: String? = nil, retryAfter: Double? = nil) -> Double? {
        let later = part != nil && part != missing(kept: kept).first
        if status == 503 || (later && (status == 0 || status == 408 || status == 429 || status >= 500)) {
            return max(30, retryAfter ?? 0) // busy with other films
        }
        tries += 1
        guard tries <= 8 else { stop(message ?? "The download kept breaking off."); return nil }
        switch status {
        case 403:
            renew = true
            return 0
        case 410:
            restart()
            again = true
            return 0
        case 0, 408, 429, 500...:
            return max(retryAfter ?? 0, min(300, 5 * pow(2, Double(tries - 1))))
        default:
            stop(message ?? "The server couldn't send this film (\(status)).")
            return nil
        }
    }

    public mutating func stop(_ why: String) {
        state = .failed
        note = why
    }

    /// The film file is damaged or belongs to another version: from part 0.
    public mutating func restart() {
        nextPart = 0
        have = 0
        round += 1
    }

    /// Try again: goes on where it was.
    public mutating func retry() {
        state = .saving
        note = nil
        tries = 0
    }

    /// How much is saved, 0 to 1: the parts in the film and waiting beside
    /// it, and what each running download has. By parts: the size is only
    /// an estimate.
    public func share(kept: Set<Int> = [], received: [Int64] = []) -> Double {
        if state == .done { return 1 }
        let one = max(1, Double(size) / Double(count))
        let here = Double(count - missing(kept: kept).count) + received.reduce(0) { $0 + min(1, Double($1) / one) }
        return min(0.99, here / Double(count))
    }

    /// Whether all there is to do is wait: nothing comes in and the first
    /// missing part may not be asked for yet. A part that waits for its turn
    /// on the server gets a few bytes now and then; they are no film.
    public func waits(kept: Set<Int>, received: [Int64], notBefore: [Int: Date], now: Date = Date()) -> Bool {
        guard let first = missing(kept: kept).first, let at = notBefore[first], at > now else { return false }
        return received.allSatisfy { $0 < 10_000 }
    }

    // ------------------------------------------------------------ playing

    /// The player is at `position`; at the end the next play starts over.
    public mutating func moved(to position: Double, duration: Double, now: Date = Date()) {
        self.position = SaveRules.watched(position: position, duration: duration, credits: watch.creditsStart) ? 0 : position
        placeAt = now
    }

    /// Where to start: the phone's own place, or the one another device
    /// left when that is newer.
    public func place(other: SavedPlaceOut?) -> Double {
        guard let other, let at = other.at.flatMap(Words.parseDate), at > placeAt else { return position }
        return other.positionS
    }

    /// A file kept beside the film: a subtitle or a picture.
    public struct Extra: Hashable, Sendable {
        public var file: String
        public var address: String
    }

    public static func file(_ c: SubChoice) -> String {
        switch c {
        case let .track(i): return "track-\(i)"
        case let .online(id): return "online-\(id)"
        }
    }

    public var subtitleFiles: [Extra] {
        watch.subtitles.compactMap { t in t.url.map { Extra(file: Self.file(.track(t.index)), address: $0) } }
            + watch.onlineSubtitles.map { Extra(file: Self.file(.online($0.id)), address: $0.url) }
    }

    /// The watch answer as the player takes it for a saved copy: the file on
    /// the phone, its one sound track, the subtitles that are here, and
    /// nothing that asks the server.
    public func offlineWatch(from place: Double, has: (String) -> Bool) -> WatchOut {
        var w = watch
        w.mode = "direct"
        w.resumeS = place
        let sound = w.audio.first { $0.index == w.audioIndex } ?? w.audio.first
        w.audio = sound.map { [$0] } ?? []
        w.subtitles = w.subtitles.filter { has(Self.file(.track($0.index))) }
        w.onlineSubtitles = w.onlineSubtitles.filter { has(Self.file(.online($0.id))) }
            .map { var o = $0; o.canRemove = false; return o }
        w.subtitleSearch = false
        return w
    }

    /// The subtitle picked in the player, for the next play.
    public mutating func chose(_ c: SubChoice?) {
        watch.subtitleIndex = nil
        watch.subtitleOnlineId = nil
        switch c {
        case let .track(i): watch.subtitleIndex = i
        case let .online(id): watch.subtitleOnlineId = id
        case nil: break
        }
    }

    public mutating func delayed(_ id: Int, by seconds: Double) {
        watch.onlineSubtitles = watch.onlineSubtitles.map { var o = $0; if o.id == id { o.delayS = seconds }; return o }
    }
}

// ---- The files

/// The folder of saved copies: one folder each, with copy.json, film.mp4,
/// the subtitles and the pictures.
public struct SavedShelf: Sendable {
    public let root: URL
    public init(root: URL) { self.root = root }

    /// The film file is shorter than what was noted: start over.
    public struct Damaged: Error {}

    public func file(_ id: String, _ name: String) -> URL {
        root.appendingPathComponent(id, isDirectory: true).appendingPathComponent(name)
    }
    public func film(_ id: String) -> URL { file(id, "film.mp4") }
    public func has(_ id: String, _ name: String) -> Bool { FileManager.default.fileExists(atPath: file(id, name).path) }

    // Parts that arrived and aren't in the film yet; `round` as in PartTag.
    public func part(_ id: String, _ n: Int, round: Int) -> URL { file(id, "part-\(round)-\(n)") }

    /// The parts waiting beside the film, with their sizes.
    public func kept(_ c: SavedCopy) -> [Int: Int64] {
        var out: [Int: Int64] = [:]
        for (name, n, round) in partFiles(c.id) where round == c.round && n >= c.nextPart {
            let size = try? FileManager.default.attributesOfItem(atPath: file(c.id, name).path)[.size] as? NSNumber
            out[n] = size?.int64Value ?? 0
        }
        return out
    }

    /// Removes parts that are in the film already or of an earlier round.
    public func tidy(_ c: SavedCopy) {
        for (name, n, round) in partFiles(c.id) where round != c.round || n < c.nextPart {
            try? FileManager.default.removeItem(at: file(c.id, name))
        }
    }

    private func partFiles(_ id: String) -> [(name: String, part: Int, round: Int)] {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: root.appendingPathComponent(id, isDirectory: true).path)) ?? []
        return names.compactMap { name in
            let bits = name.split(separator: "-")
            guard bits.count == 3, bits[0] == "part", let round = Int(bits[1]), let n = Int(bits[2]) else { return nil }
            return (name: name, part: n, round: round)
        }
    }

    public func load() -> [SavedCopy] {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: root.path)) ?? []
        return names.compactMap { id in
            guard let data = try? Data(contentsOf: file(id, "copy.json")) else { return nil }
            return try? JSONDecoder().decode(SavedCopy.self, from: data)
        }.sorted { $0.addedAt < $1.addedAt }
    }

    public func create(_ c: SavedCopy) throws {
        try FileManager.default.createDirectory(at: root.appendingPathComponent(c.id, isDirectory: true), withIntermediateDirectories: true)
        #if canImport(ObjectiveC)
        // Films can be saved again: they stay out of the phone's backups.
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        var dir = root
        try? dir.setResourceValues(values)
        #endif
        try write(c)
    }

    /// Fails when the copy was removed meanwhile (its folder is gone).
    public func write(_ c: SavedCopy) throws {
        try JSONEncoder().encode(c).write(to: file(c.id, "copy.json"), options: .atomic)
    }

    public func remove(_ id: String) {
        try? FileManager.default.removeItem(at: root.appendingPathComponent(id, isDirectory: true))
    }

    /// Keeps a finished download as its part until it is appended.
    public func keep(_ download: URL, _ t: PartTag) throws {
        let to = part(t.copy, t.part, round: t.round)
        try? FileManager.default.removeItem(at: to)
        try FileManager.default.moveItem(at: download, to: to)
    }

    /// Puts part n behind the film's first `have` bytes and answers the new
    /// length. What an earlier try left after them is cut off first, so an
    /// append that was broken off never damages the film. The part's file
    /// stays until the new length is noted (tidy).
    public func append(_ id: String, part n: Int, round: Int, have: Int64) throws -> Int64 {
        let fm = FileManager.default
        if have == 0 {
            try? fm.removeItem(at: film(id))
            guard fm.createFile(atPath: film(id).path, contents: nil) else { throw CocoaError(.fileWriteUnknown) }
        }
        let from = try FileHandle(forReadingFrom: part(id, n, round: round))
        defer { try? from.close() }
        let to = try FileHandle(forUpdating: film(id))
        defer { try? to.close() }
        guard try to.seekToEnd() >= UInt64(have) else { throw Damaged() }
        try to.truncate(atOffset: UInt64(have))
        var length = have
        do {
            while let n = try Self.pooled({ () -> Int? in
                guard let data = try from.read(upToCount: 4 << 20), !data.isEmpty else { return nil }
                try to.write(contentsOf: data)
                return data.count
            }) { length += Int64(n) }
            try to.synchronize()
        } catch {
            try? to.truncate(atOffset: UInt64(have))
            throw error
        }
        return length
    }

    /// Numbers the film's fragments (moof, mfhd) 1, 2, 3 and so on, once all
    /// its parts are in. Every conversion the server started counts from 1
    /// again, and Apple's player ends a film at the first number that isn't
    /// the one before plus one. Only the numbers are written, in place, so
    /// it can be done again after it was broken off.
    public func number(_ id: String) throws {
        let file = try FileHandle(forUpdating: film(id))
        defer { try? file.close() }
        let end = try file.seekToEnd()
        var at: UInt64 = 0, number: UInt32 = 0
        while at < end {
            // A box's size and kind; a moof begins with its mfhd: size,
            // kind, version and flags, number.
            try file.seek(toOffset: at)
            let head = [UInt8](try file.read(upToCount: 24) ?? Data())
            func big(_ from: Int, _ count: Int) -> UInt64 { head[from..<from + count].reduce(0) { $0 << 8 | UInt64($1) } }
            func kind(_ from: Int) -> String { String(decoding: head[from..<from + 4], as: UTF8.self) }
            guard head.count >= 8 else { throw Damaged() }
            var size = big(0, 4)
            if size == 1, head.count >= 16 { size = big(8, 8) }
            if size == 0 { size = end - at }
            guard size >= 8, size <= end - at else { throw Damaged() }
            if kind(4) == "moof", head.count == 24, kind(12) == "mfhd" {
                number += 1
                if big(20, 4) != UInt64(number) {
                    try file.seek(toOffset: at + 20)
                    try file.write(contentsOf: withUnsafeBytes(of: number.bigEndian) { Data($0) })
                }
            }
            at += size
        }
        try file.synchronize()
    }

    /// Whether an error says the phone is full.
    public static func isFull(_ error: Error) -> Bool {
        let e = error as NSError
        if e.domain == NSCocoaErrorDomain && e.code == CocoaError.Code.fileWriteOutOfSpace.rawValue { return true }
        if e.domain == NSPOSIXErrorDomain && e.code == 28 { return true } // ENOSPC
        return (e.userInfo[NSUnderlyingErrorKey] as? Error).map(isFull) ?? false
    }

    /// Each piece's memory is let go at once, not after the whole part.
    private static func pooled<T>(_ f: () throws -> T) rethrows -> T {
        #if canImport(ObjectiveC)
        return try autoreleasepool(invoking: f)
        #else
        return try f()
        #endif
    }
}
