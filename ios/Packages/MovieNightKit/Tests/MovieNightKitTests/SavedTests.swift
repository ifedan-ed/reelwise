import XCTest
@testable import MovieNightKit

/// "Save offline": the server's answers, what is fetched next after every
/// kind of trouble, whose copy it is, where a play starts, and the film file
/// put together from its parts.
final class SavedTests: XCTestCase {
    private func answer(ticket: String = "t1", parts: Int = 3, size: Int = 3_000) throws -> SaveOut {
        let json = """
        {"watch":{"ticket":"\(ticket)","play_id":"save-x","mode":"hls","url":"/api/v1/stream/\(ticket)/main.m3u8","title":"A","media_type":"movie",
          "tmdb_id":1,"duration_s":1000,"resume_s":120,"source":"library","audio_index":2,"backdrop":"/b.jpg",
          "audio":[{"index":1,"label":"French","codec":"ac3","default":false},{"index":2,"label":"English","codec":"aac","default":true}],
          "subtitles":[{"index":3,"label":"English","codec":"subrip","kind":"text","default":true,"url":"/api/v1/stream/\(ticket)/subtitles/3.vtt"},
                       {"index":4,"label":"Signs","codec":"ass","kind":"ass","default":false,"url":"/api/v1/stream/\(ticket)/subtitles/4.ass"}],
          "subtitle_index":3,"subtitle_search":true,
          "online_subtitles":[{"id":9,"label":"English","url":"/api/v1/subtitles/9","can_remove":true}],
          "segments":[{"kind":"credits","start_s":950,"end_s":1000}],
          "qualities":[{"id":"1080p","width":1920,"height":1080,"bitrate":8192},{"id":"480p","width":854,"height":480,"bitrate":16}]},
         "size_bytes":\(size),"parts":\(parts),"part_url":"/api/v1/stream/\(ticket)/save/{n}.mp4"}
        """
        return try API.decoder.decode(SaveOut.self, from: Data(json.utf8))
    }

    private func savedCopy(profile: Int = 1, parts: Int = 3) throws -> SavedCopy {
        SavedCopy(server: "https://m.example", account: "kim", profile: profile, media: "movie", tmdbId: 1, title: "A", quality: nil,
                  answer: try answer(parts: parts), now: Date(timeIntervalSince1970: 1_000_000))
    }

    func testTheAnswerAndTheChoices() throws {
        let s = try answer()
        XCTAssertEqual(s.sizeBytes, 3_000)
        XCTAssertEqual(s.partUrl, "/api/v1/stream/t1/save/{n}.mp4")
        // 1080p would be larger than the file itself: never said.
        XCTAssertEqual(SaveRules.choices(s), [SaveChoice(quality: nil, size: 3_000), SaveChoice(quality: "1080p", size: 3_000), SaveChoice(quality: "480p", size: 2_000)])
        XCTAssertEqual(SaveRules.room(size: 1_000, parts: 10), 200_001_200)
        XCTAssertEqual(SaveRules.room(size: 1_000, parts: 0), 200_001_000)
    }

