package dev.protoflix.core.discovery

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.KeySuccession
import java.math.BigInteger
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.util.Base64

/**
 * The server's identity, pinned by the apps (audit V1, 6.6). `/api/v1/server/info` gives the installation's Ed25519
 * key and, for a nonce of ours, signs `protoflix-server-proof-v1\n` followed by that nonce. An app pins the key at its
 * first sign-in, then asks for a fresh proof before it sends a token or a password to that address again: a device
 * that took the address (a DHCP change, a fake on the Wi-Fi) cannot make one.
 *
 * The key may change on purpose (ADR 0066): the old key signs its successor, and `/server/info` serves those acts as
 * `key_history`. A key the chain leads to from the pinned one is [Check.Succeeded]: the app pins it and carries on.
 *
 * Limit: over plain HTTP, a man in the middle relaying to the real server passes the check. HTTPS stays the fix.
 *
 * Same rules as the server's Go (server/internal/discovery/identity.go). No Compose here: the TV and the phone both
 * call [check].
 */
object ServerIdentity {
    const val PROOF_PREFIX = "protoflix-server-proof-v1\n"
    const val SUCCESSION_PREFIX = "protoflix-key-succession-v1\n"
    private const val KEY_PREFIX = "ed25519:"

    /** The server serves 8 acts at most (ADR 0066): no more are read, so that a reply cannot keep the app verifying. */
    private const val MAX_HISTORY = 16

    /** What a check of the server at an address found. */
    sealed interface Check {
        /** The pinned key proved itself. */
        data class Same(val key: String) : Check

        /** Nothing was pinned: [key] proved itself, or is null for a server older than the key (nothing to pin yet). */
        data class NotPinned(val key: String?) : Check

        /**
         * Another key proved itself there, and the server's signed succession leads to it from the pinned one (ADR 0066):
         * the same server with a new key, to pin in place of the old one.
         */
        data class Succeeded(val key: String) : Check

        /** Another key answers there, or none at all where one was pinned: send it nothing. */
        data class Changed(val key: String?) : Check

        /** The key given is malformed, or its proof does not hold: send it nothing. */
        data object BadProof : Check

        /** Nobody answered, or not as a ProtoFlix server: try again, or look for it on the network. */
        data class Unreachable(val cause: Throwable) : Check
    }

    /**
     * Asks the server at [api] to prove it holds its key, against [pinned] (its `ed25519:` form) when there is one.
     * Never sends a token: the route is public.
     */
    suspend fun check(api: Api, pinned: String?): Check {
        val nonce = nonce()
        val info = try {
            api.serverInfo(nonce)
        } catch (e: ApiError) {
            return Check.Unreachable(e)
        } catch (e: Exception) {
            return Check.Unreachable(e)
        }
        if (info.api_version == null) return Check.Unreachable(IllegalStateException("not a ProtoFlix server"))
        val key = info.key
        if (key == null) return if (pinned == null) Check.NotPinned(null) else Check.Changed(null)
        val pub = parseKey(key) ?: return Check.BadProof
        val proof = info.proof?.let { decodeUrl(it) } ?: return Check.BadProof
        if (!verify(pub, decodeUrl(nonce)!!, proof)) return Check.BadProof
        return when {
            pinned == null -> Check.NotPinned(key)
            sameKey(pinned, key) -> Check.Same(key)
            follows(pinned, key, info.key_history) -> Check.Succeeded(key)
            else -> Check.Changed(key)
        }
    }

    /**
     * Whether [history] leads from [pinned] to [served] (ADR 0066). From the pinned key, each act in turn whose `from`
     * is the current key and whose signature holds makes its `to` the current key; any other act is ignored. True as
     * soon as the current key is [served]. Neither the dates nor the clock count.
     */
    fun follows(pinned: String, served: String, history: List<KeySuccession>?): Boolean {
        var current = parseKey(pinned) ?: return false
        val target = parseKey(served) ?: return false
        if (MessageDigest.isEqual(current, target)) return true
        for (act in history.orEmpty().take(MAX_HISTORY)) {
            val from = parseKey(act.from) ?: continue
            if (!MessageDigest.isEqual(from, current)) continue
            val to = parseKey(act.to) ?: continue
            val sig = decodeAny(act.sig) ?: continue
            if (sig.size != 64 || !verifySignature(from, successionMessage(from, to, act.at), sig)) continue
            current = to
            if (MessageDigest.isEqual(current, target)) return true
        }
        return false
    }

