package dev.protoflix.core.discovery

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpResponse
import dev.protoflix.core.api.KeySuccession
import dev.protoflix.core.api.ServerInfo
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import java.security.KeyFactory
import java.security.Signature
import java.security.spec.EdECPrivateKeySpec
import java.security.spec.NamedParameterSpec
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

    // ADR 0066. Made by Go's crypto/ed25519: seeds of 32 bytes i*11+j for A (1), B (2), C (3), D (4); acts A→B at
    // 1797000000 and B→C at 1800000000, signed over "protoflix-key-succession-v1\n" ‖ from ‖ to ‖ at (big-endian).
    private val keyA = "ed25519:VCgh6VKd0a0kO/3/XGQKZRlLSBaYemUN6GHXzp5BemM="
    private val keyB = "ed25519:GbIGyROMTpk09WvO40Tf9BvGzbc6q9NkJr2XpQ43gx4="
    private val keyC = "ed25519:5/FioQvsVZr+oZXk3OhLaVaNXSywlj60RsBoXisX8vA="
    private val keyD = "ed25519:C5Ds9Kj1DhTRkTYV2dtEEkIyWk5UmN16cImppVtDXEE="
    private val aToB = KeySuccession(
        keyA, keyB, 1797000000,
        "1nZoUfHYtFHyJmJZSuS541kYVVHudln5RrIRlrS7vXqmhWqyhC1i6aljS3QHliV+adSK6VJzMfN/8I+fHZRQBg==",
    )
    private val bToC = KeySuccession(
        keyB, keyC, 1800000000,
        "hlt2wLofiXHaHdLCGMdRxl8T0UeGPplYXyZeNAVFwrrlmHgCgmI+yTFjg18wSC4TdeOWjD9Wd3nMDooVCSUNCg==",
    )

    @Test
    fun successionOfTwoLeadsToTheServedKey() {
        assertTrue(ServerIdentity.follows(keyA, keyC, listOf(aToB, bToC)))
        assertTrue(ServerIdentity.follows(keyA, keyB, listOf(aToB, bToC)))
        // Pinned between two rotations: the act it never saw is skipped, the next one taken.
        assertTrue(ServerIdentity.follows(keyB, keyC, listOf(aToB, bToC)))
        // The signature as base64url, without padding, holds too.
        val url = bToC.copy(sig = Base64.getUrlEncoder().withoutPadding().encodeToString(Base64.getDecoder().decode(bToC.sig)))
        assertTrue(ServerIdentity.follows(keyA, keyC, listOf(aToB, url)))
    }

    @Test
    fun aBrokenSignatureStopsTheChain() {
        val sig = Base64.getDecoder().decode(bToC.sig).also { it[5] = (it[5].toInt() xor 1).toByte() }
        val bent = bToC.copy(sig = Base64.getEncoder().encodeToString(sig))
        assertFalse(ServerIdentity.follows(keyA, keyC, listOf(aToB, bent)))
        // The date is signed: another one breaks the act.
        assertFalse(ServerIdentity.follows(keyA, keyC, listOf(aToB, bToC.copy(at = bToC.at + 1))))
        // A good signature carried over to another successor.
        assertFalse(ServerIdentity.follows(keyA, keyD, listOf(aToB, bToC.copy(to = keyD))))
        assertFalse(ServerIdentity.follows(keyA, keyC, listOf(aToB, bToC.copy(sig = "AAAA"))))
    }

    @Test
    fun aChainThatMissesTheServedKeyFails() {
        assertFalse(ServerIdentity.follows(keyA, keyD, listOf(aToB, bToC)))
        assertFalse(ServerIdentity.follows(keyA, keyC, listOf(aToB)))
        assertFalse(ServerIdentity.follows(keyA, keyC, null))
        assertFalse(ServerIdentity.follows(keyA, keyC, emptyList()))
        // From a key that never was in the chain.
        assertFalse(ServerIdentity.follows(keyD, keyC, listOf(aToB, bToC)))
        // Backwards: the old key is not a successor of the new one.
        assertFalse(ServerIdentity.follows(keyC, keyA, listOf(aToB, bToC)))
    }

    @Test
    fun actsOutOfOrderAreNotFollowed() {
        assertFalse(ServerIdentity.follows(keyA, keyC, listOf(bToC, aToB)))
        // Stray acts in between are ignored, the chain still holds.
        val stray = KeySuccession(keyD, keyC, 1798000000, aToB.sig)
        assertTrue(ServerIdentity.follows(keyA, keyC, listOf(aToB, stray, KeySuccession(), bToC)))
    }

    @Test
    fun checkTellsASuccessionFromAChange() = runTest {
        // The server now holds C and signs the nonce with it; the app pinned A.
        val seedC = ByteArray(32) { (3 * 11 + it).toByte() }
        assertEquals(ServerIdentity.Check.Succeeded(keyC), ServerIdentity.check(server(seedC, keyC, listOf(aToB, bToC)), keyA))
        assertEquals(ServerIdentity.Check.Changed(keyC), ServerIdentity.check(server(seedC, keyC, listOf(aToB)), keyA))
        assertEquals(ServerIdentity.Check.Changed(keyC), ServerIdentity.check(server(seedC, keyC, null), keyA))
        assertEquals(ServerIdentity.Check.Same(keyC), ServerIdentity.check(server(seedC, keyC, listOf(aToB, bToC)), keyC))
        // A good chain does not stand in for the proof: a server that cannot sign as C is refused.
        val seedD = ByteArray(32) { (4 * 11 + it).toByte() }
        assertEquals(ServerIdentity.Check.BadProof, ServerIdentity.check(server(seedD, keyC, listOf(aToB, bToC)), keyA))
    }

    /** A server whose `/server/info` serves [key], with [history], and signs the nonce with [seed]. */
    private fun server(seed: ByteArray, key: String, history: List<KeySuccession>?): Api {
        val signer = KeyFactory.getInstance("Ed25519").generatePrivate(EdECPrivateKeySpec(NamedParameterSpec.ED25519, seed))
        val http = Http { request ->
            val nonce = url(request.url.substringAfter("nonce="))
            val proof = Signature.getInstance("Ed25519").run {
                initSign(signer)
                update(ServerIdentity.PROOF_PREFIX.encodeToByteArray() + nonce)
                sign()
            }
            val info = ServerInfo(
                name = "srv", api_version = "1", key = key,
                proof = Base64.getUrlEncoder().withoutPadding().encodeToString(proof), key_history = history,
            )
            val bytes = Json.encodeToString(ServerInfo.serializer(), info).encodeToByteArray()
            object : HttpResponse {
                var done = false
                override val status = 200
                override fun header(name: String): String? = if (name.equals("Content-Type", true)) "application/json" else null
                override suspend fun read(buffer: ByteArray): Int {
                    if (done) return -1
                    done = true
                    bytes.copyInto(buffer)
                    return bytes.size
                }
                override fun close() {}
            }
        }
        return Api("http://srv", { null }, { null }, http, "test")
    }

    @Test
    fun noncesAreFresh() {
        val a = ServerIdentity.nonce()
        assertEquals(32, url(a).size)
        assertFalse(a == ServerIdentity.nonce())
    }
}