    func testOnlyAServerThatSaysSoSaves() throws {
        XCTAssertFalse(try API.decoder.decode(Features.self, from: Data(#"{"requests":true}"#.utf8)).saveOffline)
        XCTAssertTrue(try API.decoder.decode(Features.self, from: Data(#"{"save_offline":true}"#.utf8)).saveOffline)
    }

    func testTheBodies() throws {
        let caps = WatchCaps(directContainers: [], directVideo: ["h264"], directAudio: ["aac"], hlsVideo: ["h264"], hlsAudio: ["aac"], audioChannels: 6)
        let save = try JSONSerialization.jsonObject(with: API.encoder.encode(SaveIn(caps: caps, season: nil, episode: nil, quality: "720p", replace: "t1"))) as? [String: Any]
        XCTAssertEqual(save?["quality"] as? String, "720p")
        XCTAssertEqual(save?["replace"] as? String, "t1")
        XCTAssertNil(save?["season"])
        let play = try JSONSerialization.jsonObject(with: API.encoder.encode(
            SavedPlayIn(id: "abcdefgh", season: 1, episode: 2, positionS: 5, durationS: 10, creditsS: 9, at: Date(timeIntervalSince1970: 0)))) as? [String: Any]
        XCTAssertEqual(play?["position_s"] as? Double, 5)
        XCTAssertEqual(play?["credits_s"] as? Double, 9)
        XCTAssertEqual(play?["at"] as? String, "1970-01-01T00:00:00Z")
    }

    func testPartsOneAfterAnother() throws {
        var c = try savedCopy()
        XCTAssertEqual(c.step(), .fetch(parts: Array(0..<c.count)))
        XCTAssertEqual(c.address(part: 0), "/api/v1/stream/t1/save/0.mp4")
        XCTAssertEqual(c.share(received: [500]), 0.5 / 3, accuracy: 0.001)
        c.appended(length: 900)
        XCTAssertEqual(c.step(), .fetch(parts: Array(1..<c.count)))
        XCTAssertEqual(c.address(part: 1), "/api/v1/stream/t1/save/1.mp4")
        c.appended(length: 1_800)
        XCTAssertEqual(c.share(received: [99_999]), 0.99, accuracy: 0.001, "never done before it is")
        c.appended(length: 2_700)
        XCTAssertEqual(c.step(), .finish)
        c.finish()
        XCTAssertEqual(c.state, .done)
        XCTAssertEqual(c.size, 2_700, "the real size, not the estimate")
        XCTAssertEqual(c.share(), 1)
    }

    func testTheFileItselfIsOneDownload() throws {
        var c = try savedCopy(parts: 0)
        XCTAssertEqual(c.step(), .fetch(parts: Array(0..<c.count)))
        XCTAssertEqual(c.address(part: 0), "/api/v1/stream/t1/main.m3u8")
        c.appended(length: 10)
        XCTAssertEqual(c.step(), .finish)
    }

    func testABrokenConnectionAsksForTheSamePart() throws {
        var c = try savedCopy()
        c.appended(length: 900)
        XCTAssertEqual(c.failed(part: 1, status: 0), 5)
        XCTAssertEqual(c.failed(part: 1, status: 502), 10)
        XCTAssertEqual(c.step(), .fetch(parts: Array(1..<c.count)))
        XCTAssertEqual(c.address(part: 1), "/api/v1/stream/t1/save/1.mp4")
        for _ in 0..<6 { XCTAssertNotNil(c.failed(part: 1, status: 0)) }
        XCTAssertNil(c.failed(part: 1, status: 0), "not for ever")
        XCTAssertEqual(c.state, .failed)
        XCTAssertNotNil(c.note)
        c.retry()
        XCTAssertEqual(c.state, .saving)
        XCTAssertEqual(c.step(), .fetch(parts: [1, 2]), "goes on where it was")
    }

    func testABusyServerIsWaitedForHoweverLong() throws {
        var c = try savedCopy()
        for _ in 0..<50 { XCTAssertEqual(c.failed(status: 503, retryAfter: 10), 30) }
        XCTAssertEqual(c.failed(status: 503, retryAfter: 60), 60)
        XCTAssertEqual(c.state, .saving)
    }

    func testATicketThatRanOutIsRenewedAtTheSamePart() throws {
        var c = try savedCopy()
        c.appended(length: 900)
        XCTAssertEqual(c.failed(status: 403), 0)
        XCTAssertEqual(c.step(), .ask(replace: "t1"))
        c.answered(try answer(ticket: "t2"))
        XCTAssertEqual(c.step(), .fetch(parts: Array(1..<c.count)))
        XCTAssertEqual(c.address(part: 1), "/api/v1/stream/t2/save/1.mp4")
        XCTAssertEqual(c.have, 900)
    }

    func testAllMissingPartsAreAskedForAtOnce() throws {
        var c = try savedCopy(parts: 6)
        XCTAssertEqual(c.step(), .fetch(parts: [0, 1, 2, 3, 4, 5]))
        // Parts out of turn wait beside the film and are not asked for again.
        XCTAssertEqual(c.step(kept: [2, 4]), .fetch(parts: [0, 1, 3, 5]))
        XCTAssertEqual(c.step(kept: [0, 2, 4]), .append(part: 0))
        c.appended(length: 500)
        XCTAssertEqual(c.step(kept: [2, 4]), .fetch(parts: [1, 3, 5]))
        XCTAssertEqual(c.step(kept: [1, 2, 3, 4, 5]), .append(part: 1))
        for n in 1..<6 { c.appended(length: Int64(500 * (n + 1))) }
        XCTAssertEqual(c.step(), .finish)
    }

    func testProgressCountsWaitingPartsAndEveryDownload() throws {
        var c = try savedCopy(parts: 6) // about 500 bytes a part
        c.appended(length: 500)
        XCTAssertEqual(c.share(kept: [3, 4], received: [250, 0, 8]), (1 + 2 + 0.516) / 6, accuracy: 0.001)
        XCTAssertEqual(c.share(kept: [0, 3]), 2.0 / 6, accuracy: 0.001, "one already in the film counts once")
    }

    func testOnlyTheFirstMissingPartCountsAsAFailure() throws {
        var c = try savedCopy(parts: 24)
        c.appended(length: 100)
        // The connection goes: 22 downloads break off together.
        for _ in 0..<3 { for n in 2..<24 { XCTAssertEqual(c.failed(part: n, status: 0), 30) } }
        XCTAssertEqual(c.tries, 0)
        XCTAssertEqual(c.failed(part: 1, status: 0), 5)
        XCTAssertEqual(c.failed(part: 5, kept: [1, 2, 3, 4], status: 0), 10, "now 5 is the first missing")
        XCTAssertEqual(c.failed(part: 9, status: 503, retryAfter: 40), 40)
        XCTAssertEqual(c.tries, 2)
        XCTAssertNil(c.failed(part: 9, status: 404), "a refusal is one whatever the part")
    }

    func testOneTicketRunsOutOnceForAllParts() throws {
        var c = try savedCopy(parts: 24)
        let old = (0..<24).map { c.tag(part: $0) }
        var asked = 0
        for t in old where c.wants(t) { asked += 1; XCTAssertEqual(c.failed(part: t.part, status: 403), 0) }
        XCTAssertEqual(asked, 1)
        XCTAssertEqual(c.tries, 1)
        XCTAssertEqual(c.step(kept: [3]), .ask(replace: "t1"))
        XCTAssertEqual(c.step(kept: [0]), .append(part: 0), "what is here needs no ticket")
        c.answered(try answer(ticket: "t2", parts: 24))
        XCTAssertFalse(c.wants(old[5]), "asked for under the old ticket")
        XCTAssertTrue(c.wants(c.tag(part: 5)))
        XCTAssertEqual(c.step(kept: [3]), .fetch(parts: [0, 1, 2] + Array(4..<24)), "kept parts stay good")
    }

    func testWaitingForTheServer() throws {
        let c = try savedCopy(parts: 4), now = Date(), soon = now.addingTimeInterval(30)
        XCTAssertTrue(c.waits(kept: [], received: [0, 16], notBefore: [0: soon], now: now), "a waiting part's few bytes are no film")
        XCTAssertFalse(c.waits(kept: [], received: [50_000], notBefore: [0: soon], now: now), "something comes in")
        XCTAssertFalse(c.waits(kept: [], received: [0], notBefore: [2: soon], now: now), "a later part waits, not the first")
        XCTAssertTrue(c.waits(kept: [0, 1], received: [0], notBefore: [2: soon], now: now))
        XCTAssertFalse(c.waits(kept: [], received: [], notBefore: [0: now.addingTimeInterval(-1)], now: now))
    }

    func testDownloadsAreMatchedAfterARestartOfTheApp() throws {
        var c = try savedCopy(parts: 5)
        let older = c.tag(part: 2)
        c.answered(try answer(ticket: "t2", parts: 5))
        c.appended(length: 100)
        var done = try savedCopy(parts: 5)
        done.finish()
        let tags: [PartTag?] = [c.tag(part: 0), c.tag(part: 1), c.tag(part: 1), c.tag(part: 3), older, nil,
                                PartTag(copy: "gone", part: 0, round: 0, lease: 0), done.tag(part: 0), c.tag(part: 4), c.tag(part: 9)]
        XCTAssertEqual(SavedCopy.goOn(tags, copies: [c, done]) { _ in [3] },
                       [false, true, false, false, false, false, false, false, true, false])
        XCTAssertEqual(PartTag(c.tag(part: 4).text), c.tag(part: 4))
        XCTAssertNil(PartTag("x 1"))
        XCTAssertNil(PartTag(nil))
    }

    func testAChangedFileStartsOver() throws {
        var c = try savedCopy()
        c.appended(length: 900)
        _ = c.failed(status: 403)
        XCTAssertEqual(c.failed(status: 410), 0)
        XCTAssertEqual(c.step(), .ask(replace: nil))
        c.answered(try answer(ticket: "t3", parts: 4))
        XCTAssertEqual(c.step(), .fetch(parts: Array(0..<c.count)))
        XCTAssertEqual(c.address(part: 0), "/api/v1/stream/t3/save/0.mp4")
        XCTAssertEqual(c.have, 0)

        // Another number of parts is another file, whatever the server says.
        var d = try savedCopy()
        d.appended(length: 900)
        _ = d.failed(status: 403)
        d.answered(try answer(ticket: "t4", parts: 9))
        XCTAssertEqual(d.nextPart, 0)
    }

    func testARefusalStops() throws {
        var c = try savedCopy()
        XCTAssertNil(c.failed(status: 422, message: "Only films and episodes in Reelwise's own libraries can be saved"))
        XCTAssertEqual(c.note, "Only films and episodes in Reelwise's own libraries can be saved")
    }

    func testWhereAPlayStarts() throws {
        var c = try savedCopy()
        let start = Date(timeIntervalSince1970: 1_000_000)
        XCTAssertEqual(c.place(other: nil), 120, "the server's place when it was saved")
        c.moved(to: 300, duration: 1_000, now: start.addingTimeInterval(100))
        func other(_ s: Double, _ at: String?) throws -> SavedPlaceOut {
            try API.decoder.decode(SavedPlaceOut.self, from: Data("{\"position_s\":\(s),\"at\":\(at.map { "\"\($0)\"" } ?? "null")}".utf8))
        }
        XCTAssertEqual(c.place(other: try other(700, "1970-01-12T13:48:30Z")), 700, "newer elsewhere")
        XCTAssertEqual(c.place(other: try other(700, "1970-01-12T13:48:30.123456Z")), 700)
        XCTAssertEqual(c.place(other: try other(700, "1970-01-12T13:47:00Z")), 300, "older elsewhere")
        XCTAssertEqual(c.place(other: try other(0, nil)), 300, "nowhere else")
        c.moved(to: 960, duration: 1_000)
        XCTAssertEqual(c.position, 0, "in the credits: watched, so it starts over")
    }

    func testTheServersRuleForAWatch() {
        XCTAssertTrue(SaveRules.watched(position: 900, duration: 1_000, credits: nil))
        XCTAssertFalse(SaveRules.watched(position: 899, duration: 1_000, credits: nil))
        XCTAssertTrue(SaveRules.watched(position: 700, duration: 1_000, credits: 650))
        XCTAssertFalse(SaveRules.watched(position: 100, duration: 1_000, credits: 50), "opening credits")
        XCTAssertFalse(SaveRules.watched(position: 0, duration: 0, credits: nil))
    }

    func testWhatThePlayerGets() throws {
        var c = try savedCopy()
        XCTAssertEqual(c.subtitleFiles.map(\.file), ["track-3", "track-4", "online-9"])
        c.delayed(9, by: 0.4)
        let w = c.offlineWatch(from: 42) { $0 != "track-4" }
        XCTAssertFalse(w.isHLS)
        XCTAssertEqual(w.resumeS, 42)
        XCTAssertEqual(w.audio.map(\.index), [2], "the one in the copy: no Audio menu")
        XCTAssertEqual(w.subtitles.map(\.index), [3], "only what is on the phone")
        XCTAssertEqual(w.onlineSubtitles.first?.delayS, 0.4)
        XCTAssertEqual(w.onlineSubtitles.first?.canRemove, false)
        XCTAssertFalse(w.subtitleSearch)
        c.chose(.online(9))
        XCTAssertNil(c.watch.subtitleIndex)
        XCTAssertEqual(c.watch.subtitleOnlineId, 9)
    }

    func testEachProfileSeesItsOwn() throws {
        let c = try savedCopy(profile: 1)
        XCTAssertTrue(c.belongs(server: "https://m.example", profile: 1))
        XCTAssertFalse(c.belongs(server: "https://m.example", profile: 2))
        XCTAssertFalse(c.belongs(server: "https://other.example", profile: 1))
        XCTAssertTrue(c.isOf(media: "movie", tmdbId: 1, season: nil, episode: nil))
        XCTAssertFalse(c.isOf(media: "tv", tmdbId: 1, season: 1, episode: 1))
    }

    func testTheWordsOfSigningOut() {
        XCTAssertNil(Words.signOutLoses(changes: 0, saved: 0))
        XCTAssertEqual(Words.signOutLoses(changes: 1, saved: 2),
                       "1 change hasn't reached Reelwise yet and would be lost. The 2 films and episodes saved on this phone will be removed.")
    }

    // ------------------------------------------------------------ the files

    private func shelf() -> SavedShelf {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("saved-\(UUID().uuidString)", isDirectory: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return SavedShelf(root: dir)
    }

    private func temporary(_ text: String) throws -> URL {
        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try Data(text.utf8).write(to: tmp)
        return tmp
    }

    private func download(_ shelf: SavedShelf, _ text: String, _ id: String, _ n: Int) throws {
        try shelf.keep(try temporary(text), PartTag(copy: id, part: n, round: 0, lease: 0))
    }

    func testCopiesAreFoundAgainAfterARestart() throws {
        let shelf = shelf()
        var c = try savedCopy()
        try shelf.create(c)
        c.appended(length: 900)
        c.moved(to: 33, duration: 1_000)
        try shelf.write(c)
        XCTAssertEqual(SavedShelf(root: shelf.root).load(), [c])
        shelf.remove(c.id)
        XCTAssertTrue(shelf.load().isEmpty)
        XCTAssertThrowsError(try shelf.write(c), "a removed copy doesn't come back")
    }

    func testPartsBecomeOneFile() throws {
        let shelf = shelf()
        var c = try savedCopy()
        try shelf.create(c)
        try download(shelf, "first-", c.id, 0)
        let one = try shelf.append(c.id, part: 0, round: 0, have: 0)
        XCTAssertEqual(one, 6)
        c.appended(length: one)
        shelf.tidy(c)
        XCTAssertFalse(shelf.has(c.id, "part-0-0"), "never twice on the phone for long")
        try download(shelf, "second", c.id, 1)
        XCTAssertEqual(try shelf.append(c.id, part: 1, round: 0, have: one), 12)
        XCTAssertEqual(try String(contentsOf: shelf.film(c.id), encoding: .utf8), "first-second")
    }

    func testPartsOutOfTurnWaitAndOldOnesGo() throws {
        let shelf = shelf()
        var c = try savedCopy(parts: 3)
        try shelf.create(c)
        try download(shelf, "third", c.id, 2)
        try download(shelf, "one", c.id, 0)
        XCTAssertEqual(shelf.kept(c), [0: 3, 2: 5])
        c.appended(length: try shelf.append(c.id, part: 0, round: 0, have: 0))
        // The app died before the part's file went: it isn't asked about again.
        XCTAssertEqual(shelf.kept(c), [2: 5])
        shelf.tidy(c)
        XCTAssertFalse(shelf.has(c.id, "part-0-0"))
        XCTAssertTrue(shelf.has(c.id, "part-0-2"))
        // Another version of the file: no part of the old one is used.
        c.restart()
        XCTAssertEqual(shelf.kept(c), [:])
        try shelf.keep(try temporary("new"), c.tag(part: 2))
        shelf.tidy(c)
        XCTAssertEqual(shelf.kept(c), [2: 3])
        XCTAssertFalse(shelf.has(c.id, "part-0-2"))
        XCTAssertTrue(shelf.has(c.id, "film.mp4"), "only parts are tidied")
    }

    func testACrashHalfWayThroughAnAppendDoesNoHarm() throws {
        let shelf = shelf(), c = try savedCopy()
        try shelf.create(c)
        // Appended, but the app died before the new length was noted (or
        // half way): the noted length is what counts.
        try Data("first-secGARBAGE".utf8).write(to: shelf.film(c.id))
        try download(shelf, "second", c.id, 1)
        XCTAssertEqual(try shelf.append(c.id, part: 1, round: 0, have: 6), 12)
        XCTAssertEqual(try String(contentsOf: shelf.film(c.id), encoding: .utf8), "first-second")
        // The first part again over an old file.
        try download(shelf, "new", c.id, 0)
        XCTAssertEqual(try shelf.append(c.id, part: 0, round: 0, have: 0), 3)
        XCTAssertEqual(try String(contentsOf: shelf.film(c.id), encoding: .utf8), "new")
        // A film shorter than noted can't be gone on with.
        try download(shelf, "x", c.id, 1)
        XCTAssertThrowsError(try shelf.append(c.id, part: 1, round: 0, have: 99)) { XCTAssertTrue($0 is SavedShelf.Damaged) }
    }

    func testTheFragmentsAreCountedOnFromPartToPart() throws {
        func box(_ kind: String, _ body: [UInt8]) -> [UInt8] {
            withUnsafeBytes(of: UInt32(8 + body.count).bigEndian) { Array($0) } + Array(kind.utf8) + body
        }
        func film(_ numbers: [UInt8]) -> Data {
            var b = box("ftyp", [1, 2, 3, 4])
            for n in numbers {
                b += box("free", []) + box("styp", [9])
                b += box("moof", box("mfhd", [0, 0, 0, 0, 0, 0, 0, n]) + box("traf", [7, 7]))
                b += [0, 0, 0, 1] + Array("mdat".utf8) + [0, 0, 0, 0, 0, 0, 0, 19, n, n, n] // a long size
            }
            return Data(b)
        }
        let shelf = shelf(), c = try savedCopy()
        try shelf.create(c)
        try film([1, 2, 3, 1, 2]).write(to: shelf.film(c.id))
        try shelf.number(c.id)
        let once = [UInt8](try Data(contentsOf: shelf.film(c.id)))
        var numbers: [UInt8] = []
        for i in once.indices.dropLast(12) where Array(once[i..<i + 4]) == Array("mfhd".utf8) { numbers.append(once[i + 11]) }
        XCTAssertEqual(numbers, [1, 2, 3, 4, 5])
        XCTAssertEqual(once.count, film([1, 2, 3, 1, 2]).count)
        try shelf.number(c.id) // again after a crash: nothing changes
        XCTAssertEqual([UInt8](try Data(contentsOf: shelf.film(c.id))), once)
        // Cut short: said, not played half.
        try Data(once.dropLast(2)).write(to: shelf.film(c.id))
        XCTAssertThrowsError(try shelf.number(c.id)) { XCTAssertTrue($0 is SavedShelf.Damaged) }
    }

    func testAFullPhoneIsKnown() {
        XCTAssertTrue(SavedShelf.isFull(NSError(domain: NSPOSIXErrorDomain, code: 28)))
        XCTAssertTrue(SavedShelf.isFull(NSError(domain: "x", code: 1, userInfo: [NSUnderlyingErrorKey: NSError(domain: NSPOSIXErrorDomain, code: 28)])))
        XCTAssertFalse(SavedShelf.isFull(NSError(domain: NSPOSIXErrorDomain, code: 2)))
    }
}