    /** What the key [from] signs to name [to] its successor at [at]: the prefix, both keys, the date in 8 bytes big-endian. */
    fun successionMessage(from: ByteArray, to: ByteArray, at: Long): ByteArray {
        val date = ByteArray(8) { i -> (at ushr (56 - 8 * i)).toByte() }
        return SUCCESSION_PREFIX.encodeToByteArray() + from + to + date
    }

    /** 32 random bytes, in base64url without padding, as the route takes them. */
    fun nonce(): String {
        val bytes = ByteArray(32).also { SecureRandom().nextBytes(it) }
        return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
    }

    /** The 32 bytes of an `ed25519:<base64>` key; null when it is not one. */
    fun parseKey(key: String): ByteArray? {
        if (!key.startsWith(KEY_PREFIX)) return null
        val raw = runCatching { Base64.getDecoder().decode(key.removePrefix(KEY_PREFIX)) }.getOrNull() ?: return null
        return raw.takeIf { it.size == 32 }
    }

    /** What mDNS announces as `fp=`: the first 16 bytes of the key's SHA-256, in hex. */
    fun fingerprint(pub: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(pub).take(16).joinToString("") { "%02x".format(it) }

    /** [fingerprint] of an `ed25519:` key; null when it is not one. */
    fun fingerprint(key: String): String? = parseKey(key)?.let { fingerprint(it) }

    /** Whether two `ed25519:` keys are the same key, whatever their padding. */
    fun sameKey(a: String, b: String): Boolean {
        val x = parseKey(a) ?: return false
        val y = parseKey(b) ?: return false
        return MessageDigest.isEqual(x, y)
    }

    /** Whether [proof] is the server's signature of [nonce] with [pub]. */
    fun verify(pub: ByteArray, nonce: ByteArray, proof: ByteArray): Boolean {
        if (pub.size != 32 || proof.size != 64) return false
        return verifySignature(pub, PROOF_PREFIX.encodeToByteArray() + nonce, proof)
    }

    private fun verifySignature(pub: ByteArray, message: ByteArray, sig: ByteArray): Boolean =
        platformVerify(pub, message, sig) ?: Ed25519.verify(pub, message, sig)

    private fun decodeUrl(s: String): ByteArray? = runCatching { Base64.getUrlDecoder().decode(s.trimEnd('=')) }.getOrNull()

    /** Base64, standard (as Go writes bytes in JSON) or URL-safe, padded or not. */
    private fun decodeAny(s: String): ByteArray? =
        runCatching { Base64.getDecoder().decode(s.trimEnd('=')) }.getOrNull() ?: decodeUrl(s)

    /** Android's own Ed25519 (API 33 and later, through Conscrypt); null where it has none. */
    private fun platformVerify(pub: ByteArray, message: ByteArray, sig: ByteArray): Boolean? = runCatching {
        val spec = X509EncodedKeySpec(X509_PREFIX + pub)
        val key = KeyFactory.getInstance("Ed25519").generatePublic(spec)
        Signature.getInstance("Ed25519").run {
            initVerify(key)
            update(message)
            verify(sig)
        }
    }.getOrNull()

    /** The DER head of an Ed25519 SubjectPublicKeyInfo, before the 32 bytes of the key. */
    private val X509_PREFIX = byteArrayOf(0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00)
}

/**
 * Ed25519 verification after RFC 8032, for the TVs and phones whose Android has none (before API 33, the 32-bit KONKA
 * among them). Slow next to a native one (some ms), and asked once per check. Only public data goes through it.
 */
internal object Ed25519 {
    private val P: BigInteger = BigInteger.ONE.shiftLeft(255).subtract(BigInteger.valueOf(19))
    private val L: BigInteger = BigInteger.ONE.shiftLeft(252).add(BigInteger("27742317777372353535851937790883648493"))
    private val D: BigInteger = BigInteger.valueOf(-121665).multiply(BigInteger.valueOf(121666).modInverse(P)).mod(P)
    private val SQRT_M1: BigInteger = BigInteger.valueOf(2).modPow(P.subtract(BigInteger.ONE).shiftRight(2), P)
    private val TWO: BigInteger = BigInteger.valueOf(2)

