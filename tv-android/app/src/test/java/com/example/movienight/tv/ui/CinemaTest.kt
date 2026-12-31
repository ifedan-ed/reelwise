package com.example.movienight.tv.ui

import com.example.movienight.tv.api.Card
import com.example.movienight.tv.api.UpNext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CinemaTest {
    private val clear = 0x00000000
    private val black = 0xFF101010.toInt()
    private val white = 0xFFFFFFFF.toInt()
    private val red = 0xFFC01010.toInt()

    @Test fun blackLetteringIsDrawnWhite() {
        assertTrue(unseenOnBlack(List(50) { clear } + List(20) { black }))
        assertFalse(unseenOnBlack(List(50) { clear } + List(20) { white }))
        // Black with a coloured part keeps its colours.
        assertFalse(unseenOnBlack(List(16) { black } + List(4) { red }))
        assertFalse(unseenOnBlack(List(10) { clear }))
    }

    @Test fun whatTheFocusedCardShows() {
        val s = Card(key = "movie:603", mediaType = "movie", tmdbId = 603, title = "The Matrix", year = 1999, vote = 8.2,
            genres = listOf("Action", "Science Fiction", "Drama"), quality = listOf("4K", "Dolby Vision")).spot()
        assertEquals("1999  ·  Movie  ·  ★ 8.2  ·  Action, Science Fiction", s.line)
        assertEquals(listOf("4K", "Dolby Vision"), s.quality)
        assertEquals("movie" to 603, s.media to s.id)
        val e = UpNext(title = "Severance", subtitle = "S1 E2", mediaType = "tv", tmdbId = 95396, quality = listOf("1080p")).spot()
        assertEquals("tv" to 95396, e.media to e.id)
        assertEquals(listOf("1080p"), e.quality)
    }
}
