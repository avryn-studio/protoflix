package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.episode_name
import org.jetbrains.compose.resources.stringResource

/** An episode's title; one nothing named, by its number in the app's language. */
@Composable
fun Item.shownTitle(): String = if (untitled && index_number != null) stringResource(Res.string.episode_name, index_number!!) else title

/** The same for a detail. */
@Composable
fun Detail.shownTitle(): String = if (untitled && index_number != null) stringResource(Res.string.episode_name, index_number!!) else title
