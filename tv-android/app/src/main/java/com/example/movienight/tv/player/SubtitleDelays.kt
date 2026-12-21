package com.example.movienight.tv.player

/** Older versions stored a TV track's offset against the whole show. A
 * season or episode is never inferred from a title. The first play that
 * uses the old entry moves it into the current episode in one edit. */
internal data class FileDelayKeys(val key: String, val previous: String?) {
    fun read(get: (String) -> Float?, move: (String, String, Float?) -> Unit): Float {
        val current = get(key)
        val old = previous?.let(get)
        if (previous != null && old != null) move(previous, key, if (current == null) old else null)
        return current ?: old ?: 0f
    }
}

internal fun fileDelayKeys(media: String, id: Int, season: Int?, episode: Int?, track: Int): FileDelayKeys {
    val old = "subdelay:$media:$id:$track"
    return if (media == "tv" && season != null && episode != null) {
        FileDelayKeys("subdelay:$media:$id:$season:$episode:$track", old)
    } else FileDelayKeys(old, null)
}

/** A language switch must not discard a save for the previous download.
 * Keep edits for this play even when replacing an HLS stream returns a
 * list from before those edits. All operations run on the player thread. */
internal class OnlineDelays {
    private val edited = mutableMapOf<Int, Double>()
    private val pending = mutableSetOf<Int>()

    fun set(id: Int, value: Double) {
        edited[id] = value
        pending.add(id)
    }

    fun value(id: Int, fallback: Double) = edited[id] ?: fallback

    fun remove(id: Int) {
        edited.remove(id)
        pending.remove(id)
    }

    fun drain(): Map<Int, Double> {
        val batch = pending.associateWith { edited.getValue(it) }
        pending.clear()
        return batch
    }
}
