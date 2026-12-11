package dev.protoflix.mobile.android.cast

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CastWireTest {
    private val m = CastWire.Message("sender-protoflix", "receiver-0", CastWire.RECEIVER, """{"type":"GET_STATUS","requestId":1}""")

    /** The bytes Google's own CastMessage gives for the same fields (field numbers and wire types by hand). */
    @Test
    fun aMessageIsTheProtocolBufferOfCastMessage() {
        val b = CastWire.encode(CastWire.Message("a", "b", "n", "p"))
        val want = byteArrayOf(0x08, 0x00, 0x12, 1, 'a'.code.toByte(), 0x1a, 1, 'b'.code.toByte(), 0x22, 1, 'n'.code.toByte(), 0x28, 0x00, 0x32, 1, 'p'.code.toByte())
        assertEquals(want.toList(), b.toList())
    }

    @Test
    fun aFrameIsItsLengthThenTheMessage() {
        val f = CastWire.frame(m)
        val body = CastWire.encode(m)
        assertEquals(body.size + 4, f.size)
        assertEquals(body.size, ((f[0].toInt() and 0xff) shl 24) or ((f[1].toInt() and 0xff) shl 16) or ((f[2].toInt() and 0xff) shl 8) or (f[3].toInt() and 0xff))
    }

    @Test
    fun whatIsWrittenIsReadBack() {
        assertEquals(m, CastWire.decode(CastWire.encode(m)))
        // A payload past 127 bytes takes a two-byte length, and accents count in bytes.
        val long = m.copy(payload = "é".repeat(300))
        assertEquals(long, CastWire.decode(CastWire.encode(long)))
    }

    @Test
    fun aMalformedOrBinaryMessageIsPassedOver() {
        val b = CastWire.encode(m)
        assertNull(CastWire.decode(b.copyOf(b.size - 3)))
        // payload_binary (field 7) instead of a string: nothing to read.
        assertNull(CastWire.decode(byteArrayOf(0x08, 0x00, 0x28, 0x01, 0x3a, 2, 1, 2)))
        assertNull(CastWire.decode(byteArrayOf(0x0f)))
    }

    @Test
    fun aFilmIsLoadedAtItsPlaceWithItsSubtitles() {
        val l = CastMessages.Load("http://srv/api/v1/media/s/tok/hls/index.m3u8", hls = true, startMs = 90_500, title = "Film",
            subtitleUrl = "http://srv/api/v1/media/s/tok/subtitles/s1.vtt", subtitleLanguage = "fre")
        val o = Json.parseToJsonElement(CastMessages.load(7, "sess", l, autoplay = true)).jsonObject
        assertEquals("LOAD", o["type"]!!.jsonPrimitive.content)
        assertEquals(90.5, o["currentTime"]!!.jsonPrimitive.content.toDouble(), 0.0)
        val media = o["media"]!!.jsonObject
        assertEquals("application/x-mpegURL", media["contentType"]!!.jsonPrimitive.content)
        assertEquals("fmp4", media["hlsSegmentFormat"]!!.jsonPrimitive.content)
        assertEquals("Film", media["metadata"]!!.jsonObject["title"]!!.jsonPrimitive.content)
        val track = media["tracks"]!!.jsonArray.single().jsonObject
        assertEquals("text/vtt", track["trackContentType"]!!.jsonPrimitive.content)
        assertEquals("1", o["activeTrackIds"]!!.jsonArray.single().jsonPrimitive.content)

        val plain = Json.parseToJsonElement(CastMessages.load(8, "sess", l.copy(hls = false, subtitleUrl = null), autoplay = false)).jsonObject
        assertEquals("video/mp4", plain["media"]!!.jsonObject["contentType"]!!.jsonPrimitive.content)
        assertFalse("tracks" in plain["media"]!!.jsonObject)
        assertFalse("activeTrackIds" in plain)
    }

    @Test
    fun theReceiverStatusGivesTheRunningAppAndTheVolume() {
        val status = """{"type":"RECEIVER_STATUS","requestId":1,"status":{"applications":[
            {"appId":"E8C28D3C","sessionId":"x","transportId":"y"},
            {"appId":"CC1AD845","displayName":"Default Media Receiver","sessionId":"s-1","transportId":"t-1"}],
            "volume":{"level":0.4,"muted":false}}}"""
        assertEquals(CastMessages.App("CC1AD845", "s-1", "t-1"), CastMessages.app(status))
        assertEquals(0.4, CastMessages.volume(status)!!, 0.0)
        assertNull(CastMessages.app("""{"type":"RECEIVER_STATUS","status":{"volume":{"level":1}}}"""))
        assertNull(CastMessages.app("not json"))
    }

    @Test
    fun theMediaStatusGivesStatePositionAndEnd() {
        val playing = """{"type":"MEDIA_STATUS","status":[{"mediaSessionId":3,"playerState":"PLAYING","currentTime":12.25,
            "media":{"duration":5400.5}}],"requestId":0}"""
        assertEquals(CastMessages.Media(3, "PLAYING", 12_250, 5_400_500, null), CastMessages.media(playing))
        val ended = """{"type":"MEDIA_STATUS","status":[{"mediaSessionId":3,"playerState":"IDLE","idleReason":"FINISHED"}]}"""
        assertEquals("FINISHED", CastMessages.media(ended)!!.idleReason)
        assertNull(CastMessages.media("""{"type":"MEDIA_STATUS","status":[]}"""))
        // A conversion still growing: no duration, what is reachable instead.
        val growing = """{"type":"MEDIA_STATUS","status":[{"mediaSessionId":4,"playerState":"PLAYING","currentTime":9.1,
            "liveSeekableRange":{"start":0,"end":73.887,"isMovingWindow":true,"isLiveDone":false},"media":{"duration":-1}}]}"""
        assertEquals(73_887L, CastMessages.media(growing)!!.durationMs)
    }

    @Test
    fun theVolumeStaysBetweenNothingAndAll() {
        val o = Json.parseToJsonElement(CastMessages.setVolume(2, 1.3)).jsonObject
        assertEquals(1.0, o["volume"]!!.jsonObject["level"]!!.jsonPrimitive.content.toDouble(), 0.0)
        assertTrue(CastMessages.seek(3, 9, 61_000).contains("\"currentTime\":61.0"))
        assertNotNull(CastMessages.type(CastMessages.simple("PING")))
    }
}
