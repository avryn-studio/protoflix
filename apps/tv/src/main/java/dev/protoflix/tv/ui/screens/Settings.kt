package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.sendWelcomeSpeed
import dev.protoflix.core.api.measureLink
import dev.protoflix.core.api.WelcomeSpeed
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.collectAsState
import dev.protoflix.core.away.ConnectionPath
import dev.protoflix.tv.data.Away
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Account
import dev.protoflix.core.api.Preferences
import dev.protoflix.tv.BuildConfig
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.data.AppUpdate
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalLook
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Replies
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.Effects
import dev.protoflix.tv.ui.design.EffectsPolicy
import dev.protoflix.tv.ui.design.EffectsPreset
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.SettingRow
import dev.protoflix.tv.ui.design.Switch
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.TMDB_NOTICE
import dev.protoflix.tv.ui.design.TmdbLogo
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.core.playback.DeviceCaps
import dev.protoflix.tv.ui.player.languageName
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/* Settings: a tool, in the web's "Operate" sense. Same rows everywhere; each effect named for what it does on screen. */

private enum class Section(val label: Int) { Display(R.string.settings_display), Playback(R.string.settings_playback), Account(R.string.settings_account), About(R.string.settings_about) }

@Composable
fun SettingsScreen() {
    val entry = LocalEntry.current
    var section by remember { mutableStateOf(entry.keep("section") { Section.Display }) }

    Row(Modifier.fillMaxSize().background(Tok.Bg).padding(start = Tok.PageStart, top = 56.dp)) {
        Column(Modifier.width(380.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            PageTitle(stringResource(R.string.nav_settings))
            Section.entries.forEachIndexed { i, s ->
                Choice(section == s, stringResource(s.label), Modifier.width(320.dp), key = "section:${s.name}", default = i == 0) {
                    section = s
                    entry.memo["section"] = s
                }
            }
        }
        val list = rememberLazyListState()
        LazyColumn(
            Modifier.fillMaxSize().fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }),
            state = list,
            contentPadding = PaddingValues(start = 24.dp, end = Tok.SafeX, top = Tok.RingRoom, bottom = 64.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            when (section) {
                Section.Display -> displaySection()
                Section.Playback -> {
                    playbackSection()
                    item(key = "link") { LinkTest() }
                    languagesSection()
                }
                Section.Account -> {
                    accountSection()
                    item(key = "remote") { dev.protoflix.tv.ui.remote.RemoteSettings() }
                }
                Section.About -> aboutSection()
            }
        }
    }
}

private fun LazyListScope.displaySection() {
    item {
        val look = LocalLook.current
        val context = LocalContext.current
        Column(Modifier.padding(bottom = 20.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            T(stringResource(R.string.fx_title), Type.H2)
            T(stringResource(R.string.fx_detail), Type.Body, Tok.TextMuted)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                val auto = EffectsPolicy.auto(context)
                val autoName = stringResource(presetLabel(auto))
                Choice(look.preset == EffectsPreset.Auto, stringResource(R.string.fx_auto, autoName), key = "preset:auto") { look.choose(EffectsPreset.Auto) }
                Choice(look.preset == EffectsPreset.Cinema, stringResource(R.string.fx_cinema), key = "preset:cinema") { look.choose(EffectsPreset.Cinema) }
                Choice(look.preset == EffectsPreset.Balanced, stringResource(R.string.fx_balanced), key = "preset:balanced") { look.choose(EffectsPreset.Balanced) }
                Choice(look.preset == EffectsPreset.Light, stringResource(R.string.fx_light), key = "preset:light") { look.choose(EffectsPreset.Light) }
                if (look.preset == EffectsPreset.Custom) Choice(true, stringResource(R.string.fx_custom), key = "preset:custom") {}
            }
        }
    }
    item(key = "saver") { dev.protoflix.tv.ui.saver.SaverSettings() }
    effectRow(R.string.fx_dissolves, R.string.fx_dissolves_detail, "dissolves", { it.dissolves }) { e, v -> e.copy(dissolves = v) }
    effectRow(R.string.fx_drift, R.string.fx_drift_detail, "drift", { it.drift }) { e, v -> e.copy(drift = v) }
    effectRow(R.string.fx_ambient, R.string.fx_ambient_detail, "ambient", { it.ambient }) { e, v -> e.copy(ambient = v) }
    effectRow(R.string.fx_focus, R.string.fx_focus_detail, "focus", { it.focusMotion }) { e, v -> e.copy(focusMotion = v) }
    effectRow(R.string.fx_flourish, R.string.fx_flourish_detail, "flourish", { it.flourish }) { e, v -> e.copy(flourish = v) }
    effectRow(R.string.fx_sharp, R.string.fx_sharp_detail, "sharp", { it.sharpImages }) { e, v -> e.copy(sharpImages = v) }
    item {
        val look = LocalLook.current
        SettingRow(
            stringResource(R.string.fx_perf), detail = stringResource(R.string.fx_perf_detail), key = "fx:perf",
            trailing = { Switch(look.showPerf) },
        ) { look.perf(!look.showPerf) }
    }
}

