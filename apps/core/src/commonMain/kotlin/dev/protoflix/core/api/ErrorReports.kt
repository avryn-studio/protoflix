package dev.protoflix.core.api

import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

/*
 * Error reports for the ProtoFlix team (ADR 0053): the important errors the server asks its admin about, and the
 * admin's answers. A report is shown exactly as the server built it (its allowlist of fields): the app never builds
 * nor changes one, it only shows it, copies it, or asks the server to send it.
 */

@Serializable
data class PendingErrorReport(
    val id: String,
    val component: String = "",
    val message: String = "",
    val count: Int = 0,
    val last_seen: String = "",
    /** The report, as the server built it: shown and copied as it is. */
    val report: JsonObject = JsonObject(emptyMap()),
)

@Serializable
data class ErrorReports(
    /** ask: a window asks at each important error; never; auto: sent without asking. */
    val mode: String = "ask",
    /** send: the server can send reports to the project; copy: they can only be copied. */
    val sending: String = "copy",
    val pending: List<PendingErrorReport> = emptyList(),
) {
    val canSend: Boolean get() = sending == "send"

    /** What the window asks about: in ask mode only, without those put off on this device. */
    fun toAsk(later: Set<String>): List<PendingErrorReport> = if (mode != "ask") emptyList() else pending.filter { it.id !in later }
}

@Serializable
private data class ErrorAnswer(val group_ids: List<String>, val decision: String)

@Serializable
private data class ErrorSend(val group_ids: List<String>)

@Serializable
private data class ErrorSent(val sent: Int = 0)

@Serializable
private data class ErrorMode(val mode: String)

@OptIn(ExperimentalSerializationApi::class)
private val Pretty = Json {
    prettyPrint = true
    prettyPrintIndent = "  "
}

/** The text a person reads and copies: the reports exactly as built, indented (one alone, or a list). */
fun reportText(items: List<PendingErrorReport>): String {
    val reports: List<JsonElement> = items.map { it.report }
    return if (reports.size == 1) Pretty.encodeToString(JsonElement.serializer(), reports[0])
    else Pretty.encodeToString(kotlinx.serialization.builtins.ListSerializer(JsonElement.serializer()), reports)
}

suspend fun Api.errorReports(): ErrorReports = get("/api/v1/admin/error-reports", ErrorReports.serializer())

/** "copied" or "declined": the window does not ask again about these errors in this version of the server. */
suspend fun Api.answerErrorReports(ids: List<String>, decision: String) {
    call<Unit>("POST", "/api/v1/admin/error-reports/answers", Wire.encodeToString(ErrorAnswer.serializer(), ErrorAnswer(ids, decision)), reader = null)
}

/** Sends these reports to the project now; returns how many left. */
suspend fun Api.sendErrorReports(ids: List<String>): Int =
    call("POST", "/api/v1/admin/error-reports/send", Wire.encodeToString(ErrorSend.serializer(), ErrorSend(ids)), ErrorSent.serializer())!!.sent

suspend fun Api.setErrorReportMode(mode: String) {
    call<Unit>("PUT", "/api/v1/admin/error-reports/settings", Wire.encodeToString(ErrorMode.serializer(), ErrorMode(mode)), reader = null)
}

@Serializable
private data class AppErrorReport(
    val client: String,
    val version: String,
    val kind: String,
    val message: String,
    val where: String,
    val stack: String,
    val fatal: Boolean,
    val frame: String = "",
)

/** An error the app saw on its side, kept by the server with its own (ADR 0053 § 5): app.tv, app.mobile. */
suspend fun Api.reportClientError(client: String, version: String, kind: String, message: String, where: String, stack: String, fatal: Boolean, frame: String = "") {
    val body = Wire.encodeToString(AppErrorReport.serializer(), AppErrorReport(client, version, kind, message, where, stack, fatal, frame))
    call<Unit>("POST", "/api/v1/me/client-errors", body, reader = null)
}
