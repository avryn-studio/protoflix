package dev.protoflix.core.discovery

import java.util.Base64
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Audit V1, 6.6: the app's check against what the server's Go makes (server/internal/discovery/identity.go). */
class ServerIdentityTest {
    // Made by Go's crypto/ed25519 with discovery.Proof's prefix: seed i*7+1, nonce 255-i, 32 bytes each.
    private val key = "ed25519:5AMJmM/VrRcjwWn5VqoLnrhhm1mSvWEsKvQo68efjfA="
    private val fingerprint = "d3c05ab2093cb2205b52f71c54e2c8d4"
    private val nonce = "__79_Pv6-fj39vX08_Lx8O_u7ezr6uno5-bl5OPi4eA"
    private val proof = "l0kblczWAyy-MnjlEh2ZY7HQvCf2frsuRVDTdo4EDYPYmPTdqaG1aNtbiZnblyxZ1hqoL6Yv7r8RPjMIRwpVDg"

    private fun url(s: String) = Base64.getUrlDecoder().decode(s)
    private fun hex(s: String) = s.chunked(2).map { it.toInt(16).toByte() }.toByteArray()

    @Test
    fun goProofHolds() {
        val pub = ServerIdentity.parseKey(key)!!
        assertTrue(ServerIdentity.verify(pub, url(nonce), url(proof)))
        assertEquals(fingerprint, ServerIdentity.fingerprint(key))
    }

    @Test
    fun ourOwnVerifierAgrees() {
        // The path of an Android without Ed25519: the message as the server signs it.
        val pub = ServerIdentity.parseKey(key)!!
        val message = ServerIdentity.PROOF_PREFIX.encodeToByteArray() + url(nonce)
        assertTrue(Ed25519.verify(pub, message, url(proof)))
        assertFalse(Ed25519.verify(pub, message + 0, url(proof)))
        val bent = url(proof).also { it[10] = (it[10].toInt() xor 1).toByte() }
        assertFalse(Ed25519.verify(pub, message, bent))
    }

    @Test
    fun rfc8032FirstVector() {
        val pub = hex("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
        val sig = hex("e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b")
        assertTrue(Ed25519.verify(pub, ByteArray(0), sig))
    }

    @Test
    fun anotherNonceFails() {
        val pub = ServerIdentity.parseKey(key)!!
        val other = url(nonce).also { it[0] = 0 }
        assertFalse(ServerIdentity.verify(pub, other, url(proof)))
    }

    @Test
    fun keysParseStrictly() {
        assertNull(ServerIdentity.parseKey("rsa:AAAA"))
        assertNull(ServerIdentity.parseKey("ed25519:AAAA"))
        assertNull(ServerIdentity.parseKey("ed25519:not base64!"))
        assertTrue(ServerIdentity.sameKey(key, key.trimEnd('=')))
        assertFalse(ServerIdentity.sameKey(key, "ed25519:" + Base64.getEncoder().encodeToString(ByteArray(32))))
    }

    @Test
    fun noncesAreFresh() {
        val a = ServerIdentity.nonce()
        assertEquals(32, url(a).size)
        assertFalse(a == ServerIdentity.nonce())
    }
}
