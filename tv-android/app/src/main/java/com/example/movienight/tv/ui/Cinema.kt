package com.example.movienight.tv.ui

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.Text
import coil3.Image as Picture
import coil3.SingletonImageLoader
import coil3.compose.asPainter
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import coil3.request.allowHardware
import coil3.toBitmap
import com.example.movienight.tv.api.Api
import com.example.movienight.tv.api.Logo
import com.example.movienight.tv.attempt
import kotlinx.coroutines.delay

// Home's top half: the focused title's picture across the whole screen, its
// own lettering, a line of facts and its story.

/** How long the focus rests on a card before its picture and lettering are
 * asked for: running along a row loads none of those passed. */
private const val SETTLE_MS = 140L

/** After this long without its lettering, a title's name is written out. */
private const val NAME_AFTER_MS = 450L

/** The picture at [url], loaded whole before it takes the place of the one
 * before it, so the screen never blinks dark between two titles. */
@Composable
private fun rememberPicture(url: String?): Picture? {
    val context = LocalContext.current
    var shown by remember { mutableStateOf<Picture?>(null) }
    LaunchedEffect(url) {
        if (url == null) { shown = null; return@LaunchedEffect }
        if (shown != null) delay(SETTLE_MS)
        val r = SingletonImageLoader.get(context).execute(ImageRequest.Builder(context).data(url).build())
        shown = (r as? SuccessResult)?.image
    }
    return shown
}

/** The title's picture over the whole screen, darker to the left and at the
 * bottom, where the words and the rows are. */
@Composable
fun CinemaBackdrop(url: String?) {
    val picture = rememberPicture(url)
    Box(Modifier.fillMaxSize().background(Palette.bg)) {
        Crossfade(picture, animationSpec = tween(420), label = "backdrop") { p ->
            if (p != null) {
                Image(p.asPainter(LocalContext.current), contentDescription = null, contentScale = ContentScale.Crop,
                    alignment = Alignment.TopCenter, modifier = Modifier.fillMaxSize().testTag("backdrop"))
            }
        }
        Box(Modifier.fillMaxSize().background(Brush.horizontalGradient(
            0f to Palette.bg.copy(alpha = 0.86f), 0.34f to Palette.bg.copy(alpha = 0.55f), 0.68f to Color.Transparent)))
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(
            0f to Palette.bg.copy(alpha = 0.42f), 0.16f to Color.Transparent, 0.34f to Palette.bg.copy(alpha = 0.12f),
            0.56f to Palette.bg.copy(alpha = 0.72f), 0.78f to Palette.bg.copy(alpha = 0.93f), 1f to Palette.bg)))
    }
}

/** Cards that have gone past the left edge fade out under the rail's icons. */
@Composable
fun RailShade() {
    Box(Modifier.fillMaxHeight().width(92.dp).background(Brush.horizontalGradient(
        0f to Palette.bg.copy(alpha = 0.92f), 0.6f to Palette.bg.copy(alpha = 0.75f), 1f to Color.Transparent)))
}

/** A title's lettering, ready to draw. [dark]: black lettering, made for a
 * light page, is drawn white. */
private class Lettering(val picture: Picture, val dark: Boolean)

/** The lettering found so far, and the titles that have none, so a title
 * seen again shows its own at once. */
private object Letterings {
    val known = object : LinkedHashMap<String, Lettering?>(64, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Lettering?>) = size > 60
    }

    suspend fun load(context: android.content.Context, api: Api, media: String, id: Int): Lettering? {
        // Asked of the server and not answered: not kept, so asked again.
        val path = api.get<Logo>("/api/v1/title/$media/$id/logo").logo
        val url = api.image(path, "w500") ?: return null
        val r = SingletonImageLoader.get(context).execute(ImageRequest.Builder(context).data(url).allowHardware(false).build())
        val p = (r as? SuccessResult)?.image ?: return null
        val b = p.toBitmap()
        val pixels = ArrayList<Int>()
        for (y in 0 until b.height step maxOf(1, b.height / 24)) for (x in 0 until b.width step maxOf(1, b.width / 60)) pixels += b.getPixel(x, y)
        return Lettering(p, unseenOnBlack(pixels))
    }
}

