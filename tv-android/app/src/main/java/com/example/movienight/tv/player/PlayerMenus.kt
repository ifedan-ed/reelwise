package com.example.movienight.tv.player

import com.example.movienight.tv.attempt
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.withFrameNanos
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.LocalContentColor
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.example.movienight.tv.api.SubtitleResult
import com.example.movienight.tv.ui.Icon
import com.example.movienight.tv.ui.Palette
import com.example.movienight.tv.ui.Tv
import java.util.Locale

private val Ink = Color(0xFF0B0D12)

/**
 * The menus, a panel on the right over the picture (the film plays on
 * behind it): Subtitles (Download subtitles, the delay, Off, those found
 * online with their remove button, the file's tracks), Download subtitles
 * (language, results, machine-translated ones on request), its language
 * list, Audio, Chapters and Speed. The choice in use has the focus when a
 * page opens. `go` moves between pages; Back (PlayerScreen) goes up one.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun PlayerMenu(play: PlaySession, menu: Menu, go: (Menu) -> Unit, close: () -> Unit) {
    val w = play.watch ?: return
    val focus = remember(menu) { FocusRequester() }
    // The choice in use takes the focus when a page opens, and again when a
    // removed subtitle takes the focused row with it. Its row is on screen
    // first: a lazy list composes only the rows on screen, so a choice
    // further down (the last of many subtitles found online) had no row to
    // take the focus, nothing in the panel had it, and the remote could move
    // nowhere (2026-12-13). A page opens with that row in the middle, before
    // it can be seen to move; after a removal the list glides there.
    val list = remember(menu) { LazyListState(selectedRow(play, menu)) }
    val stored = remember(menu) { intArrayOf(-1) }
    LaunchedEffect(menu, play.online.size) {
        val before = stored[0]
        stored[0] = play.online.size
        // One more in the list takes the focus from nothing.
        if (before in 0..play.online.size) return@LaunchedEffect
        withFrameNanos { }
        val row = selectedRow(play, menu)
        val shown = list.layoutInfo.visibleItemsInfo
        val size = (shown.firstOrNull { it.index == row } ?: shown.firstOrNull())?.size ?: 0
        val above = ((list.layoutInfo.viewportSize.height - size) / 2).coerceAtLeast(0)
        if (before < 0) list.scrollToItem(row, -above) else list.animateScrollToItem(row, -above)
        withFrameNanos { }
        attempt { focus.requestFocus() }
    }
    CompositionLocalProvider(LocalBringIntoViewSpec provides MenuScroll) {
    Box(Modifier.fillMaxSize()) {
        Column(
            Modifier.align(Alignment.CenterEnd).width(420.dp).fillMaxHeight()
                .background(Color(0xF20D0F14)).border(1.dp, Color(0x1AFFFFFF))
                .padding(horizontal = 18.dp, vertical = Tv.safeY),
        ) {
            when (menu) {
                Menu.Subtitles -> SubtitlesPage(play, focus, list, go, close)
                Menu.Search -> SearchPage(play, focus, list, go, close)
                Menu.Languages -> {
                    Head("Language", back = true)
                    val langs = play.languages?.languages.orEmpty()
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), state = list) {
                        itemsIndexed(langs) { i, l ->
                            val on = l.code == play.language
                            Item(l.name, on, { play.chooseLanguage(l.code); go(Menu.Search) }, "lang-${l.code}",
                                if (on || (i == 0 && langs.none { it.code == play.language })) Modifier.focusRequester(focus) else Modifier)
                        }
                    }
                }
                Menu.Audio -> {
                    Head("Audio")
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), state = list) {
                        itemsIndexed(w.audio) { i, a ->
                            val on = a.index == play.audio || (play.audio == null && i == 0)
                            Item(a.label, on, { play.chooseAudio(a.index); close() }, "menu-$i", if (on) Modifier.focusRequester(focus) else Modifier)
                        }
                    }
                }
                Menu.Chapters -> {
                    Head("Chapters")
                    val now = w.chapters.indexOfLast { it.startS * 1000 <= play.position }.coerceAtLeast(0)
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), state = list) {
                        itemsIndexed(w.chapters) { i, c ->
                            Item(c.name.ifBlank { "Chapter ${i + 1}" }, i == now, { play.seekTo((c.startS * 1000).toLong()); close() }, "chapter-$i",
                                if (i == now) Modifier.focusRequester(focus) else Modifier, detail = clock((c.startS * 1000).toLong()))
                        }
                    }
                }
                Menu.Speed -> {
                    Head("Speed")
                    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), state = list) {
                        itemsIndexed(SPEEDS) { i, x ->
                            val on = x == play.speed
                            Item(if (x == 1f) "Normal" else "${trimSpeed(x)}×", on, { play.chooseSpeed(x); close() }, "speed-$i",
                                if (on) Modifier.focusRequester(focus) else Modifier)
                        }
                    }
                }
            }
        }
    }
    }
}

/**
 * A menu moves only when the focus nears its edge, and then keeps one more
 * row in sight that way (a TV's default pulls every focused row to a third
 * of the way down).
 */
