package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Unreachable
import dev.protoflix.mobile.Session
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.dl_error_disabled
import dev.protoflix.mobile.res.error_offline_cannot_convert
import dev.protoflix.mobile.res.error_offline_forbidden
import dev.protoflix.mobile.res.error_offline_too_many
import dev.protoflix.mobile.res.error_busy
import dev.protoflix.mobile.res.error_generic
import dev.protoflix.mobile.res.error_no_plan
import dev.protoflix.mobile.res.error_stopped
import dev.protoflix.mobile.res.error_storage
import dev.protoflix.mobile.res.error_not_found
import dev.protoflix.mobile.res.error_rate_limited
import dev.protoflix.mobile.res.error_server
import dev.protoflix.mobile.res.error_unreachable
import dev.protoflix.mobile.res.error_with_reference
import kotlinx.coroutines.CancellationException
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

val LocalSession = staticCompositionLocalOf<Session> { error("no session") }

sealed interface Load<out T> {
    data object Loading : Load<Nothing>
    data class Ready<T>(val value: T) : Load<T>
    data class Failed(val error: Throwable) : Load<Nothing>
}

class Loaded<T>(val state: Load<T>, val retry: () -> Unit)

/** The last replies, so that going back shows a page at once; it is read again behind. */
private object Replies {
    private const val MAX = 60
    private val map = LinkedHashMap<Any, Any?>()

    fun get(key: Any): Any? = map[key]

    fun put(key: Any, value: Any?) {
        map.remove(key)
        map[key] = value
        if (map.size > MAX) map.remove(map.keys.first())
    }

    fun clear() = map.clear()
}

/** Forget every reply: another account sees other things. */
fun forgetReplies() = Replies.clear()

/**
 * One read from the server for as long as [key] is the same. A reply already seen under [key] shows at once and is
 * read again behind; if that fails, the page keeps it. A refused token (401) ends the session, which sends the app
 * back to signing in; any other failure is shown by the page, with a way to try again.
 */
@Composable
fun <T> rememberLoad(key: Any?, read: suspend () -> T): Loaded<T> {
    val session = LocalSession.current
    var attempt by remember(key) { mutableIntStateOf(0) }
    @Suppress("UNCHECKED_CAST")
    var state by remember(key) { mutableStateOf<Load<T>>(key?.let { Replies.get(it) }?.let { Load.Ready(it as T) } ?: Load.Loading) }
    LaunchedEffect(key, attempt) {
        val shown = state as? Load.Ready
        if (shown == null || attempt > 0) state = Load.Loading
        state = try {
            read().also { value -> key?.let { Replies.put(it, value) } }.let { Load.Ready(it) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiError) {
            if (e.status == 401) session.signedOut()
            if (shown != null && attempt == 0 && e.status != 401) shown else Load.Failed(e)
        } catch (e: Exception) {
            if (shown != null && attempt == 0) shown else Load.Failed(e)
        }
    }
    return Loaded(state) { attempt++ }
}

/**
 * What went wrong, in the app's words: never the server's own text (DESIGN.md, règles d'écriture). A server error
 * ends with its reference, which the admin finds in Gestion › Serveur › Erreurs récentes (ADR 0053).
 */
@Composable
fun errorText(e: Throwable): String {
    val text = stringResource(errorRes(e))
    val ref = (e as? ApiError)?.reference ?: return text
    return stringResource(Res.string.error_with_reference, text, ref)
}

/** The same, outside a composition (after an action). */
suspend fun errorMessage(e: Throwable): String {
    val text = getString(errorRes(e))
    val ref = (e as? ApiError)?.reference ?: return text
    return getString(Res.string.error_with_reference, text, ref)
}

fun errorRes(e: Throwable): StringResource = when {
    e is Unreachable -> Res.string.error_unreachable
    e is ApiError && e.code == "session_stopped" -> Res.string.error_stopped
    e is ApiError && e.code == "module_disabled" -> Res.string.dl_error_disabled
    e is ApiError && e.code == "offline_forbidden" -> Res.string.error_offline_forbidden
    e is ApiError && e.code == "offline_too_many" -> Res.string.error_offline_too_many
    e is ApiError && e.code == "offline_cannot_convert" -> Res.string.error_offline_cannot_convert
    e is ApiError && (e.code == "resources_exhausted" || e.code == "transcoder_unavailable") -> Res.string.error_busy
    e is ApiError && e.code == "storage_offline" -> Res.string.error_storage
    e is ApiError && e.code == "no_compatible_plan" -> Res.string.error_no_plan
    e is ApiError && e.status == 404 -> Res.string.error_not_found
    e is ApiError && e.status == 429 -> Res.string.error_rate_limited
    e is ApiError && e.status >= 500 -> Res.string.error_server
    else -> Res.string.error_generic
}
