package dev.protoflix.mobile.screens

import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.deleteTitle
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.title_delete_ask
import dev.protoflix.mobile.res.title_delete_confirm
import dev.protoflix.mobile.res.title_delete_detail
import dev.protoflix.mobile.res.title_deleted
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.forgetReplies
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/**
 * Deleting a film from the server (admin), asked by a long press on its poster: DELETE /admin/items/{id}. Its files
 * leave the disk, which cannot be undone, so it is always confirmed first. A deleted film leaves the lists at once.
 */
class TitleDeletion {
    var asking by mutableStateOf<Item?>(null)
        private set
    var gone by mutableStateOf(emptySet<String>())
        private set
    val notice = Notice()

    fun ask(item: Item) {
        asking = item
    }

    fun dismiss() {
        asking = null
    }

    internal fun deleted(id: String) {
        gone = gone + id
    }
}

val LocalTitleDeletion = staticCompositionLocalOf<TitleDeletion?> { null }

/** The films just deleted here, to leave out of a list before it is read again. */
@Composable
fun deletedTitles(): Set<String> = LocalTitleDeletion.current?.gone.orEmpty()

fun List<Item>.without(gone: Set<String>): List<Item> = if (gone.isEmpty()) this else filter { it.id !in gone }

/** The question, over the whole screen; what the deletion did is said by [TitleDeletion.notice], on the page. */
@Composable
fun TitleDeletionHost(deletion: TitleDeletion) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    val item = deletion.asking ?: return
    Confirm(
        stringResource(Res.string.title_delete_ask, item.title),
        stringResource(Res.string.title_delete_detail),
        stringResource(Res.string.title_delete_confirm),
        onConfirm = {
            scope.launch {
                try {
                    val api = session.api ?: return@launch
                    api.deleteTitle(item.id)
                    deletion.deleted(item.id)
                    forgetReplies()
                    deletion.notice.show(getString(Res.string.title_deleted, item.title))
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    deletion.notice.show(errorMessage(e))
                }
            }
        },
        onDismiss = deletion::dismiss,
    )
}
