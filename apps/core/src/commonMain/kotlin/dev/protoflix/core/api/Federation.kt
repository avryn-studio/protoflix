package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.serializer

/** Where a title another ProtoFlix shares comes from, and what its link allows (ADR 0050). */
@Serializable
data class ItemSource(
    val linked: Boolean = false,
    val link_id: String = "",
    val peer_name: String = "",
    val peer_account: String = "",
    val level: String = "",
    val can_copy: Boolean = false,
)

suspend fun Api.itemSource(itemId: String): ItemSource = get("/api/v1/federation/items/${esc(itemId)}", ItemSource.serializer())

@Serializable
private data class CopyRequest(val item_id: String, val library_id: String)

/** Copies a shared title into a library of this server; 403 federation_copy_denied when the other server refuses. */
suspend fun Api.copyFromLink(itemId: String, libraryId: String) {
    call("POST", "/api/v1/federation/copies", Wire.encodeToString(CopyRequest.serializer(), CopyRequest(itemId, libraryId)), reader = String.serializer())
}