@OptIn(ExperimentalFoundationApi::class)
private val MenuScroll = object : BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float =
        menuScroll(offset, size, containerSize)
}

internal fun menuScroll(offset: Float, size: Float, containerSize: Float): Float {
    val margin = size.coerceAtMost((containerSize - size) / 2).coerceAtLeast(0f)
    return when {
        offset < margin -> offset - margin
        offset + size > containerSize - margin -> offset + size - (containerSize - margin)
        else -> 0f
    }
}

/** The row of the page's choice in its list (0: the first row). */
private fun selectedRow(play: PlaySession, menu: Menu): Int {
    val w = play.watch ?: return 0
    return when (menu) {
        Menu.Subtitles -> play.subtitle?.let { subtitleRow(play, it) } ?: 0
        Menu.Search -> 0
        Menu.Languages -> play.languages?.languages.orEmpty().indexOfFirst { it.code == play.language }.coerceAtLeast(0)
        Menu.Audio -> w.audio.indexOfFirst { it.index == play.audio }.coerceAtLeast(0)
        Menu.Chapters -> w.chapters.indexOfLast { it.startS * 1000 <= play.position }.coerceAtLeast(0)
        Menu.Speed -> SPEEDS.indexOf(play.speed).coerceAtLeast(0)
    }
}

/** A subtitle's row on the Subtitles page (Off is row 0, then those
 * found online, then the file's tracks); null when it isn't listed. */
private fun subtitleRow(play: PlaySession, c: SubChoice): Int? {
    val w = play.watch ?: return null
    return when (c) {
        is SubChoice.Track -> w.subtitles.indexOfFirst { it.index == c.index }.takeIf { it >= 0 }?.let { 1 + play.online.size + it }
        is SubChoice.Online -> play.online.indexOfFirst { it.id == c.id }.takeIf { it >= 0 }?.let { 1 + it }
    }
}

@Composable
private fun SubtitlesPage(play: PlaySession, focus: FocusRequester, list: LazyListState, go: (Menu) -> Unit, close: () -> Unit) {
    val w = play.watch ?: return
    Head("Subtitles")
    val current = play.subtitle
    // A choice no longer in the list (a removed subtitle): Off takes the focus.
    val listed = current == null || subtitleRow(play, current) != null
    // Above the list, not at its end: with a file's twenty tracks they were
    // far below the screen.
    if (w.subtitleSearch) Item("Download subtitles", false, { play.openSearch(); go(Menu.Search) }, "menu-download", icon = "download")
    // The delay: earlier and later by a tenth of a second.
    Row(Modifier.padding(top = 6.dp, bottom = 10.dp, start = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        Text("Delay", color = Palette.text2, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
        IconButton("minus", "Subtitles earlier", { play.shiftDelay(-DELAY_STEP) }, "delay-less", enabled = current != null)
        Text(signedSeconds(play.delayS), color = Color.White, fontSize = Tv.body, fontWeight = FontWeight.Bold,
            modifier = Modifier.width(90.dp).testTag("delay-value"), textAlign = androidx.compose.ui.text.style.TextAlign.Center)
        IconButton("plus", "Subtitles later", { play.shiftDelay(DELAY_STEP) }, "delay-more", enabled = current != null)
    }
    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), state = list, modifier = Modifier.testTag("menu-subtitles")) {
        item {
            Item("Off", current == null, { play.chooseSubtitle(null); close() }, "menu-0", if (current == null || !listed) Modifier.focusRequester(focus) else Modifier)
        }
        itemsIndexed(play.online) { i, o ->
            val on = current == SubChoice.Online(o.id)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Item(o.label, on, { play.chooseSubtitle(SubChoice.Online(o.id)); close() }, "menu-online-$i",
                    (if (on) Modifier.focusRequester(focus) else Modifier).weight(1f),
                    detail = o.release.lineSequence().firstOrNull()?.takeIf { it.isNotBlank() })
                if (o.canRemove) {
                    Spacer(Modifier.width(6.dp))
                    IconButton("trash", "Remove ${o.label}", { play.remove(o) }, "menu-remove-$i")
                }
            }
        }
        itemsIndexed(w.subtitles) { i, t ->
            val on = current == SubChoice.Track(t.index)
            Item(t.label, on, { play.chooseSubtitle(SubChoice.Track(t.index)); close() }, "menu-${i + 1}",
                if (on) Modifier.focusRequester(focus) else Modifier,
                detail = if (t.kind == "image" && w.mode == "hls") "burnt in" else null)
        }
    }
}

@Composable
private fun SearchPage(play: PlaySession, focus: FocusRequester, list: LazyListState, go: (Menu) -> Unit, close: () -> Unit) {
    Head("Download subtitles", back = true)
    val f = play.found
    val langName = play.languages?.languages?.firstOrNull { it.code == play.language }?.name ?: play.language.uppercase(Locale.ROOT)
    val first = remember { FocusRequester() }
    // Once results come in, the best one has the focus.
    LaunchedEffect(f) { if (f != null && f.results.isNotEmpty()) attempt { first.requestFocus() } }
    LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), state = list, modifier = Modifier.testTag("search-results")) {
        item {
            Item("Language", false, { go(Menu.Languages) }, "search-language", Modifier.focusRequester(focus), detail = langName, icon = "globe")
        }
        if (play.searching) item { Note("Searching…", "search-busy") }
        if (f != null) {
            f.notes.forEach { n -> item { Note(n) } }
            if (!play.searching && f.results.isEmpty()) item { Note("Nothing found", "search-none") }
            results(f.results, play, first, close)
            if (f.hidden > 0 && !play.machine) {
                item { Item("Machine translated (${f.hidden})", false, { play.showMachine() }, "search-machine") }
            }
        }
    }
}

