package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/*
 * An invitation, from the invited person's side (the web's /invitation/:code): what it is, then the account it
 * creates, signed in on this device at once. The admin's side (creating one) is in Admin.kt.
 */

@Serializable
data class InvitationWelcome(val public_url: String = "", val message: String = "")

@Serializable
data class InvitationInfo(val server_name: String = "", val role: String = "adult", val expires_at: String = "", val welcome: InvitationWelcome? = null)

@Serializable
private data class InvitationAccept(
    val display_name: String,
    val email: String,
    val password: String,
    val color: String,
    val device: DeviceInfo,
    val session_mode: String = "token",
)

/** Unknown, expired or used: the server says so (410), thrown as [ApiError]. */
suspend fun Api.lookupInvitation(code: String): InvitationInfo = get("/api/v1/invitations/by-code/${esc(code)}", InvitationInfo.serializer())

/** Creates the account and signs it in here; no locale: the account takes the server's, and changes it later. */
suspend fun Api.acceptInvitation(code: String, name: String, email: String, password: String, color: String, device: DeviceInfo): LoginResponse =
    call(
        "POST", "/api/v1/invitations/by-code/${esc(code)}/accept",
        Wire.encodeToString(InvitationAccept.serializer(), InvitationAccept(name, email, password, color, device)),
        LoginResponse.serializer(), device = true,
    )!!

/** An invitation as given: its link (the server, then its code), or the code alone. */
data class InvitationRef(val server: String?, val code: String)

/** `https://host/…/invitation/CODE` gives the server and the code; a bare code gives the code; anything else null. */
fun parseInvitation(text: String): InvitationRef? {
    val t = text.trim()
    if (t.isEmpty()) return null
    val at = t.indexOf("/invitation/")
    if (at < 0) return if (t.all { it.isLetterOrDigit() || it == '-' || it == '_' } && t.length in 4..128) InvitationRef(null, t) else null
    val server = t.substring(0, at).trimEnd('/')
    if (!server.startsWith("http://", ignoreCase = true) && !server.startsWith("https://", ignoreCase = true)) return null
    val code = t.substring(at + "/invitation/".length).substringBefore('?').substringBefore('#').trimEnd('/')
    if (code.isEmpty() || code.any { !(it.isLetterOrDigit() || it == '-' || it == '_') }) return null
    return InvitationRef(server, code)
}