    /** A point in extended coordinates: x = X/Z, y = Y/Z, x·y = T/Z. */
    private class Point(val x: BigInteger, val y: BigInteger, val z: BigInteger, val t: BigInteger)

    private val IDENTITY = Point(BigInteger.ZERO, BigInteger.ONE, BigInteger.ONE, BigInteger.ZERO)
    private val B: Point = run {
        val y = BigInteger.valueOf(4).multiply(BigInteger.valueOf(5).modInverse(P)).mod(P)
        val x = recoverX(y, 0)!!
        Point(x, y, BigInteger.ONE, x.multiply(y).mod(P))
    }

    private fun add(p: Point, q: Point): Point {
        val a = p.y.subtract(p.x).multiply(q.y.subtract(q.x)).mod(P)
        val b = p.y.add(p.x).multiply(q.y.add(q.x)).mod(P)
        val c = TWO.multiply(p.t).multiply(q.t).multiply(D).mod(P)
        val d = TWO.multiply(p.z).multiply(q.z).mod(P)
        val e = b.subtract(a)
        val f = d.subtract(c)
        val g = d.add(c)
        val h = b.add(a)
        return Point(e.multiply(f).mod(P), g.multiply(h).mod(P), f.multiply(g).mod(P), e.multiply(h).mod(P))
    }

    private fun multiply(s: BigInteger, p: Point): Point {
        var q = IDENTITY
        var r = p
        var k = s
        while (k.signum() > 0) {
            if (k.testBit(0)) q = add(q, r)
            r = add(r, r)
            k = k.shiftRight(1)
        }
        return q
    }

    private fun equal(p: Point, q: Point): Boolean =
        p.x.multiply(q.z).subtract(q.x.multiply(p.z)).mod(P).signum() == 0 &&
            p.y.multiply(q.z).subtract(q.y.multiply(p.z)).mod(P).signum() == 0

    private fun recoverX(y: BigInteger, sign: Int): BigInteger? {
        if (y >= P) return null
        val y2 = y.multiply(y)
        val x2 = y2.subtract(BigInteger.ONE).multiply(D.multiply(y2).add(BigInteger.ONE).modInverse(P)).mod(P)
        if (x2.signum() == 0) return if (sign == 1) null else BigInteger.ZERO
        var x = x2.modPow(P.add(BigInteger.valueOf(3)).shiftRight(3), P)
        if (x.multiply(x).subtract(x2).mod(P).signum() != 0) x = x.multiply(SQRT_M1).mod(P)
        if (x.multiply(x).subtract(x2).mod(P).signum() != 0) return null
        if (x.testBit(0) != (sign == 1)) x = P.subtract(x)
        return x
    }

    private fun decode(bytes: ByteArray): Point? {
        if (bytes.size != 32) return null
        val y = littleEndian(bytes).clearBit(255)
        val sign = (bytes[31].toInt() shr 7) and 1
        val x = recoverX(y, sign) ?: return null
        return Point(x, y, BigInteger.ONE, x.multiply(y).mod(P))
    }

    private fun littleEndian(bytes: ByteArray): BigInteger = BigInteger(1, bytes.reversedArray())

    fun verify(pub: ByteArray, message: ByteArray, sig: ByteArray): Boolean {
        if (pub.size != 32 || sig.size != 64) return false
        val a = decode(pub) ?: return false
        val rBytes = sig.copyOfRange(0, 32)
        val r = decode(rBytes) ?: return false
        val s = littleEndian(sig.copyOfRange(32, 64))
        if (s >= L) return false
        val digest = MessageDigest.getInstance("SHA-512").run {
            update(rBytes)
            update(pub)
            update(message)
            digest()
        }
        val h = littleEndian(digest).mod(L)
        return equal(multiply(s, B), add(r, multiply(h, a)))
    }
}
