package dev.protoflix.core.discovery

/** A ProtoFlix server the local network announced (`_protoflix._tcp`, private networks only). */
data class FoundServer(val name: String, val url: String)

/** The address of a server found at [host] (an IPv6 scope suffix is dropped: a URL cannot carry it). */
fun serverUrl(host: String, ipv6: Boolean, port: Int): String =
    if (ipv6) "http://[${host.substringBefore('%')}]:$port" else "http://$host:$port"
