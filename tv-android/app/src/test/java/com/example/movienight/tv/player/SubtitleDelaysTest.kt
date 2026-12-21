package com.example.movienight.tv.player

import org.junit.Assert.*
import org.junit.Test

class SubtitleDelaysTest {
    private val saved = mutableMapOf<String, Float>()
    private fun read(keys: FileDelayKeys) = keys.read({ saved[it] }) { old, key, value ->
        saved.remove(old)
        if (value != null) saved[key] = value
    }

    @Test fun moviesKeepTheirExistingTrackKeys() {
        saved["subdelay:movie:44:2"] = 0.3f
        assertEquals(0.3f, read(fileDelayKeys("movie", 44, null, null, 2)))
        assertEquals(0f, read(fileDelayKeys("movie", 44, null, null, 3)))
    }

    @Test fun aShowDelayMovesOnlyOnceToTheEpisodeAndTrackThatUseIt() {
        saved["subdelay:tv:44:2"] = -0.5f
        val first = fileDelayKeys("tv", 44, 1, 1, 2)
        assertEquals(0f, read(fileDelayKeys("tv", 44, 1, 1, 3)))
        assertEquals(-0.5f, read(first))
        assertFalse(saved.containsKey("subdelay:tv:44:2"))
        assertEquals(0f, read(fileDelayKeys("tv", 44, 1, 2, 2)))
        assertEquals(0f, read(fileDelayKeys("tv", 44, 2, 1, 2)))
        assertEquals(-0.5f, read(first))
        saved.remove(first.key)
        assertEquals(0f, read(first))
    }

    @Test fun anExistingEpisodeValueWinsAndAnOldShowValueCannotReappear() {
        val keys = fileDelayKeys("tv", 44, 1, 1, 2)
        saved[keys.key] = 0.4f
        saved["subdelay:tv:44:2"] = -0.5f
        assertEquals(0.4f, read(keys))
        assertEquals(0f, read(fileDelayKeys("tv", 44, 1, 2, 2)))
    }

    @Test fun aQuickSwitchSavesBothDownloadsAndKeepsTheLastTapAfterStreamReplacement() {
        val changes = OnlineDelays()
        changes.set(9, -0.6)
        changes.set(8, 0.3)
        changes.set(9, 0.0)
        assertEquals(mapOf(8 to 0.3, 9 to 0.0), changes.drain())
        assertTrue(changes.drain().isEmpty())
        assertEquals(0.3, changes.value(8, 0.1), 0.0)
        assertEquals(0.0, changes.value(9, -0.6), 0.0)
        assertEquals(1.0, changes.value(7, 1.0), 0.0)
    }

    @Test fun removingOneDownloadPreservesAnotherWaitingSave() {
        val changes = OnlineDelays()
        changes.set(9, -0.6)
        changes.set(8, 0.3)
        changes.remove(9)
        assertEquals(mapOf(8 to 0.3), changes.drain())
        assertEquals(0.0, changes.value(9, 0.0), 0.0)
    }
}
