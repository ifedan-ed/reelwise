package com.example.movienight.tv.player

import com.example.movienight.tv.crash.crashEvent
import com.example.movienight.tv.crash.scrub
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PlayerErrorsTest {
    @Test fun aFileThatFailsGoesOnAsHlsEveryTime() {
        val r = RetryBudget(60_000)
        assertEquals(AfterError.Converted, afterError(direct = true, retry = r))
        assertEquals(AfterError.Converted, afterError(direct = true, retry = r))
        // The converted stream's own fresh try is still there.
        assertEquals(AfterError.Fresh, afterError(direct = false, retry = r))
    }

    @Test fun hlsGetsOneFreshStreamThenFails() {
        val r = RetryBudget(60_000)
        assertEquals(AfterError.Fresh, afterError(direct = false, retry = r))
        assertEquals(AfterError.Fail, afterError(direct = false, retry = r))
    }

    @Test fun theFileTypeComesFromTheAddressOnly() {
        assertEquals("mkv", fileTypeOf("https://m.example.org/stream/abc.def/stream.mkv"))
        assertEquals("mp4", fileTypeOf("/stream/abc/stream.MP4?x=1"))
        assertEquals("", fileTypeOf("https://m.example.org/stream/abc/stream"))
        assertEquals("m3u8", fileTypeOf("/stream/abc/main.m3u8"))
    }

    @Test fun formatsAreNamedWithTheirSetupSize() {
        assertEquals("audio/flac csd 105896 B", formatTag("audio/flac", null, 105_896))
        assertEquals("video/avc avc1.640029", formatTag("video/avc", "avc1.640029", 0))
        assertNull(formatTag(null, null, 3))
    }

    private fun caught() = playbackCaught(
        errorCode = "ERROR_CODE_DECODER_INIT_FAILED", mode = "direct", source = "library", fileType = "mkv",
        audioCodec = "flac", videoFormat = null, audioFormat = "audio/flac csd 105896 B",
        renderer = "MediaCodecAudioRenderer", failedFormat = "audio/flac csd 105896 B", after = AfterError.Converted,
    )

    @Test fun theReportNamesWhatFailedAndWhatCameNext() {
        val c = caught()
        assertEquals("error", c.level)
        assertTrue(c.handled)
        assertEquals("playback", c.tags["kind"])
        assertEquals("direct", c.tags["stream"])
        assertEquals("mkv", c.tags["file"])
        assertEquals("flac", c.tags["audio_codec"])
        assertEquals("audio/flac csd 105896 B", c.tags["failed_format"])
        assertEquals("converted", c.tags["after"])
        assertFalse(c.tags.containsKey("video_format"))
    }

    @Test fun theEventIsAHandledErrorWithNoTicket() {
        val e = IllegalStateException("Source error", java.io.IOException("Response code 404 for https://m.example.org/stream/m.SECRETTICKET/stream.mkv"))
        val event = crashEvent(e, "0123456789abcdef0123456789abcdef", 1.0, "movienight-tv@2.2.3+1016", "11", "SHIELD Android TV", caught())
        assertEquals("error", event["level"]!!.jsonPrimitive.content)
        val tags = event["tags"]!!.jsonObject
        assertEquals("tv", tags["app"]!!.jsonPrimitive.content)
        assertEquals("ERROR_CODE_DECODER_INIT_FAILED", tags["error_code"]!!.jsonPrimitive.content)
        val values = (event["exception"]!!.jsonObject["values"] as JsonArray).map { it as JsonObject }
        val mechanism = values.last()["mechanism"]!!.jsonObject
        assertEquals("PlayerError", mechanism["type"]!!.jsonPrimitive.content)
        assertEquals("true", mechanism["handled"]!!.jsonPrimitive.content)
        val text = event.toString()
        assertFalse(text, text.contains("SECRETTICKET"))
        assertTrue(text, text.contains("/stream/[ticket]/stream.mkv"))
    }

    @Test fun aStreamAddressLosesItsTicket() {
        assertEquals("GET https://m.example.org/stream/[ticket]/hls/3.m4s", scrub("GET https://m.example.org/stream/m.abc_DEF-1/hls/3.m4s"))
    }

    @Test fun aBrokenFileIsAskedForOnce() {
        assertFalse(E2eFaults.takeBrokenFile())
        E2eFaults.breakNextFile()
        assertTrue(E2eFaults.takeBrokenFile())
        assertFalse(E2eFaults.takeBrokenFile())
        assertEquals("https://m.example.org/stream/t/e2e-broken", brokenFileUri("https://m.example.org/stream/t/stream.mkv"))
    }
}
