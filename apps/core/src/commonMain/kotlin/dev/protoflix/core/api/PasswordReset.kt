package dev.protoflix.core.api

import kotlinx.serialization.Serializable

/*
 * A forgotten password (ADR 0056): a one-time code from the administrator (or the server's own command) stands for an
 * e-mail. The account it opens is named first, then the new password is sent, and this device is signed in.
 */

/** Whose password the code changes: shown as « Nouveau mot de passe pour … » before the password is typed. */
@Serializable
data class PasswordResetInfo(val email: String = "", val display_name: String = "", val color: String? = null, val expires_at: String = "")

/** A code an administrator gave: to pass on as they like, the server's page that opens it, until when it holds (24 h). */
@Serializable
data class PasswordResetIssued(val code: String, val path: String = "", val expires_at: String = "")

@Serializable
private data class ResetLookup(val code: String)

@Serializable
private data class ResetRedeem(val code: String, val password: String, val device: DeviceInfo, val session_mode: String = "token")

/** Length of a code once its dashes and spaces are gone (`K7QM-2XPA-9RTV`). */
const val RESET_CODE_LENGTH = 12

/** The code as the server reads it: dashes, spaces and case do not matter, nor a link's `#` before it. */
fun normalizeResetCode(text: String): String =
    text.substringAfterLast('#').filter { it.isLetterOrDigit() }.uppercase()

/** Writes a code as it is read aloud, in groups of four: `K7QM-2XPA-9RTV`. */
fun groupResetCode(code: String): String = normalizeResetCode(code).chunked(4).joinToString("-")

/** Unknown, used or expired: one answer, 410 `password_reset_invalid` (thrown as [ApiError]); each try counts against the address. */
suspend fun Api.lookupPasswordReset(code: String): PasswordResetInfo =
    call(
        "POST", "/api/v1/auth/password-resets/lookup",
        Wire.encodeToString(ResetLookup.serializer(), ResetLookup(normalizeResetCode(code))), PasswordResetInfo.serializer(),
    )!!

/**
 * Sets the new password and signs this device in, as [Api.login] answers: every other session of the account closes.
 * A refused password leaves the code good; an account with a second factor answers `second_factor_required`.
 */
suspend fun Api.redeemPasswordReset(code: String, password: String, device: DeviceInfo): LoginResponse =
    call(
        "POST", "/api/v1/auth/password-resets/redeem",
        Wire.encodeToString(ResetRedeem.serializer(), ResetRedeem(normalizeResetCode(code), password, device)),
        LoginResponse.serializer(), device = true,
    )!!

@Serializable
private data class ResetAsk(val password: String)

/**
 * An administrator's code for another account: it replaces that account's previous one. Kept in memory: a restart
 * cancels it. [password]: the caller's own, asked for an administrator's account ([PASSWORD_REQUIRED]).
 */
suspend fun Api.createPasswordReset(accountId: String, password: String? = null): PasswordResetIssued =
    call("POST", "/api/v1/accounts/${esc(accountId)}/password-resets", password?.let { Wire.encodeToString(ResetAsk.serializer(), ResetAsk(it)) }, PasswordResetIssued.serializer())!!
