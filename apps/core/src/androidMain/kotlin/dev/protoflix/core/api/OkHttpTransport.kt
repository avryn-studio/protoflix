package dev.protoflix.core.api

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException

/** [Http] over the app's one OkHttp client, so that API, images and media share its connections. */
class OkHttpTransport(private val client: OkHttpClient) : Http {

    override suspend fun open(request: HttpRequest): HttpResponse = withContext(Dispatchers.IO) {
        val type = (request.headers["Content-Type"] ?: "application/json").toMediaType()
        val body = request.body?.toRequestBody(type)
            ?: if (request.method == "GET" || request.method == "HEAD" || request.method == "DELETE") null else ByteArray(0).toRequestBody(type)
        val built = Request.Builder().url(request.url).apply {
            for ((name, value) in request.headers) if (name != "Content-Type") header(name, value)
            method(request.method, body)
        }.build()
        val response = try {
            client.newCall(built).execute()
        } catch (e: IOException) {
            throw Unreachable(e)
        }
        Body(response)
    }

    private class Body(private val response: Response) : HttpResponse {
        private val stream = response.body.byteStream()
        override val status get() = response.code
        override fun header(name: String) = response.header(name)
        override suspend fun read(buffer: ByteArray): Int = withContext(Dispatchers.IO) {
            try {
                stream.read(buffer)
            } catch (e: IOException) {
                throw Unreachable(e)
            }
        }
        override fun close() = response.close()
    }
}
