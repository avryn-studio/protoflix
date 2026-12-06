package dev.protoflix.tv.data

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import okhttp3.Dispatcher
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

/** One client for the app: images, API and media share its connections. */
val SharedHttp: OkHttpClient = OkHttpClient.Builder()
    .connectTimeout(6, TimeUnit.SECONDS)
    .readTimeout(30, TimeUnit.SECONDS)
    .retryOnConnectionFailure(true)
    .dispatcher(Dispatcher().apply { maxRequestsPerHost = 8 })
    .build()

private val Transport = OkHttpTransport(SharedHttp)

/** The API as the TV speaks it: over [SharedHttp], announcing itself as `tv` where the server chooses what to show. */
fun tvApi(baseUrl: String, token: () -> String?, deviceSecret: () -> String?, ready: (suspend () -> Unit)? = null) =
    Api(baseUrl, token, deviceSecret, Transport, "tv", ready)
