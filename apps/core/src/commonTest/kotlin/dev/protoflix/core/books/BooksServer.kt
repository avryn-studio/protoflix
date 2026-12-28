package dev.protoflix.core.books

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.BookProgress
import dev.protoflix.core.api.Http
import dev.protoflix.core.api.HttpRequest
import dev.protoflix.core.api.HttpResponse
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.Wire
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/** A server that keeps places as the real one does (books.go, MoveProgress). */
internal class BooksServer : Http {
    var place: BookProgress? = null
    var clock = 0
    var down = false
    val sent = mutableListOf<HttpRequest>()
    val routes = mutableMapOf<String, Pair<Int, String>>()
    var meanwhile: () -> Unit = {}
    val api = Api("http://srv", { "tok" }, { "dev" }, this, "test")

    fun move(p: BookProgress): BookProgress = p.copy(updated_at = "t${++clock}").also { place = it }

    override suspend fun open(request: HttpRequest): HttpResponse {
        if (down) throw Unreachable(RuntimeException("no network"))
        sent += request
        val path = request.url.substringAfter("http://srv")
        if (request.method == "PUT" && "/progress" in path) {
            val known = path.substringAfter("known=").let { if (it == "none") "" else it }
            val p = Wire.decodeFromString(BookProgress.serializer(), request.body!!.decodeToString())
            val before = place
            meanwhile()
            if (before != null && before.updated_at != known && before.beyond(p)) {
                return answer(409, """{"code":"book_further","progress":${Wire.encodeToString(BookProgress.serializer(), before)}}""")
            }
            return answer(200, Wire.encodeToString(BookProgress.serializer(), move(p)))
        }
        val (status, body) = routes[request.method + " " + path] ?: (404 to """{"code":"not_found"}""")
        return answer(status, body)
    }

    fun field(i: Int, name: String) = Wire.parseToJsonElement(sent[i].body!!.decodeToString()).jsonObject[name]!!.jsonPrimitive.content

    private fun answer(code: Int, body: String) = object : HttpResponse {
        val bytes = body.encodeToByteArray()
        var at = 0
        override val status = code
        override fun header(name: String): String? = if (name == "Content-Type") "image/png" else null
        override suspend fun read(buffer: ByteArray): Int {
            if (at >= bytes.size) return -1
            val n = minOf(buffer.size, bytes.size - at)
            bytes.copyInto(buffer, 0, at, at + n)
            at += n
            return n
        }
        override fun close() {}
    }
}

internal fun at(place: Int, offset: Int = 0, percent: Double = place / 10.0, finished: Boolean = false) = BookProgress("fil_1", place, offset, percent, finished)
