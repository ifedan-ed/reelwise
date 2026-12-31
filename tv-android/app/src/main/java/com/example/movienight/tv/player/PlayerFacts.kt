package com.example.movienight.tv.player

import com.example.movienight.tv.api.WatchFile
import java.util.Locale

// The info screen's three columns, left to right: the file, what is done to
// it on the way, and what reaches the TV. Plain functions of plain values,
// so they are tested without a TV (PlayerFactsTest.kt).

/** One column: its name, what it comes to in a few words, and the details. */
data class FactColumn(val name: String, val headline: String, val lines: List<Pair<String, String>>)

/** What the player and the TV say of themselves while it plays. */
data class Playing(
    /** "direct" (the file itself) or "hls". */
    val mode: String,
    /** The stream as it arrives. */
    val videoMime: String?,
    val width: Int,
    val height: Int,
    val fps: Float,
    val colorTransfer: Int,
    val audioMime: String?,
    val audioChannels: Int,
    val language: String?,
    val subtitles: String,
    /** The picture's decoder takes Dolby Vision (not only the HDR10 picture under it). */
    val dolbyVisionDecoder: Boolean = false,
    /** What the TV says its screen shows: "Dolby Vision", "HDR10", "HLG"; null: not asked. */
    val screenHdr: Set<String>? = null,
    val screenWidth: Int = 0,
    val screenHeight: Int = 0,
    val screenHz: Float = 0f,
    /** The sound's way out: true decoded here, false sent on as it is, null not started. */
    val decodedSound: Boolean? = null,
    val outChannels: Int = 0,
    val bufferS: Long = 0,
    val dropped: Int = 0,
)

/** 14.2 GB, 640 MB. */
fun sizeName(bytes: Long): String? = when {
    bytes <= 0 -> null
    bytes >= 1_000_000_000 -> "%.1f GB".format(Locale.ROOT, bytes / 1e9)
    else -> "${bytes / 1_000_000} MB"
}

/** 23.976 fps, 25 fps. */
fun rateName(r: Float, unit: String): String? =
    if (r <= 0) null else "%.3f".format(Locale.ROOT, r).trimEnd('0').trimEnd('.') + " " + unit

/** The server's codec names (WatchFile.video) in the words the player uses. */
fun fileCodecName(codec: String): String? = when (codec) {
    "" -> null
    "h264" -> "H.264"
    "hevc" -> "HEVC"
    "av1" -> "AV1"
    "vp9" -> "VP9"
    "mpeg2video" -> "MPEG-2"
    "mpeg4" -> "MPEG-4"
    "vc1" -> "VC-1"
    else -> codec.uppercase(Locale.ROOT)
}

private fun words(vararg s: String?): String = s.filterNot { it.isNullOrEmpty() }.joinToString(" · ")

private fun MutableList<Pair<String, String>>.line(name: String, vararg s: String?) {
    words(*s).takeIf { it.isNotEmpty() }?.let { add(name to it) }
}

fun fileColumn(f: WatchFile): FactColumn = FactColumn("The file",
    words(resolutionBadge(f.width, f.height), f.hdr, f.sound),
    buildList {
        line("Picture", fileCodecName(f.video), if (f.width > 0) "${f.width} × ${f.height}" else null, rateName(f.fps.toFloat(), "fps"))
        if (f.video.isNotEmpty()) line("Colour", f.hdr.ifEmpty { "SDR" })
        line("Sound", f.sound, channelsName(f.soundChannels))
        line("Kind", f.container.uppercase(Locale.ROOT), sizeName(f.sizeBytes))
        if (f.bitRate > 0) line("Speed", "%.1f Mb/s".format(Locale.ROOT, f.bitRate / 1e6))
    })

fun wayColumn(f: WatchFile?, p: Playing): FactColumn = FactColumn("On the way",
    when {
        p.mode != "hls" -> "Sent as it is"
        f == null -> "Through the server"
        f.videoConverted -> "Converted"
        f.soundConverted -> "Sound converted"
        else -> "Repacked, not converted"
    },
    buildList {
        if (f != null) {
            line("Picture", if (f.videoConverted) "Converted to ${videoCodecName(p.videoMime) ?: "H.264"}" else "Not changed")
            if (f.toneMapped) line("Colour", "${f.hdr} made into SDR")
            if (f.sound.isNotEmpty()) line("Sound", if (f.soundConverted) "Converted to ${words(audioCodecName(p.audioMime), channelsName(p.audioChannels))}" else "Not changed")
        }
        line("Subtitles", p.subtitles)
        line("Stream", if (p.mode == "hls") "HLS" else "Direct")
        line("Loaded", "${p.bufferS} s ahead")
        if (p.dropped > 0) line("Skipped", if (p.dropped == 1) "1 picture" else "${p.dropped} pictures")
    })

/** The picture's colour as it leaves the player: a Dolby Vision file on a
 * TV without it plays the HDR10 picture under it, and a screen that says it
 * shows no HDR gets it turned into an ordinary one. */
fun shownColour(p: Playing): String {
    val sent = hdrBadge(p.videoMime, p.colorTransfer) ?: return "SDR"
    val hdr = if (sent == "Dolby Vision" && !p.dolbyVisionDecoder) "HDR10" else sent
    val screen = p.screenHdr ?: return hdr
    return if (hdr in screen) hdr else "$hdr, screen shows SDR"
}

fun tvColumn(p: Playing): FactColumn {
    val colour = shownColour(p)
    val sound = when (p.decodedSound) {
        null -> null
        true -> words("PCM", channelsName(p.outChannels))
        false -> words(audioCodecName(p.audioMime), channelsName(p.audioChannels))
    }
    return FactColumn("At your TV", words(resolutionBadge(p.width, p.height), colour.substringBefore(","), sound),
        buildList {
            line("Picture", videoCodecName(p.videoMime), if (p.width > 0) "${p.width} × ${p.height}" else null)
            line("Colour", colour)
            if (p.screenWidth > 0) line("Screen", "${p.screenWidth} × ${p.screenHeight}", rateName(p.screenHz, "Hz"))
            if (sound != null) {
                line("Sound", sound, languageName(p.language))
                line("Goes out", if (p.decodedSound == true) "Decoded by the TV" else "As it is, to your receiver")
            }
        })
}

/** The columns there is something to say for: a film from Jellyfin comes
 * without its file's facts. */
fun factColumns(f: WatchFile?, p: Playing): List<FactColumn> = listOfNotNull(f?.let(::fileColumn), wayColumn(f, p), tvColumn(p))