private fun presetLabel(p: EffectsPreset) = when (p) {
    EffectsPreset.Cinema -> R.string.fx_cinema
    EffectsPreset.Light -> R.string.fx_light
    else -> R.string.fx_balanced
}

private fun LazyListScope.effectRow(label: Int, detail: Int, id: String, get: (Effects) -> Boolean, set: (Effects, Boolean) -> Effects) {
    item(key = id) {
        val look = LocalLook.current
        val on = get(LocalEffects.current)
        SettingRow(stringResource(label), detail = stringResource(detail), key = "fx:$id", trailing = { Switch(on) }) {
            look.edit { set(it, !on) }
        }
    }
}

private fun LazyListScope.playbackSection() {
    if (dev.protoflix.tv.ui.player.togetherOn()) item {
        val nav = dev.protoflix.tv.ui.LocalNav.current
        SettingRow(stringResource(R.string.together_join_title), detail = stringResource(R.string.together_join_detail), key = "play:together") {
            nav.push(dev.protoflix.tv.ui.Screen.JoinTogether)
        }
    }
    item {
        val store = LocalContext.current.app.store
        var on by remember { mutableStateOf(store.autoplayNext) }
        SettingRow(stringResource(R.string.play_autoplay), detail = stringResource(R.string.play_autoplay_detail), key = "play:autoplay", trailing = { Switch(on) }) {
            on = !on; store.autoplayNext = on
        }
    }
    item {
        val store = LocalContext.current.app.store
        var on by remember { mutableStateOf(store.skipIntro) }
        SettingRow(stringResource(R.string.play_skip), detail = stringResource(R.string.play_skip_detail), key = "play:skip", trailing = { Switch(on) }) {
            on = !on; store.skipIntro = on
        }
    }
    item {
        val store = LocalContext.current.app.store
        var quality by remember { mutableStateOf(store.quality) }
        Column(Modifier.padding(top = 20.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            T(stringResource(R.string.play_quality), Type.Title)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                for ((value, label) in listOf("auto" to R.string.quality_auto, "original" to R.string.quality_original, "2160p" to R.string.quality_2160, "1080p" to R.string.quality_1080, "720p" to R.string.quality_720)) {
                    Choice(quality == value, stringResource(label), key = "quality:$value") { quality = value; store.quality = value }
                }
            }
        }
    }
}

