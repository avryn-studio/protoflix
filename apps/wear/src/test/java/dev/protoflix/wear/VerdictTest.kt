package dev.protoflix.wear

import dev.protoflix.core.discovery.ServerIdentity
import dev.protoflix.core.discovery.ServerIdentity.Check
import org.junit.Assert.assertEquals
import org.junit.Test
import java.util.Base64

/** The watch's rules for its server's identity (audit V1, 6.6), the phone's own. */
class VerdictTest {
    private fun key(b: Int) = "ed25519:" + Base64.getEncoder().encodeToString(ByteArray(32) { b.toByte() })
    private val a = key(1)
    private val b = key(2)

    @Test
    fun theFirstKeyIsPinned() {
        assertEquals(Verdict.Go(a), verdict(Check.NotPinned(a), announced = null))
    }

    @Test
    fun aServerFromTheListMustBearTheAnnouncedKey() {
        val fp = ServerIdentity.fingerprint(a)!!
        assertEquals(Verdict.Go(a), verdict(Check.NotPinned(a), announced = fp))
        assertEquals(Verdict.Go(a), verdict(Check.NotPinned(a), announced = fp.uppercase()))
        assertEquals(Verdict.Refuse, verdict(Check.NotPinned(b), announced = fp))
        assertEquals(Verdict.Refuse, verdict(Check.NotPinned(null), announced = fp))
    }

    @Test
    fun aServerOlderThanTheKeyIsLetThroughUnpinned() {
        assertEquals(Verdict.Go(null), verdict(Check.NotPinned(null), announced = null))
    }

    @Test
    fun thePinnedKeyGoesOnAndARotationIsPinned() {
        assertEquals(Verdict.Go(null), verdict(Check.Same(a), announced = null))
        assertEquals(Verdict.Go(b), verdict(Check.Succeeded(b), announced = null))
    }

    @Test
    fun anotherKeyOrABadProofIsRefused() {
        assertEquals(Verdict.Refuse, verdict(Check.Changed(b), announced = null))
        assertEquals(Verdict.Refuse, verdict(Check.Changed(null), announced = null))
        assertEquals(Verdict.Refuse, verdict(Check.BadProof, announced = null))
    }

    @Test
    fun nobodyAnsweringIsTriedAgain() {
        assertEquals(Verdict.Retry, verdict(Check.Unreachable(RuntimeException()), announced = null))
    }
}
