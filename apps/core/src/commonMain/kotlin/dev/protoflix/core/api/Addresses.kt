package dev.protoflix.core.api

/**
 * The addresses to try, in order, for a server address typed by hand (audit V1, 1.11; decided by the owner,
 * 2026-11-29: HTTPS first). An address with its scheme is taken as typed. Without one, `https://` comes first, so
 * that a server behind TLS is never reached in clear by default; then `http://`, the usual way at home, given
 * [httpPort] when the address names no port (the TV adds the packaged one). Empty for what cannot be an address.
 */
fun addressCandidates(typed: String, httpPort: Int? = null): List<String> {
    val t = typed.trim().trimEnd('/')
    if (t.isEmpty() || ' ' in t) return emptyList()
    if (t.startsWith("http://", ignoreCase = true) || t.startsWith("https://", ignoreCase = true)) return listOf(t)
    val authority = t.substringBefore('/')
    val hasPort = authority.lastIndexOf(':') > authority.lastIndexOf(']')
    val http = if (httpPort != null && !hasPort) "http://$authority:$httpPort" + t.removePrefix(authority) else "http://$t"
    return listOf("https://$t", http)
}

/** Whether [url] is reached over TLS. A server known so is never followed to an address that is not without asking. */
fun isHttps(url: String): Boolean = url.trim().startsWith("https://", ignoreCase = true)

/**
 * Asks each address in turn and keeps the first that answers as a ProtoFlix server ([probe] true). An address that
 * fails (no TLS there, nothing listening, another site) passes to the next; when none answers, the last failure is
 * thrown, or null is returned when one answered without being ProtoFlix.
 */
suspend fun firstAnswering(candidates: List<String>, probe: suspend (String) -> Boolean): String? {
    var failure: Exception? = null
    var answered = false
    for (url in candidates) {
        try {
            if (probe(url)) return url
            answered = true
        } catch (e: kotlin.coroutines.cancellation.CancellationException) {
            throw e
        } catch (e: Exception) {
            failure = e
        }
    }
    if (!answered && failure != null) throw failure
    return null
}