/** The account's languages, kept on the server: the web sees the same choices. */
private fun LazyListScope.languagesSection() {
    item {
        val context = LocalContext.current
        val session = LocalSession.current
        val scope = rememberCoroutineScope()
        val loaded by rememberLoad("preferences") { session.api!!.preferences() }
        var prefs by remember { mutableStateOf<Preferences?>(null) }
        var failed by remember { mutableStateOf(false) }
        val shown = prefs ?: (loaded as? Load.Ready)?.value ?: return@item
        val save = { next: Preferences ->
            val before = shown
            prefs = next
            failed = false
            scope.launch {
                try {
                    session.api!!.savePreferences(next)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    prefs = before
                    failed = true
                }
            }
            Unit
        }
        Column(Modifier.padding(top = 28.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            T(stringResource(R.string.pref_audio), Type.Title)
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Choice(shown.audio_languages.isEmpty(), stringResource(R.string.pref_interface), key = "audio:auto") { save(shown.copy(audio_languages = emptyList())) }
                for (code in PreferredLanguages) {
                    Choice(shown.audio_languages.firstOrNull() == code, languageName(code, context) ?: code, key = "audio:$code") { save(shown.copy(audio_languages = preferFirst(shown.audio_languages, code))) }
                }
            }
            T(stringResource(R.string.pref_subtitles), Type.Title, modifier = Modifier.padding(top = 14.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                for ((mode, label) in SubtitleModes) {
                    Choice(shown.subtitle_mode == mode, stringResource(label), key = "submode:$mode") { save(shown.copy(subtitle_mode = mode)) }
                }
            }
            if (shown.subtitle_mode != "off") {
                T(stringResource(R.string.pref_subtitle_language), Type.Title, modifier = Modifier.padding(top = 14.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Choice(shown.subtitle_languages.isEmpty(), stringResource(R.string.pref_interface), key = "sub:auto") { save(shown.copy(subtitle_languages = emptyList())) }
                    for (code in PreferredLanguages) {
                        Choice(shown.subtitle_languages.firstOrNull() == code, languageName(code, context) ?: code, key = "sub:$code") { save(shown.copy(subtitle_languages = preferFirst(shown.subtitle_languages, code))) }
                    }
                }
            }
            if (failed) T(stringResource(R.string.pref_not_saved), Type.Small, Tok.Warning)
        }
    }
}

private val PreferredLanguages = listOf("fr", "en", "es", "de", "it")

private val SubtitleModes = listOf(
    "off" to R.string.pref_sub_off,
    "forced_only" to R.string.pref_sub_forced,
    "always" to R.string.pref_sub_always,
    "hearing_impaired" to R.string.pref_sub_sdh,
)

/** The chosen language first, those the account listed after it kept: the web's longer lists survive a change here. */
internal fun preferFirst(list: List<String>, code: String): List<String> = (listOf(code) + list.filterNot { it == code }).take(10)

/** Where the connection to the server goes (ADR 0067): at home, by an open port, or through the boxes, and why not. */
@Composable
private fun ConnectionLine() {
    val flow = Away?.path ?: return
    val path by flow.collectAsState()
    val text = when (val p = path) {
        ConnectionPath.Unknown -> return
        ConnectionPath.Local -> stringResource(R.string.away_local)
        ConnectionPath.Public -> stringResource(R.string.away_public)
        is ConnectionPath.Away -> stringResource(R.string.away_through, if (p.ipv6) "IPv6" else "IPv4",
            ((p.connectMillis + 50) / 100).let { "${it / 10},${it % 10}" })
        is ConnectionPath.Unreachable -> stringResource(
            when (p.why) {
                ConnectionPath.Why.MeetOff -> R.string.away_meet_off
                ConnectionPath.Why.NoWay -> R.string.away_no_way
                ConnectionPath.Why.NotThere -> R.string.away_not_there
                ConnectionPath.Why.KeyChanged -> R.string.away_key_changed
                ConnectionPath.Why.Outdated -> R.string.away_outdated
                ConnectionPath.Why.NotPossible -> R.string.away_not_possible
            },
        )
    }
    T(text, Type.Small, Tok.TextMuted)
}

private fun LazyListScope.accountSection() {
    item {
        val session = LocalSession.current
        val nav = LocalNav.current
        val scope = rememberCoroutineScope()
        Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
            session.account?.let {
                T(it.display_name, Type.H2)
                it.email?.let { mail -> T(mail, Type.Body, Tok.TextMuted) }
            }
            T(stringResource(R.string.account_server, session.server ?: ""), Type.Small, Tok.TextMuted)
            ConnectionLine()
            Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Button(stringResource(R.string.account_logout), key = "logout") {
                    scope.launch {
                        runCatching { session.api?.logout() }
                        Replies.clear(); nav.reset(); session.signedOut()
                    }
                }
                Button(stringResource(R.string.account_change_server), key = "change-server") {
                    Replies.clear(); nav.reset(); session.forgetServer()
                }
            }
        }
    }
}

