package dev.protoflix.tv.ui.design

import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.tv.R

/** An item's title; a season or an episode nothing named, by its number in the app's language. */
@Composable
fun Item.shownTitle(): String = named(kind, title, untitled, index_number)

/** The same for a detail. */
@Composable
fun Detail.shownTitle(): String = named(kind, title, untitled, index_number)

@Composable
private fun named(kind: String, title: String, untitled: Boolean, n: Int?): String = when {
    !untitled || n == null -> title
    kind == "season" -> if (n == 0) stringResource(R.string.title_specials) else stringResource(R.string.title_season, n)
    else -> stringResource(R.string.player_episode, n)
}