/** Whether lettering of these ARGB pixels would be lost on a dark picture:
 * nearly all of what is not clear is near black. */
fun unseenOnBlack(pixels: List<Int>): Boolean {
    val solid = pixels.filter { it ushr 24 > 128 }
    if (solid.isEmpty()) return false
    val dark = solid.count { maxOf(it shr 16 and 0xff, it shr 8 and 0xff, it and 0xff) < 70 }
    return dark >= solid.size * 0.9
}

/** The title in its own lettering, or its name when it has none. The space
 * is the same for both, so nothing under it moves. */
@Composable
private fun TitleArt(spot: Spot) {
    val context = LocalContext.current
    val api = LocalNav.current.api
    val key = "${spot.media}:${spot.id}"
    var art by remember(key) { mutableStateOf(Letterings.known[key]) }
    var name by remember(key) { mutableStateOf(spot.id == null || (key in Letterings.known && Letterings.known[key] == null)) }
    LaunchedEffect(key) {
        val id = spot.id ?: return@LaunchedEffect
        if (key in Letterings.known) return@LaunchedEffect
        delay(SETTLE_MS)
        attempt { Letterings.load(context, api, spot.media, id) }
            .onSuccess { Letterings.known[key] = it; art = it }
        if (art == null) name = true
    }
    LaunchedEffect(key) { delay(NAME_AFTER_MS); if (art == null) name = true }
    Box(Modifier.height(86.dp).testTag("spot-title").semantics { contentDescription = spot.title }, contentAlignment = Alignment.BottomStart) {
        val a = art
        if (a != null) {
            Image(a.picture.asPainter(context), contentDescription = null, contentScale = ContentScale.Fit, alignment = Alignment.BottomStart,
                colorFilter = if (a.dark) ColorFilter.tint(Color.White) else null,
                modifier = Modifier.height(86.dp).widthIn(max = 330.dp).testTag("spot-logo"))
        } else if (name) {
            Text(spot.title, color = Palette.text, fontSize = Tv.hero, lineHeight = Tv.hero * 1.12f, fontWeight = FontWeight.Black,
                maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}

/** What the focused card is about, over its picture. */
@Composable
fun Spotlight(spot: Spot, modifier: Modifier = Modifier) {
    Column(modifier.widthIn(max = 620.dp), verticalArrangement = Arrangement.Bottom) {
        spot.kicker?.let {
            Text(it.uppercase(), color = Palette.accent, fontSize = Tv.small, fontWeight = FontWeight.Bold, letterSpacing = Tv.small * 0.1f,
                modifier = Modifier.padding(bottom = 4.dp))
        }
        TitleArt(spot)
        Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            if (spot.line.isNotEmpty()) {
                Text(spot.line, color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1,
                    overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
            }
            spot.quality.forEach { QualityBadge(it) }
        }
        // Two lines whatever the story's length: the rows stay where they are.
        Text(spot.overview ?: "", color = Palette.text, fontSize = Tv.body, lineHeight = Tv.body * 1.3f, minLines = 2, maxLines = 2,
            overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 6.dp))
    }
}

/** 4K, Dolby Vision, HDR10, Dolby Atmos: what the file is. */
@Composable
fun QualityBadge(text: String) {
    Text(text, color = Palette.text, fontSize = Tv.small, fontWeight = FontWeight.Bold, maxLines = 1,
        modifier = Modifier.background(Color(0xA6101620), RoundedCornerShape(5.dp))
            .border(1.dp, Color(0x40FFFFFF), RoundedCornerShape(5.dp)).padding(horizontal = 7.dp, vertical = 2.dp).testTag("quality"))
}
