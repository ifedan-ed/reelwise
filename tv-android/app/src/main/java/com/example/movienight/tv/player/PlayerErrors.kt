package com.example.movienight.tv.player

import com.example.movienight.tv.crash.Caught

/** What the player does after a playback error. */
enum class AfterError {
    /** The file played as it is failed: the server's converted stream (HLS)
     * from the same second, and HLS for the rest of the play. */
    Converted,
    /** A stream from the server failed: the same kind of stream again, fresh. */
    Fresh,
    /** It failed again at once: "The stream stopped". */
    Fail,
}

/**
 * The rule after a playback error. A file played as it is ([direct]) that
 * the TV can't open (a decoder that refuses the file's setup, a container
 * Media3 can't read, the file's connection gone) is never tried again as
 * the file: the server converts what it must and sends HLS, which every
 * TV plays, so such a file never ends in "The stream stopped". A stream
 * already from the server gets one fresh copy ([retry], RetryBudget: an
 * expired ticket, a dropped connection) and then the failure is shown.
 */
fun afterError(direct: Boolean, retry: RetryBudget): AfterError = when {
    direct -> AfterError.Converted
    retry.failed() -> AfterError.Fresh
    else -> AfterError.Fail
}

/**
 * How a player error is reported (crash/CrashReports.kt, reportHandled):
 * level "error", handled, with tags that say what failed and on which
 * stream: Media3's error code, the stream's mode (direct or hls) and
 * source, the file's type, the codecs (the audio's server name, and Media3's
 * MIME types and codecs strings where it had read them), the renderer that
 * failed and the format it was given ([failedFormat], with the size of its
 * setup data: a decoder that refuses a file usually refuses that) and what
 * the player did next ([after]). Never the stream's address, its ticket or
 * the person.
 */
fun playbackCaught(
    errorCode: String,
    mode: String,
    source: String,
    fileType: String,
    audioCodec: String?,
    videoFormat: String?,
    audioFormat: String?,
    renderer: String?,
    failedFormat: String?,
    after: AfterError,
): Caught = Caught(
    level = "error",
    mechanism = "PlayerError",
    handled = true,
    tags = buildMap {
        put("kind", "playback")
        put("error_code", errorCode)
        put("stream", if (mode == "hls") "hls" else "direct")
        if (source.isNotEmpty()) put("source", source)
        if (fileType.isNotEmpty()) put("file", fileType)
        audioCodec?.takeIf { it.isNotEmpty() }?.let { put("audio_codec", it) }
        videoFormat?.takeIf { it.isNotEmpty() }?.let { put("video_format", it) }
        audioFormat?.takeIf { it.isNotEmpty() }?.let { put("audio_format", it) }
        renderer?.takeIf { it.isNotEmpty() }?.let { put("renderer", it) }
        failedFormat?.takeIf { it.isNotEmpty() }?.let { put("failed_format", it) }
        put("after", after.name.lowercase())
    },
)

/** The file type in a stream's address ("mkv" for .../stream.mkv), or "" when it names none. */
fun fileTypeOf(url: String): String {
    val last = url.substringBefore('?').substringBefore('#').substringAfterLast('/')
    return if ('.' in last) last.substringAfterLast('.').lowercase().take(8) else ""
}

/** A format as a report names it: MIME type, codecs string and the size of
 * its setup data ("audio/flac csd 105896 B"); null for none. */
fun formatTag(mime: String?, codecs: String?, setupBytes: Int): String? {
    if (mime.isNullOrEmpty()) return null
    return listOfNotNull(mime, codecs?.takeIf { it.isNotEmpty() }, if (setupBytes > 0) "csd $setupBytes B" else null).joinToString(" ")
}

/**
 * Test builds only (movienight://e2e-break-file, MainActivity): the next
 * file played as it is is asked for at an address the media host doesn't
 * serve, so it fails as a file the TV can't open would, and the walk sees
 * the player go on as HLS ([AfterError.Converted]) and the error reported.
 * Release builds never set it (PlaySession checks BuildConfig.E2E too).
 */
object E2eFaults {
    @Volatile private var brokenFile = false
    fun breakNextFile() { brokenFile = true }
    /** True once after [breakNextFile]. */
    fun takeBrokenFile(): Boolean = brokenFile.also { brokenFile = false }
}

/** [uri] with its last part swapped for one the media host answers 404 to. */
fun brokenFileUri(uri: String): String = uri.substringBeforeLast('/') + "/e2e-broken"