/** A newer version on the server: one press, then Android's own confirmation. */
@Composable
private fun UpdateRow() {
    val context = LocalContext.current
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    val build = AppUpdate.available ?: return
    Column(Modifier.padding(top = 8.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        T(stringResource(R.string.update_ready, build.version_name), Type.Body, Tok.Text)
        when (val s = AppUpdate.step) {
            is AppUpdate.Step.Downloading -> T(stringResource(R.string.update_downloading, (s.fraction * 100).toInt()), Type.Small, Tok.TextSecondary)
            AppUpdate.Step.Confirming -> T(stringResource(R.string.update_confirm), Type.Small, Tok.TextSecondary)
            else -> {
                if (s is AppUpdate.Step.Failed) T(stringResource(if (s.reason == AppUpdate.SIGNER) R.string.update_failed_signer else R.string.update_failed), Type.Small, Tok.Warning)
                Button(stringResource(R.string.update_install), icon = Icons.RefreshCw, kind = ButtonKind.Primary, key = "update") {
                    scope.launch { AppUpdate.install(context, api) }
                }
            }
        }
    }
}

private fun LazyListScope.aboutSection() {
    item {
        val context = LocalContext.current
        val caps = remember { DeviceCaps.detect(context) }
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            T(stringResource(R.string.about_version, BuildConfig.VERSION_NAME), Type.Title)
            // The commit it was built from (audit V1, 8.3), short as git shows it.
            T(BuildConfig.COMMIT.take(12), Type.Small, Tok.TextMuted)
            UpdateRow()
            T(stringResource(R.string.about_caps_title), Type.H2, modifier = Modifier.padding(top = 16.dp))
            T(stringResource(R.string.about_caps_detail), Type.Body, Tok.TextMuted)
            T(stringResource(R.string.about_video, caps.videoSummary), Type.Small, Tok.TextSecondary)
            T(stringResource(R.string.about_audio, caps.audioSummary), Type.Small, Tok.TextSecondary)
            T(stringResource(R.string.about_hdr, caps.hdrSummary), Type.Small, Tok.TextSecondary)
            T(stringResource(R.string.about_tmdb), Type.Small, Tok.TextMuted, Modifier.padding(top = 20.dp))
            Image(rememberVectorPainter(TmdbLogo), "TMDB", Modifier.height(16.dp))
            T(TMDB_NOTICE, Type.Small, Tok.TextMuted)
        }
    }
}

/** What a link test found, or why it failed. */
private sealed interface LinkSaid {
    data class Found(val mbps: Long, val rttMs: Long, val allows: Int) : LinkSaid
    data class Failed(val error: Throwable) : LinkSaid
}

/**
 * « Tester ma connexion » (ADR 0040): what the link to the server allows, in words; kept by the server when its welcome
 * module is on, for the administrator to see.
 */
@Composable
private fun LinkTest() {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var said by remember { mutableStateOf<LinkSaid?>(null) }
    val detail = when (val s = said) {
        null -> stringResource(if (busy) R.string.link_testing else R.string.link_detail)
        is LinkSaid.Found -> stringResource(R.string.link_result, s.mbps, s.rttMs, stringResource(s.allows))
        is LinkSaid.Failed -> errorText(s.error)
    }
    SettingRow(stringResource(R.string.link_test), detail = detail, key = "play:link") {
        if (busy) return@SettingRow
        busy = true
        said = null
        scope.launch {
            said = try {
                val m = api.measureLink()
                runCatching { api.sendWelcomeSpeed(WelcomeSpeed(m.downBps, m.rttMs, "tv")) }
                LinkSaid.Found(m.downBps / 1_000_000, m.rttMs, when {
                    m.downBps >= 40_000_000 -> R.string.link_4k
                    m.downBps >= 12_000_000 -> R.string.link_fhd
                    m.downBps >= 5_000_000 -> R.string.link_hd
                    else -> R.string.link_low
                })
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                LinkSaid.Failed(e)
            }
            busy = false
        }
    }
}

