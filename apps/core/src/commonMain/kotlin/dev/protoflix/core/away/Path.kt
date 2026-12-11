package dev.protoflix.core.away

/**
 * Where the app's connection to its server goes (ADR 0067), for the one line the account panel and the TV's settings
 * show. Chosen again on each network: directly first, then through the boxes by the meeting point.
 */
sealed interface ConnectionPath {
    /** Not chosen yet on this network: nothing asked the server since it changed. */
    data object Unknown : ConnectionPath

    /** Straight to the saved address, on the local network. */
    data object Local : ConnectionPath

    /** Straight to the saved address, outside: a box with an open port, a domain. */
    data object Public : ConnectionPath

    /** Through the boxes, by the meeting point: QUIC to the pinned key, over IPv6 or IPv4. */
    data class Away(val ipv6: Boolean, val connectMillis: Long) : ConnectionPath

    /** Out of reach, and why. */
    data class Unreachable(val why: Why) : ConnectionPath

    enum class Why {
        /** The server has not turned the meeting point on (or this device was never told it is). */
        MeetOff,

        /** Introduced, but no way through the two boxes: an open port or a VPN is needed. */
        NoWay,

        /** The server did not answer at the meeting point: off, unplugged, or not announcing this device yet. */
        NotThere,

        /** Another key answered: a server whose key changed is followed at the next contact from home (ADR 0066). */
        KeyChanged,

        /** The server is older than the way through the boxes. */
        Outdated,

        /** Nothing else to try: no pinned key, an HTTPS address, or the app built without the library. */
        NotPossible,
    }
}
