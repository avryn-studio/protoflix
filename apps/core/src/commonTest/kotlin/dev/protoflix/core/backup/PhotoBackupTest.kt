package dev.protoflix.core.backup

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpRequest
import dev.protoflix.core.api.HttpResponse
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.Wire
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PhotoBackupTest {
    /** The private space as the server keeps it (server/internal/privatespace): uploads, photos, quota. */
    private class Server : Http {
        class Up(val name: String, val size: Int, var bytes: ByteArray = ByteArray(0))
        val photos = mutableListOf<Pair<String, ByteArray>>()
        val open = mutableMapOf<String, Up>()
        val asked = mutableListOf<String>()
        var quota = Long.MAX_VALUE
        private var serial = 0

        /** Before the request is handled: throw to cut it there. */
        var before: (HttpRequest) -> Unit = {}
        /** After: throw to lose the answer only. */
        var after: (HttpRequest) -> Unit = {}
        /** A refusal in place of an answer. */
        var refuse: (HttpRequest) -> Pair<Int, String>? = { null }

        override suspend fun open(request: HttpRequest): HttpResponse {
            before(request)
            asked += request.method + " " + request.url.substringAfter("/me/library").substringBefore('?').replace(Regex("up_\\d+|ph_\\d+"), "*")
            val r = refuse(request)?.let { (s, code) -> answer(s, """{"code":"$code"}""".encodeToByteArray()) } ?: handle(request)
            after(request)
            return r
        }

        private fun handle(q: HttpRequest): HttpResponse {
            val path = q.url.substringAfter("/me/library").substringBefore('?')
            val id = path.substringAfterLast('/')
            return when {
                q.method == "POST" -> {
                    val body = Wire.parseToJsonElement(q.body!!.decodeToString()).jsonObject
                    val size = body["size_bytes"]!!.jsonPrimitive.content.toInt()
                    if (photos.sumOf { it.second.size } + open.values.sumOf { it.size } + size > quota) return answer(507, """{"code":"quota_exceeded"}""".encodeToByteArray())
                    val new = "up_${++serial}"
                    open[new] = Up(body["filename"]!!.jsonPrimitive.content, size)
                    answer(201, """{"id":"$new","filename":"x","size_bytes":$size,"offset_bytes":0}""".encodeToByteArray())
                }
                path == "/photos" -> {
                    val from = q.url.substringAfter("cursor=", "0").substringBefore('&').toInt()
                    val page = photos.drop(from).take(2)
                    val next = (from + 2).takeIf { it < photos.size }
                    val items = page.mapIndexed { i, (n, b) -> """{"id":"ph_${from + i}","name":"$n","size_bytes":${b.size},"url":"/api/v1/me/library/photos/ph_${from + i}/file"}""" }
                    answer(200, """{"items":[${items.joinToString(",")}],"total":${photos.size},"next_cursor":${next?.let { "\"$it\"" }}}""".encodeToByteArray())
                }
                path.endsWith("/file") -> {
                    val bytes = photos[path.substringAfter("ph_").substringBefore('/').toInt()].second
                    val (a, b) = q.headers["Range"]!!.removePrefix("bytes=").split('-').map { it.toInt() }
                    answer(206, bytes.copyOfRange(a, minOf(b + 1, bytes.size)))
                }
                q.method == "DELETE" -> if (open.remove(id) != null) answer(204) else answer(404)
                else -> {
                    val up = open[id] ?: return answer(404)
                    if (q.method == "HEAD") return answer(204, headers = mapOf("Upload-Offset" to "${up.bytes.size}", "Upload-Length" to "${up.size}"))
                    assertEquals("application/offset+octet-stream", q.headers["Content-Type"])
                    if (q.headers["Upload-Offset"]!!.toInt() != up.bytes.size) return answer(409, """{"code":"upload_offset_mismatch"}""".encodeToByteArray())
                    up.bytes += q.body!!
                    val done = up.bytes.size == up.size
                    if (done) { open.remove(id); photos.add(0, up.name to up.bytes) }
                    answer(204, headers = mapOf("Upload-Offset" to "${up.bytes.size}") + if (done) mapOf("Upload-Complete" to "1") else emptyMap())
                }
            }
        }

        private fun answer(status: Int, body: ByteArray = ByteArray(0), headers: Map<String, String> = emptyMap()) = object : HttpResponse {
            var at = 0
            override val status = status
            override fun header(name: String) = headers[name]
            override suspend fun read(buffer: ByteArray): Int {
                if (at >= body.size) return -1
                val n = minOf(buffer.size, body.size - at)
                body.copyInto(buffer, 0, at, at + n)
                at += n
                return n
            }
            override fun close() {}
        }
    }

    private class Phone : PhotoSource {
        val files = linkedMapOf<Shot, ByteArray>()
        fun take(id: Int, size: Int = 1000, album: String = "cam", added: Long = id.toLong(), mime: String = "image/jpeg", name: String = "IMG_$id.jpg", seed: Int = id): Shot {
            val shot = Shot("$id", album, name, mime, size.toLong(), added, added)
            files[shot] = Random(seed).nextBytes(size)
            return shot
        }
        override suspend fun albums() = emptyList<DeviceAlbum>()
        override suspend fun shots(albums: Set<String>) = files.keys.filter { it.album in albums }
        override suspend fun open(shot: Shot): PhotoFile? = files[shot]?.let { b ->
            object : PhotoFile {
                override val size = b.size.toLong()
                override suspend fun read(offset: Long, length: Int) = b.copyOfRange(offset.toInt(), minOf(offset.toInt() + length, b.size))
                override fun close() {}
            }
        }
    }

    private class Log : BackupLog {
        val lines = mutableListOf<String>()
        override fun read() = lines.toList()
        override fun add(line: String) { lines += line }
    }

    private val server = Server()
    private val phone = Phone()
    private val log = Log()
    private val plan = BackupPlan(on = true, albums = setOf("cam"), older = true)
    private var may: () -> BackupStop? = { null }

    private suspend fun run(plan: BackupPlan = this.plan, log: Log = this.log) =
        PhotoBackup(Api("http://srv", { "tok" }, { null }, server, "mobile"), phone, log, { may() }, { 42 }).run(plan)

    private fun sentBytes() = server.asked.count { it.startsWith("PATCH") }

    @Test
    fun offUntilTurnedOnAndOverWifiByDefault() = runTest {
        phone.take(1)
        assertFalse(BackupPlan().on)
        assertTrue(BackupPlan().wifiOnly)
        run(BackupPlan(albums = setOf("cam"), older = true))
        assertEquals(emptyList(), server.asked)
    }

    @Test
    fun onlyTheChosenAlbumsAndTheNewPhotos() = runTest {
        phone.take(1, added = 100)
        phone.take(2, added = 200)
        phone.take(3, added = 300, album = "whatsapp")
        val end = run(plan.copy(older = false, since = 150))
        assertEquals(listOf("IMG_2.jpg"), server.photos.map { it.first })
        assertEquals(1, end.saved)
        assertEquals(42, end.endedAt)
        assertNull(end.stop)
    }

    @Test
    fun aPhotoIsSentWholeAndOnce() = runTest {
        val shot = phone.take(1, size = (PhotoBackup.PIECE * 2 + 500).toInt())
        run()
        assertContentEquals(phone.files[shot], server.photos.single().second)
        assertEquals(3, sentBytes())
        server.asked.clear()
        run()
        assertEquals(emptyList(), server.asked, "nothing new: the server is not even asked")
    }

    /** The app reinstalled, or the phone's photos indexed anew: its log knows nothing, the space does. */
    @Test
    fun aLostLogSendsNothingAgain() = runTest {
        repeat(5) { phone.take(it + 1, size = 200_000 + it) }
        run()
        assertEquals(5, server.photos.size)
        val anew = Log()
        assertEquals(5, run(log = anew).saved)
        assertEquals(5, server.photos.size)
        assertEquals(5, anew.lines.size)
    }

    @Test
    fun aCopyOfAPhotoInAnotherAlbumIsNotSentTwice() = runTest {
        phone.take(1, seed = 9)
        phone.take(2, seed = 9, name = "IMG_1 (1).jpg")
        assertEquals(2, run().saved)
        assertEquals(1, server.photos.size)
    }

    /** Same size, other bytes: another photo, which must not pass for saved. */
    @Test
    fun aPhotoOfTheSameSizeIsStillSent() = runTest {
        phone.take(1, size = 300_000)
        phone.take(2, size = 300_000)
        run()
        assertEquals(2, server.photos.size)
    }

    @Test
    fun aCutGoesOnWhereTheServerStands() = runTest {
        val shot = phone.take(1, size = (PhotoBackup.PIECE * 3).toInt())
        server.before = { if (it.method == "PATCH" && it.headers["Upload-Offset"] != "0") throw CancellationException("the job is stopped") }
        assertFailsWith<CancellationException> { run() }
        assertEquals(PhotoBackup.PIECE.toInt(), server.open.values.single().bytes.size)
        server.before = {}
        server.asked.clear()
        run()
        assertEquals(listOf("HEAD /uploads/*", "PATCH /uploads/*", "PATCH /uploads/*"), server.asked)
        assertContentEquals(phone.files[shot], server.photos.single().second)
    }

    /** The last piece arrived, its answer did not: the photo is in the space, and must not go there again. */
    @Test
    fun aLostLastAnswerDoesNotSendAgain() = runTest {
        phone.take(1)
        var lost = false
        server.after = { if (it.method == "PATCH" && !lost) { lost = true; throw Unreachable(RuntimeException("cut")) } }
        val end = run()
        assertEquals(1, server.photos.size)
        assertEquals(1, end.saved)
        assertEquals(1, server.asked.count { it.startsWith("POST") })
    }

    @Test
    fun aNetworkGoneStopsAndSaysSo() = runTest {
        phone.take(1)
        server.before = { throw Unreachable(RuntimeException("no network")) }
        val end = run()
        assertEquals(BackupStop.NETWORK, end.stop)
        assertTrue(end.stop!!.retry)
        assertEquals(0, end.saved)
    }

    @Test
    fun wifiGoneStopsBeforeTheNextPiece() = runTest {
        phone.take(1, size = (PhotoBackup.PIECE * 3).toInt())
        may = { if (sentBytes() >= 1) BackupStop.WIFI else null }
        assertEquals(BackupStop.WIFI, run().stop)
        assertEquals(1, sentBytes())
    }

    @Test
    fun aFullQuotaStopsWithoutLosingAnything() = runTest {
        phone.take(1)
        phone.take(2)
        server.quota = 1500
        val end = run()
        assertEquals(BackupStop.QUOTA, end.stop)
        assertEquals(1 to 2, end.done to end.total)
        server.quota = 5000
        assertNull(run().stop)
        assertEquals(2, server.photos.size)
    }

    /** One bad photo does not hold the others, and is not tried for ever. */
    @Test
    fun aRefusedPhotoIsSaidAndLeftAside() = runTest {
        phone.take(1, name = "bad one.jpg")
        phone.take(2)
        server.refuse = { if (it.method == "POST" && "bad one" in it.body!!.decodeToString()) 415 to "unsupported_media_type" else null }
        assertEquals(listOf("bad one.jpg"), run().refused)
        assertEquals(1, server.photos.size)
        server.asked.clear()
        assertEquals(listOf("bad one.jpg"), run().refused)
        assertEquals(emptyList(), server.asked)
    }

    /** A proxy's own limit on a request says nothing of the photo: it stays to send. */
    @Test
    fun aProxysRefusalCondemnsNoPhoto() = runTest {
        phone.take(1)
        server.refuse = { if (it.method == "PATCH") 413 to "" else null }
        val end = run()
        assertEquals(BackupStop.SERVER, end.stop)
        assertEquals(emptyList(), end.refused)
    }

    /** Its photo deleted from the phone half-way: the room it held in the quota is given back. */
    @Test
    fun anAbandonedUploadFreesItsRoom() = runTest {
        val shot = phone.take(1, size = (PhotoBackup.PIECE * 2).toInt())
        may = { if (sentBytes() >= 1) BackupStop.WIFI else null }
        run()
        assertEquals(1, server.open.size)
        may = { null }
        phone.files.remove(shot)
        run()
        assertEquals(0, server.open.size)
        assertEquals(0, server.photos.size)
    }

    @Test
    fun kindsTheServerDoesNotTakeAreCountedAndNamesFitTheirKind() = runTest {
        phone.take(1, mime = "image/x-adobe-dng", name = "RAW.dng")
        phone.take(2, name = "sans extension")
        val end = run()
        assertEquals(1, end.unsupported)
        assertEquals("sans extension.jpg", server.photos.single().first)
    }

    @Test
    fun aRevokedSessionStops() = runTest {
        phone.take(1)
        server.refuse = { 401 to "unauthorized" }
        assertEquals(BackupStop.SIGNED_OUT, run().stop)
    }
}
