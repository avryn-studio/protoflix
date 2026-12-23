package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/*
 * Files sent to the account's own space (ADR 0018): announced with their size, which the server checks against the
 * quota before a byte leaves, then sent in pieces at their offset. After a cut, [uploadOffset] says where the server
 * stands. The last piece makes it check the file's real type and file it.
 */

@Serializable
data class PrivateUpload(val id: String, val filename: String = "", val size_bytes: Long = 0, val offset_bytes: Long = 0)

@Serializable
private data class UploadAsk(val filename: String, val size_bytes: Long)

/** Where an upload stands after a piece; [complete]: the file is in the space. */
data class UploadStep(val offset: Long, val complete: Boolean)

private fun Api.uploadPath(id: String) = "/api/v1/me/library/uploads/${esc(id)}"

suspend fun Api.openUpload(name: String, size: Long): PrivateUpload =
    call("POST", "/api/v1/me/library/uploads", Wire.encodeToString(UploadAsk.serializer(), UploadAsk(name, size)), PrivateUpload.serializer())!!

/** How far the upload got and the size it was announced with; ApiError 404 once it is complete, or given up. */
suspend fun Api.uploadOffset(id: String): Pair<Long, Long> = raw("HEAD", uploadPath(id)).use {
    (it.header("Upload-Offset")?.toLongOrNull() ?: 0) to (it.header("Upload-Length")?.toLongOrNull() ?: 0)
}

suspend fun Api.sendPiece(id: String, offset: Long, bytes: ByteArray): UploadStep =
    raw("PATCH", uploadPath(id), mapOf("Content-Type" to "application/offset+octet-stream", "Upload-Offset" to offset.toString()), bytes).use {
        UploadStep(it.header("Upload-Offset")?.toLongOrNull() ?: (offset + bytes.size), it.header("Upload-Complete") == "1")
    }

/** Gives an upload up: what arrived goes, and the room it held is free again. */
suspend fun Api.dropUpload(id: String) {
    raw("DELETE", uploadPath(id)).close()
}

/** [length] bytes of a photo's original file from [offset], fewer at its end. */
suspend fun Api.photoPiece(p: Photo, offset: Long, length: Int): ByteArray =
    raw("GET", p.url, mapOf("Accept" to "*/*", "Range" to "bytes=$offset-${offset + length - 1}")).use {
        val got = it.readBytes()
        // A proxy that ignores Range answers the whole file.
        if (it.status == 206) got else got.copyOfRange(offset.toInt().coerceAtMost(got.size), (offset + length).toInt().coerceAtMost(got.size))
    }
