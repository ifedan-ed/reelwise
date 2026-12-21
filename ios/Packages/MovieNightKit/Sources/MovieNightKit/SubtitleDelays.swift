import Foundation

extension PlayRequest {
    /// Previous versions stored the track against the series. The first
    /// episode to read the old entry takes it. Movie keys stay the same.
    private func delayKeys(_ track: Int) -> (key: String, previous: String?) {
        let base = "player.subdelay.\(media).\(tmdbId)"
        let old = "\(base).\(track)"
        guard media == "tv", let season, let episode else { return (old, nil) }
        return ("\(base).\(season).\(episode).\(track)", old)
    }

    public func fileDelay(_ track: Int, in store: UserDefaults = .standard) -> Double {
        let (key, previous) = delayKeys(track)
        if let previous, store.object(forKey: previous) != nil {
            if store.object(forKey: key) == nil {
                store.set(store.double(forKey: previous), forKey: key)
            }
            store.removeObject(forKey: previous)
        }
        return store.double(forKey: key)
    }

    public func setFileDelay(_ value: Double, for track: Int, in store: UserDefaults = .standard) {
        let (key, previous) = delayKeys(track)
        if value == 0 { store.removeObject(forKey: key) } else { store.set(value, forKey: key) }
        if let previous { store.removeObject(forKey: previous) }
    }
}

/// Edits belong to the download. The local value survives a replacement
/// HLS stream even if its list was fetched before the last save finished.
public struct OnlineDelays: Sendable {
    private var edited: [Int: Double] = [:]
    private var pending: Set<Int> = []

    public init() {}

    public mutating func set(_ id: Int, _ value: Double) {
        edited[id] = value
        pending.insert(id)
    }

    public func value(_ id: Int, fallback: Double) -> Double { edited[id] ?? fallback }

    public mutating func remove(_ id: Int) {
        edited[id] = nil
        pending.remove(id)
    }

    public mutating func drain() -> [Int: Double] {
        let batch = edited.filter { pending.contains($0.key) }
        pending.removeAll()
        return batch
    }
}
