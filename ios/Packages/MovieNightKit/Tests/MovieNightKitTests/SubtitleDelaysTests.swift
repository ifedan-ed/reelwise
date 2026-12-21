import Foundation
import XCTest
@testable import MovieNightKit

final class SubtitleDelaysTests: XCTestCase {
    func testMovieKeysAndOneTimeSeriesMigration() throws {
        let suite = "delays." + UUID().uuidString
        let store = try XCTUnwrap(UserDefaults(suiteName: suite))
        defer { store.removePersistentDomain(forName: suite) }
        let movie = PlayRequest(media: "movie", tmdbId: 44)
        store.set(0.3, forKey: "player.subdelay.movie.44.2")
        XCTAssertEqual(movie.fileDelay(2, in: store), 0.3)
        XCTAssertEqual(movie.fileDelay(3, in: store), 0)
        let first = PlayRequest(media: "tv", tmdbId: 44, season: 1, episode: 1)
        let next = PlayRequest(media: "tv", tmdbId: 44, season: 1, episode: 2)
        let later = PlayRequest(media: "tv", tmdbId: 44, season: 2, episode: 1)
        store.set(-0.5, forKey: "player.subdelay.tv.44.2")
        XCTAssertEqual(first.fileDelay(3, in: store), 0)
        XCTAssertEqual(first.fileDelay(2, in: store), -0.5)
        XCTAssertNil(store.object(forKey: "player.subdelay.tv.44.2"))
        XCTAssertEqual(next.fileDelay(2, in: store), 0)
        XCTAssertEqual(later.fileDelay(2, in: store), 0)
        first.setFileDelay(0.4, for: 2, in: store)
        store.set(-0.5, forKey: "player.subdelay.tv.44.2")
        XCTAssertEqual(first.fileDelay(2, in: store), 0.4)
        XCTAssertEqual(next.fileDelay(2, in: store), 0)
        first.setFileDelay(0, for: 2, in: store)
        XCTAssertEqual(first.fileDelay(2, in: store), 0)
    }

    func testQuickSwitchDrainsBothDownloadsAndKeepsTheLastTapWhenTheStreamChanges() {
        var changes = OnlineDelays()
        changes.set(9, -0.6)
        changes.set(8, 0.3)
        changes.set(9, 0)
        XCTAssertEqual(changes.drain(), [8: 0.3, 9: 0])
        XCTAssertTrue(changes.drain().isEmpty)
        XCTAssertEqual(changes.value(8, fallback: 0.1), 0.3)
        XCTAssertEqual(changes.value(9, fallback: -0.6), 0)
        XCTAssertEqual(changes.value(7, fallback: 1), 1)
    }

    func testRemovalOnlyDiscardsTheDeletedDownloadsAdjustment() {
        var changes = OnlineDelays()
        changes.set(9, -0.6)
        changes.set(8, 0.3)
        changes.remove(9)
        XCTAssertEqual(changes.drain(), [8: 0.3])
        XCTAssertEqual(changes.value(9, fallback: 0), 0)
    }
}
