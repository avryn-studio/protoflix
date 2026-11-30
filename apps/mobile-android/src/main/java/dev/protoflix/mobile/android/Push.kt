package dev.protoflix.mobile.android

import android.content.Context
import android.util.Base64
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Notification
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.api.registerPush
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/**
 * Instant notifications through the project's relay (ADR 0034), beside the quarter-hour check that stays the way
 * without Google. The phone gives its FCM token to the relay and gets an opaque handle; it gives that handle and a
 * key of its own to its server; the server encrypts each notification under that key, and the relay, which cannot
 * read it, hands it to FCM. Firebase is started here from values the build read outside the repository
 * (~/.protoflix/push/google-services.json): a build without them has no push, and the check carries on.
 */
object Push {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private const val HANDLE = "push_handle"
    private const val FOR = "push_for"
    private const val DISABLED_AT = "push_disabled_at"
    /** A server that sends no push is asked again a day later: its administrator may have turned it on since. */
    private const val RETRY_DISABLED_MS = 24 * 60 * 60 * 1000L

    val enabled get() = BuildConfig.FCM_APP_ID.isNotEmpty() && BuildConfig.PUSH_RELAY.isNotEmpty()

    /** Starts Firebase, without its automatic set-up (no google-services resources in this app). */
    fun init(context: Context) {
        if (!enabled || FirebaseApp.getApps(context).isNotEmpty()) return
        FirebaseApp.initializeApp(
            context,
            FirebaseOptions.Builder()
                .setApplicationId(BuildConfig.FCM_APP_ID)
                .setApiKey(BuildConfig.FCM_API_KEY)
                .setProjectId(BuildConfig.FCM_PROJECT_ID)
                .setGcmSenderId(BuildConfig.FCM_SENDER_ID)
                .build(),
        )
    }

    /** Whether the server pushes to this phone: registered, and the server did not say its push is off. */
    fun active(context: Context): Boolean = enabled && prefs(context).getString(HANDLE, null) != null && !prefs(context).contains(DISABLED_AT)

    /** Signed in: makes sure the server knows where to push, once per account, server and FCM token. */
    fun ensure(context: Context) {
        if (!enabled) return
        init(context)
        FirebaseMessaging.getInstance().isAutoInitEnabled = true
        FirebaseMessaging.getInstance().token.addOnSuccessListener { token -> scope.launch { runCatching { register(context, token) } } }
    }

    /** Asks the relay for a handle to [fcmToken] and gives it to the server, with the phone's key. */
    suspend fun register(context: Context, fcmToken: String) {
        val app = context.applicationContext as MobileApp
        val settings = app.platform.settings
        val server = settings["server"] ?: return
        val token = settings["token"] ?: return
        val prefs = prefs(context)
        // Another relay (a new build, a test one) knows none of the old handles: it counts as a new registration.
        val who = listOf(BuildConfig.PUSH_RELAY, server, token, fcmToken).joinToString("\n").hashCode().toString()
        if (prefs.getString(FOR, null) == who) {
            val disabled = prefs.getLong(DISABLED_AT, 0)
            if (disabled == 0L || System.currentTimeMillis() - disabled < RETRY_DISABLED_MS) return
        }
        val handle = handleFor(app, fcmToken)
        // A key drawn on the phone for this registration alone (this server, this account, this relay), kept sealed
        // with the other secrets: a server the phone left cannot read what the next one sends. Never given back.
        val key = Base64.encodeToString(ByteArray(32).also { SecureRandom().nextBytes(it) }, Base64.NO_WRAP)
        settings[KEY] = key
        val api = Api(server, { token }, { app.session.deviceSecret(server) }, OkHttpTransport(app.http), "android-mobile")
        val edit = prefs.edit().putString(HANDLE, handle).putString(FOR, who)
        try {
            api.registerPush(handle, key)
            edit.remove(DISABLED_AT)
        } catch (e: ApiError) {
            if (e.code != "push_disabled") throw e
            edit.putLong(DISABLED_AT, System.currentTimeMillis())
        }
        edit.apply()
        // Pushed now, or not: the check goes to the matching pace.
        NotificationCheck.schedule(context)
    }

    private fun handleFor(app: MobileApp, fcmToken: String): String {
        val body = JSONObject().put("platform", "fcm").put("token", fcmToken).toString().toRequestBody("application/json".toMediaType())
        app.http.newCall(Request.Builder().url(BuildConfig.PUSH_RELAY.trimEnd('/') + "/v1/handles").post(body).build()).execute().use { r ->
            check(r.isSuccessful) { "relay: ${r.code}" }
            return JSONObject(r.body.string()).getString("handle")
        }
    }

    /** Signed out: the phone forgets its registration and its key; what is still pushed to it can no longer be read. */
    fun forget(context: Context) {
        prefs(context).edit().remove(HANDLE).remove(FOR).remove(DISABLED_AT).apply()
        (context.applicationContext as MobileApp).platform.settings[KEY] = null
    }

    /**
     * A pushed notification: opened with the phone's key (the handle authenticates it), then shown as the check does.
     * Only while someone is signed in, and only a recent one: a message replayed days later is dropped.
     */
    fun receive(context: Context, payload: String) {
        val app = context.applicationContext as MobileApp
        if (app.platform.settings["token"] == null) return
        val key = app.platform.settings[KEY]?.let { Base64.decode(it, Base64.NO_WRAP) } ?: return
        val handle = prefs(context).getString(HANDLE, null) ?: return
        val sealed = Base64.decode(payload, Base64.NO_WRAP)
        if (sealed.size <= NONCE + TAG_BYTES) return
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, SecretKeySpec(key, "AES"), GCMParameterSpec(TAG_BYTES * 8, sealed, 0, NONCE))
        cipher.updateAAD(handle.toByteArray())
        val plain = runCatching { cipher.doFinal(sealed, NONCE, sealed.size - NONCE) }.getOrNull() ?: return
        val n = runCatching { json.decodeFromString(Notification.serializer(), plain.decodeToString()) }.getOrNull() ?: return
        val at = runCatching { java.time.Instant.parse(n.at).toEpochMilli() }.getOrNull() ?: return
        if (System.currentTimeMillis() - at > MAX_AGE_MS) return
        NotificationCheck.present(context, n)
    }

    private fun prefs(context: Context) = context.getSharedPreferences("protoflix", Context.MODE_PRIVATE)

    /** The phone's push key, a secret of [SealedSettings]. */
    const val KEY = "push_key"
    /** The relay keeps a message a day at most: older than two, it is a replay. */
    private const val MAX_AGE_MS = 2 * 24 * 60 * 60 * 1000L
    private const val NONCE = 12
    private const val TAG_BYTES = 16
    private val json = Json { ignoreUnknownKeys = true }
}

/** FCM's way in: a new token is registered again, a message is opened and shown. */
class PushService : FirebaseMessagingService() {
    override fun onNewToken(token: String) {
        Push.init(this)
        CoroutineScope(Dispatchers.IO).launch { runCatching { Push.register(this@PushService, token) } }
    }

    override fun onMessageReceived(message: RemoteMessage) {
        message.data["p"]?.let { runCatching { Push.receive(this, it) } }
    }
}
