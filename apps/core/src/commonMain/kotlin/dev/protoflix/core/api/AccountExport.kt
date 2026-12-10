package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/**
 * Where the copy of the account's data stands (security audit V1, 7.6): `none`, `preparing`, `ready` (with its [size]
 * and the day it goes, [expires_at]) or `failed` ([reason] `no_room` or `error`). One archive per account, kept 7 days.
 */
@Serializable
data class AccountExport(
    val state: String = "none",
    val size: Long = 0,
    val ready_at: String? = null,
    val expires_at: String? = null,
    val reason: String? = null,
) {
    val preparing get() = state == "preparing"
    val ready get() = state == "ready" && expires_at != null
}

@Serializable
private data class ExportAsk(val password: String)

suspend fun Api.accountExport(): AccountExport = get("/api/v1/me/export", AccountExport.serializer())

/**
 * Asks for a new archive, with the account's [password]: a stolen session alone must not carry everything away.
 * Refused with `invalid_credentials` (wrong password) or `export_busy` (one is being made).
 */
suspend fun Api.startAccountExport(password: String): AccountExport =
    call("POST", "/api/v1/me/export", Wire.encodeToString(ExportAsk.serializer(), ExportAsk(password)), AccountExport.serializer())!!

/** The archive, a ZIP, as it comes: the caller writes it where the person keeps their files, then closes it. */
suspend fun Api.accountArchive(): HttpResponse = download("/api/v1/me/export/archive")
