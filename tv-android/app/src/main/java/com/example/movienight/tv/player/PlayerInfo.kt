package com.example.movienight.tv.player

import android.media.MediaCodecList
import android.view.Display
import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import com.example.movienight.tv.attempt
import com.example.movienight.tv.ui.LocalNav
import com.example.movienight.tv.ui.Palette
import com.example.movienight.tv.ui.Tv
import kotlinx.coroutines.delay

/**
 * The info screen (Up or the remote's Info key): the poster, the title and
 * its line, the plot, who made it and who is in it, and under them the
 * file, what is done to it on the way and what reaches the TV, side by side
 * (PlayerFacts.kt). The picture plays on, dimmed, behind it; any direction,
 * OK or Back closes it.
 */
@Composable
internal fun InfoScreen(play: PlaySession) {
    val w = play.watch ?: return
    val api = LocalNav.current.api
    val info = play.info
    val episode = play.episodeInfo
    val lines = titleLines(w.title)
    Column(Modifier.fillMaxSize().padding(horizontal = Tv.safeX, vertical = Tv.safeY).testTag("player-info")) {
        Row(Modifier.weight(1f)) {
            val poster = info?.poster?.let { api.image(it, "w342") }
            if (poster != null) {
                AsyncImage(model = poster, contentDescription = null, contentScale = ContentScale.Crop,
                    modifier = Modifier.size(128.dp, 192.dp).background(Palette.surface2, RoundedCornerShape(10.dp))
                        .border(1.dp, Color(0x33FFFFFF), RoundedCornerShape(10.dp)))
                Spacer(Modifier.width(24.dp))
            }
            Column(Modifier.weight(1f)) {
                Text(lines.title, color = Color.White, fontSize = Tv.title, fontWeight = FontWeight.Black, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (lines.code != null) {
                    Text(listOfNotNull(lines.code.replace("E", " E"), episode?.name ?: lines.episode).joinToString(" · "),
                        color = Palette.accent, fontSize = Tv.body, fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                val meta = listOfNotNull(
                    (info?.year ?: w.year)?.toString(),
                    runtimeName(episode?.runtime ?: info?.runtime),
                    info?.certification?.takeIf { it.isNotBlank() },
                    info?.genres?.take(3)?.joinToString(", ")?.takeIf { it.isNotBlank() },
                ).joinToString("  ·  ")
                if (meta.isNotEmpty()) Text(meta, color = Palette.text2, fontSize = Tv.small, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 4.dp))
                val plot = episode?.overview?.takeIf { it.isNotBlank() } ?: info?.overview
                if (!plot.isNullOrBlank()) {
                    Text(plot, color = Palette.text, fontSize = Tv.body, maxLines = 3, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(top = 8.dp), lineHeight = Tv.body * 1.3f)
                }
                if (info != null && info.directors.isNotEmpty()) {
                    Field(info.directorLabel.ifBlank { "Director" }, info.directors.joinToString(", "))
                }
                info?.cast?.mapNotNull { c -> c.name?.let { n -> if (c.character.isNullOrBlank()) n else "$n as ${c.character}" } }?.take(4)
                    ?.takeIf { it.isNotEmpty() }?.let { Field("Cast", it.joinToString(",  "), top = 4.dp) }
            }
        }
        Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min).background(Color(0xD9141924), RoundedCornerShape(16.dp))
            .border(1.dp, Color(0x1FFFFFFF), RoundedCornerShape(16.dp)).padding(vertical = 16.dp)) {
            factColumns(w.file, playing(play)).forEachIndexed { i, c ->
                if (i > 0) Box(Modifier.width(1.dp).fillMaxHeight().background(Color(0x26FFFFFF)))
                Column(Modifier.weight(1f).padding(horizontal = 18.dp).testTag("info-column-$i")) {
                    Text(c.name, color = Color.White, fontSize = Tv.row, fontWeight = FontWeight.Bold)
                    Text(c.headline, color = Palette.accent, fontSize = Tv.small, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(top = 2.dp, bottom = 6.dp))
                    c.lines.forEach { (k, v) -> Field(k, v, lines = 2, top = 4.dp, names = 72.dp) }
                }
            }
        }
    }
}

