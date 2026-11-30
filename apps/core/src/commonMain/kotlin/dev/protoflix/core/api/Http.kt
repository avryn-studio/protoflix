package dev.protoflix.core.api

/*
 * The little HTTP the API client needs, so that each platform brings its own: OkHttp on Android, NSURLSession on iOS.
 * No library in between: the API is JSON over REST, a file now and then, and one event stream.
 */

class HttpRequest(
    val method: String,
    val url: String,
    val headers: Map<String, String> = emptyMap(),
    val body: ByteArray? = null,
)

/** A response whose body is read as it comes. Close it, even unread. */
interface HttpResponse : AutoCloseable {
    val status: Int

    fun header(name: String): String?

    /** Up to [buffer]'s size in bytes; -1 at the end. */
    suspend fun read(buffer: ByteArray): Int
}

fun interface Http {
    /** Sends [request] and returns once the headers are in. Throws [Unreachable] when the server cannot be reached. */
    suspend fun open(request: HttpRequest): HttpResponse
}

/** The whole body, as text. */
suspend fun HttpResponse.readText(): String = readBytes().decodeToString()

suspend fun HttpResponse.readBytes(): ByteArray {
    val out = ArrayList<ByteArray>()
    val buffer = ByteArray(1 shl 14)
    var total = 0
    while (true) {
        val n = read(buffer)
        if (n < 0) break
        out += buffer.copyOf(n)
        total += n
    }
    val all = ByteArray(total)
    var at = 0
    for (part in out) {
        part.copyInto(all, at)
        at += part.size
    }
    return all
}

/** Form encoding, byte for byte as Java's `URLEncoder.encode(s, "UTF-8")`, which the server has always received. */
fun formEncode(s: String): String = buildString {
    for (b in s.encodeToByteArray()) {
        val c = b.toInt() and 0xff
        when {
            c in 'a'.code..'z'.code || c in 'A'.code..'Z'.code || c in '0'.code..'9'.code ||
                c == '.'.code || c == '-'.code || c == '*'.code || c == '_'.code -> append(c.toChar())
            c == ' '.code -> append('+')
            else -> append('%').append(HEX[c shr 4]).append(HEX[c and 15])
        }
    }
}

private const val HEX = "0123456789ABCDEF"

/** `scheme://host[:port]` of an address, the port left out when it is the scheme's own; null when it is not one. */
fun originOf(url: String): String? {
    val scheme = url.substringBefore("://", "").lowercase()
    if (scheme != "http" && scheme != "https") return null
    val authority = url.substringAfter("://").substringBefore('/').substringBefore('?').substringBefore('#').substringAfterLast('@')
    if (authority.isEmpty()) return null
    val bracket = authority.lastIndexOf(']')
    val colon = authority.lastIndexOf(':').takeIf { it > bracket }
    val host = (if (colon == null) authority else authority.substring(0, colon)).lowercase()
    val port = colon?.let { authority.substring(it + 1).toIntOrNull() ?: return null }
    if (host.isEmpty()) return null
    val default = (scheme == "http" && port == 80) || (scheme == "https" && port == 443)
    return if (port == null || default) "$scheme://$host" else "$scheme://$host:$port"
}
