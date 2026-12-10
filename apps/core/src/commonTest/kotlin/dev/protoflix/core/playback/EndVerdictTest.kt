package dev.protoflix.core.playback

import kotlin.test.Test
import kotlin.test.assertEquals

/** Lost, season 3 on the reference TV (2026-12-08 and 09): what each end of the player meant. */
class EndVerdictTest {
    private val episode = 2_431_000L // S03E02, 40 min 31 s

    @Test
    fun aConversionAtTheFilmsEndHasEndedEvenIfTheSessionSaidItWasStillConverting() {
        // The session was opened at 10 min with output_complete false; its list ran out at the film's end.
        assertEquals(EndVerdict.Ended, endVerdict("transcode", outputComplete = false, positionMs = 2_430_648, durationMs = episode))
        assertEquals(EndVerdict.Ended, endVerdict("transcode", outputComplete = true, positionMs = 600_000, durationMs = episode))
    }

    @Test
    fun aConversionThatOnlyRanOutOfWhatWasMadeAsksTheServer() {
        assertEquals(EndVerdict.AskServer, endVerdict("transcode", outputComplete = false, positionMs = 600_000, durationMs = episode))
        assertEquals(EndVerdict.AskServer, endVerdict("remux", outputComplete = false, positionMs = 1_200_000, durationMs = episode))
    }

    @Test
    fun aFileSentAsItIsThatStopsAtOnceWasNotReadAndDoesNotLeadToTheNextEpisode() {
        // S03E04, an AVI: "ended" after 142 ms, and S03E05 started instead.
        assertEquals(EndVerdict.Unreadable, endVerdict("direct_play", outputComplete = true, positionMs = 142, durationMs = 2_433_000))
    }

    @Test
    fun aFileSentAsItIsEndsAtItsEndOrCloseToIt() {
        assertEquals(EndVerdict.Ended, endVerdict("direct_play", outputComplete = true, positionMs = 2_597_760, durationMs = 2_597_760))
        // A file a little shorter than its announced length: the credits' last minute.
        assertEquals(EndVerdict.Ended, endVerdict("direct_play", outputComplete = true, positionMs = 2_560_000, durationMs = 2_597_760))
        // Length unknown: nothing to compare with.
        assertEquals(EndVerdict.Ended, endVerdict("direct_play", outputComplete = true, positionMs = 142, durationMs = 0))
    }
}
