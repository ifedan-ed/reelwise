package com.example.movienight.tv.player

import com.example.movienight.tv.api.WatchFile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PlayerFactsTest {
    private val dune = WatchFile(container = "mkv", sizeBytes = 14_230_000_000, bitRate = 12_640_000, video = "hevc", width = 1920, height = 800,
        fps = 23.976023976023978, hdr = "Dolby Vision", sound = "Dolby Atmos", soundChannels = 6)
    private val direct = Playing(mode = "direct", videoMime = "video/dolby-vision", width = 1920, height = 800, fps = 23.976f, colorTransfer = 6,
        audioMime = "audio/eac3-joc", audioChannels = 6, language = "eng", subtitles = "Off", dolbyVisionDecoder = true,
        screenHdr = setOf("Dolby Vision", "HDR10"), screenWidth = 3840, screenHeight = 2160, screenHz = 23.976f, decodedSound = false, bufferS = 48)

    private fun FactColumn.at(name: String) = lines.firstOrNull { it.first == name }?.second

    @Test fun aFileSentAsItIs() {
        val (file, way, tv) = factColumns(dune, direct)
        assertEquals("1080p · Dolby Vision · Dolby Atmos", file.headline)
        assertEquals("HEVC · 1920 × 800 · 23.976 fps", file.at("Picture"))
        assertEquals("MKV · 14.2 GB", file.at("Kind"))
        assertEquals("12.6 Mb/s", file.at("Speed"))
        assertEquals("Sent as it is", way.headline)
        assertEquals("Not changed", way.at("Picture"))
        assertEquals("48 s ahead", way.at("Loaded"))
        assertEquals(null, way.at("Skipped"))
        assertEquals("1080p · Dolby Vision · Dolby Atmos · 5.1", tv.headline)
        assertEquals("3840 × 2160 · 23.976 Hz", tv.at("Screen"))
        assertEquals("As it is, to your receiver", tv.at("Goes out"))
    }

    @Test fun aConvertedFileSaysWhatChanged() {
        val (_, way, tv) = factColumns(dune.copy(videoConverted = true, soundConverted = true, toneMapped = true),
            direct.copy(mode = "hls", videoMime = "video/avc", colorTransfer = 3, audioMime = "audio/mp4a-latm", audioChannels = 2,
                decodedSound = true, outChannels = 2, dropped = 3))
        assertEquals("Converted", way.headline)
        assertEquals("Converted to H.264", way.at("Picture"))
        assertEquals("Dolby Vision made into SDR", way.at("Colour"))
        assertEquals("Converted to AAC · 2.0", way.at("Sound"))
        assertEquals("3 pictures", way.at("Skipped"))
        assertEquals("SDR", tv.at("Colour"))
        assertEquals("Decoded by the TV", tv.at("Goes out"))
    }

    @Test fun onlyTheSoundOrNothingConverted() {
        val hls = direct.copy(mode = "hls")
        assertEquals("Sound converted", wayColumn(dune.copy(soundConverted = true), hls).headline)
        assertEquals("Repacked, not converted", wayColumn(dune, hls).headline)
    }

    @Test fun theColourThatReallyShows() {
        assertEquals("Dolby Vision", shownColour(direct))
        // No Dolby Vision decoder: the HDR10 picture under it plays.
        assertEquals("HDR10", shownColour(direct.copy(dolbyVisionDecoder = false)))
        assertEquals("HDR10, screen shows SDR", shownColour(direct.copy(videoMime = "video/hevc", screenHdr = emptySet())))
        assertEquals("SDR", shownColour(direct.copy(videoMime = "video/avc", colorTransfer = -1)))
    }

    @Test fun aFilmFromJellyfinHasNoFileColumn() {
        val c = factColumns(null, direct.copy(mode = "hls"))
        assertEquals(listOf("On the way", "At your TV"), c.map { it.name })
        assertEquals("Through the server", c[0].headline)
        assertTrue(c[0].lines.none { it.first == "Picture" })
    }

    @Test fun sizesAndRates() {
        assertEquals("640 MB", sizeName(640_300_000)); assertEquals(null, sizeName(0))
        assertEquals("25 fps", rateName(25f, "fps")); assertEquals("59.94 Hz", rateName(59.94f, "Hz"))
    }
}
