package dev.protoflix.tv.ui.screens

import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Collection
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.Person
import dev.protoflix.core.api.SagaPart
import dev.protoflix.core.api.roles
import dev.protoflix.core.api.rolesByTitle
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/** A role in words, as under a poster or in a person's head: « Réalisation ». Null for a role the app does not know. */
fun roleWord(context: Context, role: String): String? = when (role) {
    "actor", "cast" -> context.getString(R.string.role_actor)
    "director" -> context.getString(R.string.role_director)
    "writer" -> context.getString(R.string.role_writer)
    "creator" -> context.getString(R.string.role_creator)
    else -> null
}

/** A day written YYYY-MM-DD, in the TV's language; as it came when it cannot be read. */
private fun day(iso: String): String =
    runCatching { LocalDate.parse(iso).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.LONG)) }.getOrDefault(iso)

/** Someone credited: who they are (the provider's photo, roles, dates, biography), then what this account can see of them. */
@Composable
fun PersonScreen(args: Screen.Person) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val context = LocalContext.current
    val loaded by rememberLoad("person:${args.id}") {
        coroutineScope {
            val person = async { runCatching { session.api!!.person(args.id) }.getOrNull() }
            val items = async { session.api!!.items(person = args.id, sort = "year_desc", limit = 60).items }
            person.await() to items.await()
        }
    }
    when (val l = loaded) {
        Load.Loading -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        is Load.Failed -> Box(Modifier.fillMaxSize().background(Tok.Bg)) { ErrorPage(l.error) }
        is Load.Ready -> {
            val (person, items) = l.value
            val byTitle = person?.rolesByTitle { roleWord(context, it) }.orEmpty()
            LazyVerticalGrid(
                GridCells.Fixed(6),
                Modifier.fillMaxSize().background(Tok.Bg),
                contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
                horizontalArrangement = Arrangement.spacedBy(28.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                item(span = { GridItemSpan(maxLineSpan) }, contentType = "head") { PersonHead(person, args.name) }
                itemsIndexed(items, key = { _, it -> it.id }, contentType = { _, _ -> "poster" }) { i, item ->
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        PosterCard(item, "item:${item.id}", default = i == 0, onFocus = {}) { nav.push(Screen.Title(item.id)) }
                        byTitle[item.id]?.let { T(it.joinToString(", "), Type.Small, Tok.TextMuted, maxLines = 1) }
                    }
                }
            }
        }
    }
}

@Composable
private fun PersonHead(p: Person?, name: String) {
    val context = LocalContext.current
    Row(Modifier.padding(bottom = 24.dp), horizontalArrangement = Arrangement.spacedBy(40.dp)) {
        p?.photo_url?.let { url ->
            Artwork(url, p.id, ArtWidth.Small, Modifier.size(200.dp, 266.dp).clip(Tok.RMd))
        }
        Column(Modifier.width(1100.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            T(p?.name?.takeIf { it.isNotBlank() } ?: name, Type.H1, maxLines = 1)
            val roles = p?.roles().orEmpty().mapNotNull { roleWord(context, it) }.distinct()
            if (roles.isNotEmpty()) T(roles.joinToString(" · "), Type.Label, Tok.TextSecondary, maxLines = 1)
            if (p != null && p.birthday.isNotBlank()) {
                val born = if (p.birthplace.isNotBlank()) stringResource(R.string.person_born_at, day(p.birthday), p.birthplace) else day(p.birthday)
                T(stringResource(R.string.person_born, born), Type.Small, Tok.TextMuted, maxLines = 1)
            }
            if (p != null && p.deathday.isNotBlank()) T(stringResource(R.string.person_died, day(p.deathday)), Type.Small, Tok.TextMuted, maxLines = 1)
            p?.biography?.takeIf { it.isNotBlank() }?.let {
                BasicText(it, Modifier.padding(top = 8.dp), Type.Body.copy(color = Tok.Text.copy(alpha = 0.92f)), overflow = TextOverflow.Ellipsis, maxLines = 5)
            }
        }
    }
}

/** A saga: its titles in order, those absent from this server shown dimmed, as on the web. */
@Composable
fun SagaScreen(args: Screen.Saga) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val loaded by rememberLoad("saga-page:${args.id}") {
        coroutineScope {
            val saga = async { runCatching { session.api!!.collection(args.id) }.getOrNull() }
            val items = async { session.api!!.items(collection = args.id, limit = 60).items }
            saga.await() to items.await()
        }
    }
    when (val l = loaded) {
        Load.Loading -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        is Load.Failed -> Box(Modifier.fillMaxSize().background(Tok.Bg)) { ErrorPage(l.error) }
        is Load.Ready -> {
            val (saga, items) = l.value
            val cells = sagaCells(saga, items)
            LazyVerticalGrid(
                GridCells.Fixed(6),
                Modifier.fillMaxSize().background(Tok.Bg),
                contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
                horizontalArrangement = Arrangement.spacedBy(28.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                item(span = { GridItemSpan(maxLineSpan) }, contentType = "head") {
                    Column(Modifier.padding(bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        T(saga?.name?.takeIf { it.isNotBlank() } ?: args.name, Type.H1, maxLines = 1)
                        T(LocalContext.current.resources.getQuantityString(R.plurals.saga_count, items.size, items.size), Type.Label, Tok.TextSecondary, maxLines = 1)
                    }
                }
                itemsIndexed(cells, key = { i, c -> c.item?.id ?: "absent:$i" }, contentType = { _, c -> if (c.item != null) "poster" else "absent" }) { i, c ->
                    val item = c.item
                    if (item != null) PosterCard(item, "item:${item.id}", default = i == 0, onFocus = {}) { nav.push(Screen.Title(item.id)) }
                    else AbsentCard(c.part!!, "absent:${args.id}:$i")
                }
            }
        }
    }
}

/** A cell of a saga's page: a title here, or a part of the saga this server does not have. */
private class SagaCell(val item: Item?, val part: SagaPart?)

/** The saga's parts in order, each held one as its title here; without parts, the titles here alone. */
private fun sagaCells(saga: Collection?, items: List<Item>): List<SagaCell> {
    val parts = saga?.parts.orEmpty()
    if (parts.isEmpty()) return items.map { SagaCell(it, null) }
    val byId = items.associateBy { it.id }
    val cells = parts.mapNotNull { p -> if (p.item_id != null) byId[p.item_id]?.let { SagaCell(it, p) } else SagaCell(null, p) }
    val placed = cells.mapNotNull { it.item?.id }.toSet()
    return cells + items.filter { it.id !in placed }.map { SagaCell(it, null) }
}

/** A part of a saga this server does not have: its poster dimmed, its title and year, « Pas sur ce serveur ». */
@Composable
private fun AbsentCard(p: SagaPart, key: String) {
    Column(Modifier.fillMaxWidth().liftFocus(), verticalArrangement = Arrangement.spacedBy(18.dp)) {
        Box(Modifier.tvPress(key, radius = 14.dp) {}.fillMaxWidth().aspectRatio(2f / 3f).clip(Tok.RMd)) {
            Artwork(p.poster_url, p.title, ArtWidth.Small, Modifier.fillMaxSize().alpha(0.38f))
            T(
                stringResource(R.string.saga_absent), Type.Small, Tok.Text, maxLines = 2,
                modifier = Modifier.align(Alignment.BottomStart).padding(14.dp),
            )
        }
        T(listOfNotNull(p.title, p.year?.toString()).joinToString(" · "), Type.Small, Tok.TextMuted, maxLines = 1)
    }
}
