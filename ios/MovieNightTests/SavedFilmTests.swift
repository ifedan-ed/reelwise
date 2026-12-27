import AVFoundation
import CoreVideo
import MovieNightKit
import MovieNightPlayback
import XCTest

/// A saved copy in AVPlayer: the parts of a 60 s film (Fixtures, made as the
/// media service makes them by ios/scripts/saved-test-film.sh), put together
/// by the app's own code, open as one film that knows its whole length and
/// goes to the very frame asked for, also near the end and past the place
/// where two parts meet.
@MainActor
final class SavedFilmTests: XCTestCase {
    private var root: URL!
    private var shelf: SavedShelf!

    override func setUp() async throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("saved-\(UUID().uuidString)", isDirectory: true)
        shelf = SavedShelf(root: root)
    }

    override func tearDown() async throws {
        try? FileManager.default.removeItem(at: root)
    }

    private func answer() throws -> SaveOut {
        let json = #"""
        {"watch":{"ticket":"t","mode":"hls","url":"/x","title":"Sixty","media_type":"movie","duration_s":60,"source":"library",
          "audio":[{"index":1,"label":"A","codec":"aac","default":true},{"index":2,"label":"B","codec":"aac","default":false}],"audio_index":1,
          "subtitles":[{"index":3,"label":"English","codec":"subrip","default":true,"url":"/s"}],"subtitle_index":3,"subtitle_search":true},
         "size_bytes":300000,"parts":2,"part_url":"/p/{n}"}
        """#
        return try API.decoder.decode(SaveOut.self, from: Data(json.utf8))
    }

    /// The copy as the downloads would leave it.
    private func save() throws -> SavedCopy {
        var c = SavedCopy(server: "https://m.example", account: "kim", profile: 1, media: "movie", tmdbId: 1, title: "Sixty", quality: nil, answer: try answer())
        try shelf.create(c)
        for n in 0..<2 {
            let part = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "saved-part\(n)", withExtension: "mp4"))
            let download = root.appendingPathComponent("download-\(n)")
            try FileManager.default.copyItem(at: part, to: download)
            try shelf.keep(download, c.tag(part: n))
            c.appended(length: try shelf.append(c.id, part: n, round: c.round, have: c.have))
            shelf.tidy(c)
        }
        XCTAssertEqual(c.step(), .finish)
        try shelf.number(c.id)
        c.finish()
        try Data("1\n00:00:50,000 --> 00:00:59,000\nNear the end\n".utf8).write(to: shelf.file(c.id, "track-3"))
        return c
    }

    private func wait(_ seconds: Double, _ what: String, until done: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(seconds)
        while !done() && Date() < deadline { try await Task.sleep(nanoseconds: 100_000_000) }
        XCTAssertTrue(done(), what)
    }

    func testTheJoinedPartsPlayAsOneFilm() async throws {
        let c = try save()
        let asset = AVURLAsset(url: shelf.film(c.id), options: [AVURLAssetPreferPreciseDurationAndTimingKey: true])
        let length = try await asset.load(.duration).seconds
        print("MN-SAVED duration=\(length)")
        XCTAssertEqual(length, 60, accuracy: 0.2, "the whole film's length")

        let item = AVPlayerItem(asset: asset)
        let output = AVPlayerItemVideoOutput(pixelBufferAttributes: [kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA])
        item.add(output)
        let player = AVPlayer(playerItem: item)
        player.isMuted = true
        try await wait(20, "never ready: \(String(describing: item.error))") { item.status == .readyToPlay }

        for target in [55.0, 29.5, 31.0, 5.0, 57.0] {
            player.pause()
            let done = await player.seek(to: CMTime(seconds: target, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
            XCTAssertTrue(done)
            XCTAssertEqual(player.currentTime().seconds, target, accuracy: 0.05)
            try await Task.sleep(nanoseconds: 500_000_000)
            var picture: CVPixelBuffer?
            try await wait(5, "no picture at \(target)") {
                picture = picture ?? output.copyPixelBuffer(forItemTime: player.currentTime(), itemTimeForDisplay: nil)
                return picture != nil
            }
            let frame = try Double(HLSClockTests.frameNumber(XCTUnwrap(picture))) / 25
            print("MN-SAVED seek \(target) frame=\(frame)")
            XCTAssertEqual(frame, target, accuracy: 0.085, "the picture at \(target)")
            player.play()
            try await wait(10, "stood still after \(target)") { player.currentTime().seconds > target + 1 }
        }
        player.pause()
    }

    /// A conversion that was started again half way: its times are 1/12 s
    /// early (the first run is moved to begin at zero, later ones aren't).
    func testACopyWhoseConversionWasStartedAgainPlaysOn() async throws {
        let c = try save()
        var b = [UInt8](try Data(contentsOf: shelf.film(c.id)))
        let join = try Data(contentsOf: XCTUnwrap(Bundle(for: Self.self).url(forResource: "saved-part0", withExtension: "mp4"))).count
        var i = join, moved = 0
        while i + 16 <= b.count {
            guard b[i] == 0x74, b[i + 1] == 0x66, b[i + 2] == 0x64, b[i + 3] == 0x74 else { i += 1; continue } // tfdt
            var time = 0
            for k in 0..<8 { time = time << 8 | Int(b[i + 8 + k]) }
            time -= b[i - 17] == 2 ? 4000 : 1333 // tfhd's track, just before: sound at 48000, picture at 16000
            for k in 0..<8 { b[i + 8 + k] = UInt8(time >> (56 - 8 * k) & 255) }
            i += 16
            moved += 1
        }
        XCTAssertEqual(moved, 30)
        try Data(b).write(to: shelf.film(c.id))
        let asset = AVURLAsset(url: shelf.film(c.id), options: [AVURLAssetPreferPreciseDurationAndTimingKey: true])
        let length = try await asset.load(.duration).seconds
        XCTAssertEqual(length, 60, accuracy: 0.3)
        let player = AVPlayer(playerItem: AVPlayerItem(asset: asset))
        player.isMuted = true
        try await wait(20, "never ready") { player.currentItem?.status == .readyToPlay }
        _ = await player.seek(to: CMTime(seconds: 28, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
        player.play()
        try await wait(15, "stood still at the join") { player.currentTime().seconds > 33 }
        player.pause()
    }

    /// The app's player on the copy: the place, the lines beside it, no
    /// menus that need the server, one word at the stop.
    func testThePlayerPlaysACopyWithoutAServer() async throws {
        let c = try save()
        let film = Film(c, shelf, from: 52)
        let api = API(server: "https://m.example", token: "t", transport: NoNetwork())
        let play = PlayerModel(api: api, request: PlayRequest(media: "movie", tmdbId: 1), saved: film)
        await play.start()
        play.player.isMuted = true
        XCTAssertEqual(play.phase, .playing)
        XCTAssertEqual(play.duration, 60)
        XCTAssertEqual(play.watch?.audio.count, 1)
        XCTAssertEqual(play.watch?.subtitleSearch, false)
        try await wait(20, "it didn't play on from its place") { play.position > 53 && !play.paused && !play.buffering }
        try await wait(5, "no subtitle") { play.cues.first?.plainText == "Near the end" }
        play.close()
        XCTAssertEqual(film.stops.count, 1)
        XCTAssertGreaterThan(film.stops.first ?? 0, 52)
    }

    @MainActor
    private final class Film: SavedFilm {
        let watch: WatchOut
        let film: URL
        var info: TitleDetail? { nil }
        var episode: Episode? { nil }
        var poster: URL? { nil }
        var still: URL? { nil }
        var stops: [Double] = []
        private let shelf: SavedShelf
        private let id: String

        init(_ c: SavedCopy, _ shelf: SavedShelf, from place: Double) {
            watch = c.offlineWatch(from: place) { shelf.has(c.id, $0) }
            film = shelf.film(c.id)
            self.shelf = shelf
            id = c.id
        }

        func subtitle(_ c: SubChoice) -> URL { shelf.file(id, SavedCopy.file(c)) }
        func canOpen(_ next: WatchNext) -> Bool { false }
        func moved(to position: Double, duration: Double) {}
        func stopped(_ id: String, at position: Double, duration: Double) { stops.append(position) }
        func chose(_ c: SubChoice?) {}
        func delayed(_ onlineId: Int, by seconds: Double) {}
    }

    private struct NoNetwork: Transport {
        func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
            XCTFail("a saved copy asked the server for \(request.url?.path ?? "")")
            throw APIError.noConnection
        }
    }
}
