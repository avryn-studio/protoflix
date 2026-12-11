package dev.protoflix.mobile.android.cast

import java.io.ByteArrayOutputStream

/**
 * The Cast protocol's envelope (CAST V2), written by hand rather than with Google's Cast SDK, which needs Play
 * services: a message is a small protocol buffer (`CastMessage`: version, source, destination, namespace, a UTF-8
 * payload) behind a 4-byte big-endian length, over TLS to port 8009. The payloads are JSON. Only string payloads
 * are read; a binary one (device authentication, which this sender does not ask) is passed over.
 */
internal object CastWire {
    data class Message(val source: String, val destination: String, val namespace: String, val payload: String)

    /** A message larger than this is not the receiver's: the link is closed rather than the memory filled. */
    const val MAX_SIZE = 64 * 1024

    const val CONNECTION = "urn:x-cast:com.google.cast.tp.connection"
    const val HEARTBEAT = "urn:x-cast:com.google.cast.tp.heartbeat"
    const val RECEIVER = "urn:x-cast:com.google.cast.receiver"
    const val MEDIA = "urn:x-cast:com.google.cast.media"

    /** Google's Default Media Receiver: plays an address given to it, MP4, WebM or HLS. */
    const val DEFAULT_RECEIVER = "CC1AD845"

    fun encode(m: Message): ByteArray {
        val out = ByteArrayOutputStream()
        out.write(0x08); out.write(0x00) // protocol_version = CASTV2_1_0
        string(out, 2, m.source)
        string(out, 3, m.destination)
        string(out, 4, m.namespace)
        out.write(0x28); out.write(0x00) // payload_type = STRING
        string(out, 6, m.payload)
        return out.toByteArray()
    }

    /** The message with its length before it, as it goes on the link. */
    fun frame(m: Message): ByteArray {
        val body = encode(m)
        val n = body.size
        return byteArrayOf((n ushr 24).toByte(), (n ushr 16).toByte(), (n ushr 8).toByte(), n.toByte()) + body
    }

    /** Null for a malformed message, or one whose payload is binary. */
    fun decode(b: ByteArray): Message? {
        var i = 0
        var source = ""; var destination = ""; var namespace = ""; var payload: String? = null
        fun varint(): Long? {
            var shift = 0; var v = 0L
            while (i < b.size && shift < 64) {
                val x = b[i++].toInt() and 0xff
                v = v or ((x and 0x7f).toLong() shl shift)
                if (x and 0x80 == 0) return v
                shift += 7
            }
            return null
        }
        while (i < b.size) {
            val key = varint() ?: return null
            val field = (key ushr 3).toInt()
            when ((key and 7).toInt()) {
                0 -> varint() ?: return null
                2 -> {
                    val len = varint()?.toInt() ?: return null
                    if (len < 0 || len > b.size - i) return null
                    val s = String(b, i, len, Charsets.UTF_8)
                    i += len
                    when (field) {
                        2 -> source = s
                        3 -> destination = s
                        4 -> namespace = s
                        6 -> payload = s
                    }
                }
                5 -> i += 4
                1 -> i += 8
                else -> return null
            }
        }
        return Message(source, destination, namespace, payload ?: return null)
    }

    private fun string(out: ByteArrayOutputStream, field: Int, s: String) {
        val bytes = s.toByteArray(Charsets.UTF_8)
        out.write((field shl 3) or 2)
        var n = bytes.size
        while (n >= 0x80) { out.write((n and 0x7f) or 0x80); n = n ushr 7 }
        out.write(n)
        out.write(bytes)
    }
}
