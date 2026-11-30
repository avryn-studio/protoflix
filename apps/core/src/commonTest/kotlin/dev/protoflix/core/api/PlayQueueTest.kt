package dev.protoflix.core.api

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PlayQueueTest {
    // The shape of ADR 0057's MusicQueue, with a field the app does not know yet.
    private val body = """
        {"device_id":"dev_1","version":12,"context":{"kind":"album","id":"itm_a","title":"Inoubliable","radio":true},
         "settings":{"autoplay":true,"shuffle":false,"repeat":"off"},
         "previous":null,
         "current":{"id":"q3","part":"context","source":"library","track_id":"itm_t","title":"Inoubliable","artist":"Cozik","liked":false,
                    "reason":{"code":"seed","text":"Ce que vous avez lancé"}},
         "position_ms":4200,
         "upcoming":[
           {"id":"q4","part":"auto","source":"youtube","video_id":"abc","title":"Gone","artist":"X","liked":false,"unavailable":"refused"},
           {"id":"q5","part":"auto","source":"youtube","video_id":"def","title":"Next","artist":"Y","liked":true,"ready":true,
            "reason":{"code":"youtube_radio","text":"Radio YouTube de Cozik"}}
         ],
         "window_size":5,"counts":{"played":2,"next_up":0,"context":0,"auto":2},"ended":false,"updated_at":"2026-11-29T18:00:00Z","new":1}
    """.trimIndent()

    @Test
    fun readsTheQueueAndSkipsWhatCannotBeHeard() {
        val q = Wire.decodeFromString(PlayQueue.serializer(), body)
        assertEquals(12, q.version)
        assertTrue(q.context.radio)
        assertNull(q.previous)
        assertEquals("itm_t", q.current?.track_id)
        assertFalse(q.current!!.passing)
        // The refused song is passed over without a word: the next one that can be heard is q5.
        assertEquals("q5", q.next?.id)
        assertTrue(q.next!!.passing)
        assertEquals("Radio YouTube de Cozik", q.next?.reason?.text)
    }
}
