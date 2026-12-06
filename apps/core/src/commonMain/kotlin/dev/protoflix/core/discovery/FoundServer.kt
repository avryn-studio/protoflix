package dev.protoflix.core.discovery

/**
 * A ProtoFlix server the local network announced (`_protoflix._tcp`, private networks only).
 * [fp] is the fingerprint of its key as announced (`fp=`), null from a server older than it (audit V1, 6.6).
 */
data class FoundServer(val name: String, val url: String, val fp: String? = null)

/** The address of a server found at [host] (an IPv6 scope suffix is dropped: a URL cannot carry it). */
fun serverUrl(host: String, ipv6: Boolean, port: Int): String =
    if (ipv6) "http://[${host.substringBefore('%')}]:$port" else "http://$host:$port"