@Composable
private fun Field(name: String, value: String, lines: Int = 1, top: androidx.compose.ui.unit.Dp = 8.dp, names: androidx.compose.ui.unit.Dp = 96.dp) {
    Row(Modifier.padding(top = top), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(name, color = Palette.text3, fontSize = Tv.small, fontWeight = FontWeight.Bold, modifier = Modifier.width(names), maxLines = 1)
        Text(value, color = Palette.text2, fontSize = Tv.small, maxLines = lines, overflow = TextOverflow.Ellipsis)
    }
}

/** The player and the TV as they are now; read again every second. */
@OptIn(UnstableApi::class)
@Composable
private fun playing(play: PlaySession): Playing {
    val w = play.watch
    val v = play.videoFormat
    val a = play.audioFormat
    val display = LocalView.current.display
    val ahead by produceState(play.player.totalBufferedDuration / 1000, play) {
        while (true) { value = play.player.totalBufferedDuration / 1000; delay(1000) }
    }
    val dolby = remember(play.videoDecoder) { play.videoDecoder?.let(::takesDolbyVision) ?: false }
    val sub = when (val c = play.subtitle) {
        null -> "Off"
        is SubChoice.Track -> w?.subtitles?.firstOrNull { it.index == c.index }?.label ?: "On"
        is SubChoice.Online -> play.online.firstOrNull { it.id == c.id }?.label ?: "On"
    }
    return Playing(
        mode = w?.mode ?: "",
        videoMime = v?.sampleMimeType, width = v?.width ?: 0, height = v?.height ?: 0, fps = v?.frameRate ?: 0f,
        colorTransfer = v?.colorInfo?.colorTransfer ?: -1,
        audioMime = a?.sampleMimeType, audioChannels = a?.channelCount ?: 0,
        language = a?.language ?: w?.audio?.firstOrNull { it.index == play.audio }?.language,
        subtitles = if (play.subtitle != null && play.delayS != 0.0) "$sub · ${signedSeconds(play.delayS)}" else sub,
        dolbyVisionDecoder = dolby,
        screenHdr = display?.let(::hdrOf),
        screenWidth = display?.mode?.physicalWidth ?: 0, screenHeight = display?.mode?.physicalHeight ?: 0, screenHz = display?.refreshRate ?: 0f,
        decodedSound = play.soundOut?.let { Util.isEncodingLinearPcm(it.first) }, outChannels = play.soundOut?.second ?: 0,
        bufferS = ahead, dropped = play.dropped,
    )
}

/** Whether the decoder of this name takes Dolby Vision itself. */
private fun takesDolbyVision(decoder: String): Boolean = attempt {
    MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos.any { c -> c.name == decoder && c.supportedTypes.any { it.equals("video/dolby-vision", ignoreCase = true) } }
}.getOrDefault(false)

/** The kinds of HDR the TV says its screen shows. */
@Suppress("DEPRECATION") // The mode's own list is Android 14's; TVs run older ones too.
private fun hdrOf(d: Display): Set<String> = d.hdrCapabilities?.supportedHdrTypes.orEmptySet().mapNotNull {
    when (it) {
        Display.HdrCapabilities.HDR_TYPE_DOLBY_VISION -> "Dolby Vision"
        Display.HdrCapabilities.HDR_TYPE_HDR10, Display.HdrCapabilities.HDR_TYPE_HDR10_PLUS -> "HDR10"
        Display.HdrCapabilities.HDR_TYPE_HLG -> "HLG"
        else -> null
    }
}.toSet()

private fun IntArray?.orEmptySet(): Set<Int> = this?.toSet() ?: emptySet()