private fun LazyListScope.results(rs: List<SubtitleResult>, play: PlaySession, first: FocusRequester, close: () -> Unit) {
    itemsIndexed(rs) { i, r ->
        val name = r.release.lineSequence().firstOrNull()?.takeIf { it.isNotBlank() } ?: r.sourceLabel
        val meta = listOfNotNull(r.sourceLabel.ifBlank { null }, r.downloads.takeIf { it > 0 }?.let { "%,d downloads".format(Locale.ENGLISH, it) }).joinToString(" · ")
        val tags = listOfNotNull("Match".takeIf { r.hashMatch }, "HI".takeIf { r.hearingImpaired }, "MT".takeIf { r.machine })
        Surface(
            onClick = { play.pick(r, close) },
            enabled = r.available && !play.picking,
            modifier = Modifier.fillMaxWidth().testTag("result-$i").then(if (i == 0) Modifier.focusRequester(first) else Modifier),
            shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(10.dp)),
            colors = ClickableSurfaceDefaults.colors(containerColor = Color.Transparent, focusedContainerColor = Color.White,
                contentColor = Palette.text, focusedContentColor = Ink, disabledContainerColor = Color.Transparent, disabledContentColor = Palette.text3),
        ) {
            Row(Modifier.padding(horizontal = 12.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(name, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (meta.isNotEmpty()) Text(meta, fontSize = Tv.small, color = LocalContentColor.current.copy(alpha = 0.7f), maxLines = 1)
                }
                tags.forEach { t ->
                    Spacer(Modifier.width(6.dp))
                    Text(t, fontSize = Tv.small, fontWeight = FontWeight.Bold, color = if (t == "Match") Palette.ok else LocalContentColor.current,
                        modifier = Modifier.border(1.dp, LocalContentColor.current.copy(alpha = 0.5f), RoundedCornerShape(5.dp)).padding(horizontal = 5.dp, vertical = 1.dp))
                }
                Spacer(Modifier.width(8.dp))
                Icon("download", LocalContentColor.current, size = 20.dp)
            }
        }
    }
}

@Composable
private fun Head(text: String, back: Boolean = false) {
    Row(Modifier.padding(bottom = 10.dp, start = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        if (back) { Icon("left", Palette.text3, size = 18.dp); Spacer(Modifier.width(6.dp)) }
        Text(text, color = Palette.text3, fontSize = Tv.small, fontWeight = FontWeight.Bold)
    }
}

@Composable
private fun Note(text: String, tag: String = "search-note") {
    Text(text, color = Palette.text2, fontSize = Tv.body, modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp).testTag(tag))
}

/** One row of a menu: a tick on the choice in use, the name, a detail on the right. */
@Composable
private fun Item(label: String, on: Boolean, onClick: () -> Unit, tag: String, modifier: Modifier = Modifier, detail: String? = null, icon: String? = null) {
    Surface(
        onClick = onClick,
        modifier = modifier.fillMaxWidth().testTag(tag),
        shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(10.dp)),
        colors = ClickableSurfaceDefaults.colors(containerColor = if (on) Palette.accent.copy(alpha = 0.18f) else Color.Transparent,
            focusedContainerColor = Color.White, contentColor = if (on) Palette.accent else Palette.text, focusedContentColor = Ink),
    ) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(22.dp)) {
                if (on) Icon("check", LocalContentColor.current, size = 20.dp) else if (icon != null) Icon(icon, LocalContentColor.current, size = 20.dp)
            }
            Spacer(Modifier.width(8.dp))
            Column(Modifier.weight(1f)) {
                Text(label, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (detail != null && icon == null) Text(detail, fontSize = Tv.small, color = LocalContentColor.current.copy(alpha = 0.7f), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (detail != null && icon != null) Text(detail, fontSize = Tv.body, fontWeight = FontWeight.SemiBold, maxLines = 1)
        }
    }
}

/** A small square button with an icon (remove, delay). */
@Composable
private fun IconButton(icon: String, label: String, onClick: () -> Unit, tag: String, enabled: Boolean = true) {
    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.size(44.dp).testTag(tag).semantics { contentDescription = label },
        shape = ClickableSurfaceDefaults.shape(RoundedCornerShape(10.dp)),
        colors = ClickableSurfaceDefaults.colors(containerColor = Color(0x1AFFFFFF), focusedContainerColor = Color.White,
            contentColor = Color.White, focusedContentColor = Ink, disabledContainerColor = Color(0x0DFFFFFF), disabledContentColor = Palette.text3),
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Icon(icon, LocalContentColor.current, size = 22.dp) }
    }
}
