package dev.protoflix.core.api

import dev.protoflix.core.surfaces.ActionResult
import dev.protoflix.core.surfaces.BLOCKS_VERSION
import dev.protoflix.core.surfaces.Blocks
import dev.protoflix.core.surfaces.LivePatches
import dev.protoflix.core.surfaces.SurfaceDoc
import dev.protoflix.core.surfaces.SurfaceList
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.IO
import kotlinx.coroutines.withContext
import kotlinx.serialization.DeserializationStrategy
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * A refusal from the server, with its stable code. Text shown to the viewer comes from that code, never from the server.
 * [correlationId] is the request's id, also in the server's log line (ADR 0053).
 */
class ApiError(
    val status: Int,
    val code: String,
    val retryAfter: Int = 0,
    val correlationId: String = "",
    /** With `second_factor_required` (ADR 0060): what the second step of the sign-in answers to, for 5 minutes. */
    val challenge: String? = null,
    /** With `book_further` (ADR 0073): the place read further on another device. */
    val progress: BookProgress? = null,
) : Exception("$status $code") {
    /**
     * For a server error (5xx): the short reference a viewer gives their admin, who finds the line with it; else null.
     * Not for a full server ([full]): nothing went wrong, there is nothing to look up.
     */
    val reference: String? get() = if (status >= 500 && !full && correlationId.isNotEmpty()) correlationId.take(12) else null

    /** The server has no room for another conversion now (503 `resources_exhausted`): try again later. */
    val full: Boolean get() = code == "resources_exhausted"
}

/** The server could not be reached at all. */
class Unreachable(cause: Throwable) : Exception(cause)

@OptIn(ExperimentalSerializationApi::class)
val Wire = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
    explicitNulls = false
    encodeDefaults = true
}

/**
 * One function per route. [client] names the app to the server where it chooses what to show (`tv`, `mobile`);
 * [http] is the platform's transport.
 */
class Api(
    val baseUrl: String,
    private val token: () -> String?,
    private val deviceSecret: () -> String?,
    private val http: Http,
    private val client: String,
    /**
     * Awaited before a request that may carry the token, the device secret or a password goes to this server: an app
     * that pinned the server's key waits there for its proof (audit V1, 6.6), and throws [Unreachable] without it.
     */
    private val ready: (suspend () -> Unit)? = null,
    /** A title lent to this TV by the person who sent it (ADR 0044): the server plays it as them. */
    internal val pass: String? = null,
) {

    /** The same server and session, playing the title [pass] lends as the person who sent it; itself without one. */
    fun lent(pass: String?): Api = if (pass == null) this else Api(baseUrl, token, deviceSecret, http, client, ready, pass)

    /** Every album the account may hear, newest first; 404 on a server without music. */
    suspend fun albums(cursor: String?, limit: Int = 60, sort: String = "recent"): AlbumPage =
        get("/api/v1/music/albums?sort=$sort&limit=$limit" + (cursor?.let { "&cursor=${esc(it)}" } ?: ""), AlbumPage.serializer())

    /** Every album, page after page: the server gives 200 at most at a time. */
    suspend fun allAlbums(): List<Album> {
        val all = mutableListOf<Album>()
        var cursor: String? = null
        do {
            val page = albums(cursor, limit = 200)
            all += page.items
            cursor = page.next_cursor
        } while (cursor != null && page.items.isNotEmpty())
        return all
    }

    suspend fun album(id: String): Album = get("/api/v1/music/albums/${esc(id)}", Album.serializer())

    /** The account's playlists, last changed first. */
    suspend fun playlists(): List<Playlist> = get("/api/v1/music/playlists", PlaylistList.serializer()).items

    suspend fun playlist(id: String): Playlist = get("/api/v1/music/playlists/${esc(id)}", Playlist.serializer())

    /** The artists the account may hear, by name, a page at a time. */
    suspend fun artists(cursor: String?, limit: Int = 60): ArtistPage =
        get("/api/v1/music/artists?limit=$limit" + (cursor?.let { "&cursor=${esc(it)}" } ?: ""), ArtistPage.serializer())

    /** An artist and their albums, the latest first. */
    suspend fun artist(id: String): MusicArtist = get("/api/v1/music/artists/${esc(id)}", MusicArtist.serializer())

    /** Artists, albums and tracks by name; 404 on a server without music. */
    suspend fun musicSearch(q: String): MusicSearch = get("/api/v1/music/search?q=${esc(q)}&limit=20", MusicSearch.serializer())

    /** What this account listened to last. */
    suspend fun recentAlbums(): List<Album> = get("/api/v1/music/recent?limit=20", AlbumPage.serializer()).items

    /** The account's own space; no library before its first upload. */
    suspend fun myLibrary(): MyLibrary = get("/api/v1/me/library", MyLibrary.serializer())

    /** The account's photos, newest first. */
    suspend fun photos(cursor: String?, limit: Int = 120): PhotoPage =
        get("/api/v1/me/library/photos?limit=$limit" + (cursor?.let { "&cursor=${esc(it)}" } ?: ""), PhotoPage.serializer())

    /** The app version the server carries; ApiError 404 when it carries none. */
    suspend fun androidTvBuild(): ClientBuild = get("/api/v1/clients/android-tv", ClientBuild.serializer())

    /** The phone app's version the server carries; ApiError 404 when it carries none (ADR 0033, step 9). */
    suspend fun androidMobileBuild(): ClientBuild = get("/api/v1/clients/android-mobile", ClientBuild.serializer())

    /** A file of the server's, handed to [write] as it comes, saying how far it got. */
    suspend fun download(path: String, write: (ByteArray, Int) -> Unit, progress: (Long) -> Unit) {
        open("GET", path, auth = true).use {
            if (it.status !in 200..299) throw ApiError(it.status, "http_${it.status}", 0)
            val buffer = ByteArray(1 shl 16)
            var done = 0L
            var told = 0L
            while (true) {
                val n = it.read(buffer)
                if (n < 0) break
                write(buffer, n)
                done += n
                // The screen hears of it every half megabyte, not at every read.
                if (done - told >= PROGRESS_STEP) {
                    told = done
                    withContext(Dispatchers.Main) { progress(done) }
                }
            }
            withContext(Dispatchers.Main) { progress(done) }
        }
    }

    private companion object {
        const val PROGRESS_STEP = 512L * 1024
    }

    /** A file of the server's read as it comes, off the main thread: [read] hears each read's size, false stops it. */
    suspend fun stream(path: String, read: (Int) -> Boolean) = withContext(Dispatchers.IO) {
        open("GET", path, auth = true).use {
            if (it.status !in 200..299) throw ApiError(it.status, "http_${it.status}", 0)
            val buffer = ByteArray(1 shl 16)
            while (true) {
                val n = it.read(buffer)
                if (n < 0 || !read(n)) break
            }
        }
    }

    /** Root-relative addresses from the server, made absolute. */
    /** The bytes at [url] (a media address, which carries its own token), or null when refused or unreachable. */
    suspend fun fetchBytes(url: String): ByteArray? = try {
        http.open(HttpRequest("GET", absolute(url))).use { if (it.status in 200..299) it.readBytes() else null }
    } catch (e: kotlinx.coroutines.CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    fun absolute(path: String): String =
        if (path.startsWith("http://") || path.startsWith("https://")) path else baseUrl.trimEnd('/') + path

    private suspend fun open(
        method: String,
        path: String,
        body: String? = null,
        auth: Boolean,
        device: Boolean = false,
        etag: String? = null,
        extra: Map<String, String> = emptyMap(),
        bytes: ByteArray? = null,
    ): HttpResponse {
        val url = absolute(path)
        // The token and the device's secret go to this server alone: an absolute address it hands over (an update, an
        // image) that points elsewhere is asked for without them.
        val own = originOf(url) != null && originOf(url) == originOf(baseUrl)
        if (own && (auth || device)) ready?.invoke()
        val bearer = if (auth && own) token() else null
        val headers = buildMap {
            bearer?.let { put("Authorization", "Bearer $it") }
            // Without a Bearer token (login, unlock), the server's CSRF guard asks for the request's own origin.
            if (auth && own && bearer == null) put("Origin", originOf(baseUrl) ?: baseUrl)
            if (device && own) deviceSecret()?.let { put("X-Device-Secret", it) }
            if (auth && own) pass?.let { put("X-Cast-Pass", it) }
            put("Accept", "application/json")
            if (body != null || (method != "GET" && method != "DELETE")) put("Content-Type", "application/json")
            etag?.let { put("If-None-Match", it) }
            putAll(extra)
        }
        return http.open(HttpRequest(method, url, headers, bytes ?: body?.encodeToByteArray()))
    }

    internal suspend fun <T> call(
        method: String,
        path: String,
        body: String? = null,
        reader: DeserializationStrategy<T>?,
        device: Boolean = false,
        extra: Map<String, String> = emptyMap(),
    ): T? = open(method, path, body, auth = true, device = device, extra = extra).use {
        val text = it.readText()
        if (it.status !in 200..299) throw refusal(it, text)
        if (reader == null || text.isEmpty()) null else Wire.decodeFromString(reader, text)
    }

    /** A request whose body and answer are not JSON: a piece of a file sent, or asked for. Refused ones thrown as [ApiError]. */
    internal suspend fun raw(method: String, path: String, extra: Map<String, String> = emptyMap(), bytes: ByteArray? = null): HttpResponse {
        val r = open(method, path, auth = true, extra = extra, bytes = bytes)
        if (r.status !in 200..299) {
            val text = r.use { it.readText() }
            throw refusal(r, text)
        }
        return r
    }

    private fun refusal(it: HttpResponse, text: String): ApiError {
        val body = runCatching { Wire.parseToJsonElement(text).jsonObject }.getOrNull()
        val code = runCatching { body?.get("code")?.jsonPrimitive?.content }.getOrNull()
        val ref = runCatching { body?.get("correlation_id")?.jsonPrimitive?.content }.getOrNull() ?: it.header("X-Request-ID")
        val challenge = runCatching { body?.get("challenge")?.jsonPrimitive?.content }.getOrNull()
        val progress = runCatching { body?.get("progress")?.let { p -> Wire.decodeFromJsonElement(BookProgress.serializer(), p) } }.getOrNull()
        return ApiError(it.status, code ?: "http_${it.status}", it.header("Retry-After")?.toIntOrNull() ?: 0, ref.orEmpty(), challenge, progress)
    }

    internal suspend fun <T> get(path: String, r: DeserializationStrategy<T>, device: Boolean = false): T =
        call("GET", path, null, r, device)!!

    internal fun esc(s: String) = formEncode(s)

    /** A response read as it comes (the event stream), refused ones thrown as [ApiError]. */
    internal suspend fun stream(path: String, extra: Map<String, String>): HttpResponse {
        val r = open("GET", path, auth = true, extra = extra + ("Accept" to "text/event-stream"))
        if (r.status !in 200..299) {
            val text = r.use { it.readText() }
            throw refusal(r, text)
        }
        return r
    }

    /** A file the server sends (the account's archive), read as it comes; refused ones thrown as [ApiError]. */
    internal suspend fun download(path: String): HttpResponse {
        val r = open("GET", path, auth = true, extra = mapOf("Accept" to "*/*"))
        if (r.status !in 200..299) {
            val text = r.use { it.readText() }
            throw refusal(r, text)
        }
        return r
    }

    /* Server and account */

    /** Public. With a [nonce] (base64url), the server signs it with its key: ServerIdentity.check (audit V1, 6.6). */
    suspend fun serverInfo(nonce: String? = null) =
        get("/api/v1/server/info" + (nonce?.let { "?nonce=${esc(it)}" } ?: ""), ServerInfo.serializer())
    suspend fun me() = get("/api/v1/me", Account.serializer())

    /** Whether this device can come home through the boxes, and by which meeting point (ADR 0067). 404 on a server of before. */
    suspend fun away() = get("/api/v1/away", AwayInfo.serializer())

    suspend fun login(email: String, password: String, device: DeviceInfo): LoginResponse =
        call("POST", "/api/v1/auth/login", Wire.encodeToString(LoginRequest.serializer(), LoginRequest(email, password, device)), LoginResponse.serializer(), device = true)!!

    suspend fun deviceAccounts(): List<DeviceAccount> =
        get("/api/v1/devices/current/accounts", ListSerializer(DeviceAccount.serializer()), device = true)

    /**
     * The second step of a sign-in by password when the account asks for it (ADR 0060): the 6 digits of its app, or one
     * of its backup codes, against the [challenge] the first step gave. Same device secret, same answer as [login].
     */
    suspend fun secondFactor(challenge: String, code: String): LoginResponse =
        call("POST", "/api/v1/auth/second-factor", Wire.encodeToString(SecondFactorRequest.serializer(), SecondFactorRequest(challenge, code.trim())), LoginResponse.serializer(), device = true)!!

    suspend fun unlock(accountId: String, method: String, secret: String): LoginResponse =
        call("POST", "/api/v1/devices/current/accounts/${esc(accountId)}/unlock", Wire.encodeToString(UnlockRequest.serializer(), UnlockRequest(method, secret)), LoginResponse.serializer(), device = true)!!

    /** Sets this account's quick code on this device: four digits, to come back without the password. */
    suspend fun setQuickCode(code: String) {
        call("PUT", "/api/v1/me/quick-code", Wire.encodeToString(QuickCodeRequest.serializer(), QuickCodeRequest(code)), reader = String.serializer())
    }

    /** The account's language, for what the server writes (fr, en). */
    suspend fun setLocale(locale: String): Account =
        call("PATCH", "/api/v1/me", Wire.encodeToString(MeUpdate.serializer(), MeUpdate(locale)), Account.serializer())!!

    /** The name and colour others see; a null one stays as it is. */
    suspend fun setProfile(displayName: String? = null, color: String? = null): Account =
        call("PATCH", "/api/v1/me", Wire.encodeToString(MeUpdate.serializer(), MeUpdate(display_name = displayName, color = color)), Account.serializer())!!

    /** The account's other devices then sign in again. */
    suspend fun changePassword(current: String, new: String) {
        call("PUT", "/api/v1/me/password", Wire.encodeToString(PasswordChange.serializer(), PasswordChange(current, new)), reader = String.serializer())
    }

    /** Signs in the TV showing [code] with this account; the TV's name comes back. */
    suspend fun approvePairing(code: String): PairingDone =
        call("POST", "/api/v1/me/pairings", Wire.encodeToString(PairingCode.serializer(), PairingCode(code)), PairingDone.serializer())!!

    suspend fun startPairing(device: DeviceInfo): PairingStart =
        call("POST", "/api/v1/auth/pairings", Wire.encodeToString(PairingRequest.serializer(), PairingRequest(device)), PairingStart.serializer())!!

    /** The session once someone has entered the code; null while it waits. */
    suspend fun pollPairing(pollToken: String): LoginResponse? =
        call("POST", "/api/v1/auth/pairings/poll", Wire.encodeToString(PairingPoll.serializer(), PairingPoll(pollToken)), LoginResponse.serializer(), device = true)

    /** Trades the token of a QR code shown on the web (a signed-in account's) for this device's session. */
    suspend fun redeemSignInLink(token: String, device: DeviceInfo): LoginResponse =
        call("POST", "/api/v1/auth/sign-in-links/redeem", Wire.encodeToString(SignInLinkRedeem.serializer(), SignInLinkRedeem(token, device)), LoginResponse.serializer(), device = true)!!

    suspend fun logout() { call("POST", "/api/v1/auth/logout", null, reader = String.serializer()) }

    suspend fun preferences() = get("/api/v1/me/preferences", Preferences.serializer())

    /** Replaces the account's preferences: send what was read, changed. */
    suspend fun savePreferences(p: Preferences) {
        // The reply (the preferences as kept) is not read: decoding its object as text would throw.
        call<Unit>("PUT", "/api/v1/me/preferences", Wire.encodeToString(Preferences.serializer(), p), reader = null)
    }

    /** The surfaces of the modules this account may see on the TV (ADR 0030); 404 on a server older than them. */
    suspend fun surfaces(): SurfaceList = get("/api/v1/surfaces?client=$client&blocks=$BLOCKS_VERSION", SurfaceList.serializer())

    /**
     * One surface's blocks, with its parameters and the context of where it shows. With the last [etag], an unchanged
     * surface answers 304 and costs nothing: the result is then null.
     */
    suspend fun surface(module: String, name: String, query: Map<String, String>, etag: String?): Pair<SurfaceDoc, String?>? =
        open("GET", "/api/v1/surfaces/${esc(module)}/${esc(name)}?${surfaceQuery(query)}", auth = true, etag = etag).use {
            if (it.status == 304) return null
            val text = it.readText()
            if (it.status !in 200..299) throw refusal(it, text)
            Blocks.doc(Wire.parseToJsonElement(text).jsonObject) to it.header("ETag")
        }

    /** What changed in a page's live parts since [etag]; null when nothing did (304). */
    suspend fun surfaceLive(module: String, name: String, query: Map<String, String>, etag: String?): Pair<LivePatches, String?>? =
        open("GET", "/api/v1/surfaces/${esc(module)}/${esc(name)}/live?${surfaceQuery(query)}", auth = true, etag = etag).use {
            if (it.status == 304) return null
            val text = it.readText()
            if (it.status !in 200..299) throw ApiError(it.status, "http_${it.status}", it.header("Retry-After")?.toIntOrNull() ?: 0)
            Wire.decodeFromString(LivePatches.serializer(), text) to it.header("ETag")
        }

    private fun surfaceQuery(query: Map<String, String>) = buildString {
        append("client=").append(client).append("&blocks=").append(BLOCKS_VERSION)
        for ((k, v) in query) append('&').append(esc(k)).append('=').append(esc(v))
    }

    /** A module's action, through the server, which checks the account's rights before the module hears of it. */
    suspend fun surfaceAction(module: String, name: String, action: String, body: JsonObject): ActionResult? =
        call("POST", "/api/v1/surfaces/${esc(module)}/${esc(name)}/actions/${esc(action)}?client=$client&blocks=$BLOCKS_VERSION", body.toString(), JsonObject.serializer())?.let { Blocks.result(it) }

    /** The server's active modules, for what the app shows (ADR 0022); 404 on a server older than them. */
    /** The screen saver's scene for this account (ADR 0043); 404 `module_disabled` when its module is off. */
    suspend fun screensaverScene(): dev.protoflix.core.screensaver.Scene =
        get("/api/v1/screensaver/scene?client=$client", dev.protoflix.core.screensaver.Scene.serializer())

    suspend fun modules(): List<String> = get("/api/v1/modules", ListSerializer(String.serializer()))

    /* Catalogue */

    suspend fun items(
        kind: String? = null, genre: String? = null, quality: String? = null,
        sort: String? = null, cursor: String? = null, limit: Int = 40,
        person: String? = null, collection: String? = null, library: String? = null,
    ): Page<Item> {
        val q = buildList {
            kind?.let { add("kind=${esc(it)}") }
            genre?.let { add("genre=${esc(it)}") }
            quality?.let { add("quality=${esc(it)}") }
            sort?.let { add("sort=${esc(it)}") }
            cursor?.let { add("cursor=${esc(it)}") }
            person?.let { add("person_id=${esc(it)}") }
            collection?.let { add("collection_id=${esc(it)}") }
            library?.let { add("library_id=${esc(it)}") }
            add("limit=$limit")
        }.joinToString("&")
        return get("/api/v1/items?$q", Page.serializer(Item.serializer()))
    }

    suspend fun facets(kind: String) = get("/api/v1/items/facets?kind=${esc(kind)}", Facets.serializer())
    suspend fun detail(id: String) = get("/api/v1/items/${esc(id)}", Detail.serializer())

    /** Someone credited (cast, crew); what they are credited on comes from [items] with `person`. */
    suspend fun person(id: String) = get("/api/v1/people/${esc(id)}", Person.serializer())

    /** A saga; its titles come from [items] with `collection`. */
    suspend fun collection(id: String) = get("/api/v1/collections/${esc(id)}", Collection.serializer())
    suspend fun children(id: String) = get("/api/v1/items/${esc(id)}/children", Page.serializer(Item.serializer()))
    /** Titles, and on the first page the people, sagas and genres found (each absent when none). */
    suspend fun search(q: String, limit: Int = 40) = get("/api/v1/search?q=${esc(q)}&limit=$limit", SearchResults.serializer())

    suspend fun resume(limit: Int = 20): List<ResumeEntry> =
        get("/api/v1/me/continue?limit=$limit", ListSerializer(ResumeEntry.serializer()))

    suspend fun myList() = get("/api/v1/me/list", Page.serializer(Item.serializer()))
    suspend fun addToList(id: String) { call("PUT", "/api/v1/me/list/${esc(id)}", null, reader = String.serializer()) }
    suspend fun removeFromList(id: String) { call("DELETE", "/api/v1/me/list/${esc(id)}", null, reader = String.serializer()) }
    suspend fun history(cursor: String? = null) =
        get("/api/v1/me/history" + (cursor?.let { "?cursor=${esc(it)}" } ?: ""), Page.serializer(HistoryEntry.serializer()))

    /** Empties the account's history; each title's position and "watched" mark stay. */
    suspend fun clearHistory() { call("DELETE", "/api/v1/me/history", null, reader = String.serializer()) }

    /* Playback */

    /** Subtitles for this file, by the server's subtitle module: 409 subtitles_unavailable without it. */
    suspend fun searchSubtitles(itemId: String, r: SubtitleSearchRequest): SubtitleSearch =
        call("POST", "/api/v1/items/${esc(itemId)}/subtitles/search", Wire.encodeToString(SubtitleSearchRequest.serializer(), r), SubtitleSearch.serializer())!!

    /** Keeps a result as a track of the file, seen by every account. */
    suspend fun addSubtitle(itemId: String, r: SubtitleAddRequest): Track =
        call("POST", "/api/v1/items/${esc(itemId)}/subtitles", Wire.encodeToString(SubtitleAddRequest.serializer(), r), Track.serializer())!!

    suspend fun startSession(r: SessionRequest): PlaybackSession =
        call("POST", "/api/v1/playback/sessions", Wire.encodeToString(SessionRequest.serializer(), r), PlaybackSession.serializer())!!

    /**
     * What a playback would do, without starting it (the same request as [startSession]). Asked when a title's page
     * opens: the server also wakes its graphics card when the plan uses it, so a film started from there gets its first
     * segment sooner. The reply can be ignored.
     */
    suspend fun planPreview(r: SessionRequest) {
        // The forecast itself is not read: the call is for its side effect, and decoding its object as text would throw.
        call<Unit>("POST", "/api/v1/playback/plan-preview", Wire.encodeToString(SessionRequest.serializer(), r), reader = null)
    }

    suspend fun session(id: String) = get("/api/v1/playback/sessions/${esc(id)}", PlaybackSession.serializer())

    suspend fun seekSession(id: String, positionMs: Long): PlaybackSession =
        call("PATCH", "/api/v1/playback/sessions/${esc(id)}", Wire.encodeToString(SeekRequest.serializer(), SeekRequest(positionMs)), PlaybackSession.serializer())!!

    /** Null most of the time: in automatic quality the server may advise another rate, and it says when the player waits for it. */
    suspend fun reportProgress(id: String, report: ProgressReport): ProgressReply? =
        call("PUT", "/api/v1/playback/sessions/${esc(id)}/progress", Wire.encodeToString(ProgressReport.serializer(), report), reader = ProgressReply.serializer())

    suspend fun endSession(id: String) { call("DELETE", "/api/v1/playback/sessions/${esc(id)}", null, reader = String.serializer()) }

    /** A subtitle file, and whether the server has finished extracting it. */
    suspend fun subtitles(url: String): Pair<String, Boolean> =
        http.open(HttpRequest("GET", absolute(url))).use {
            if (it.status !in 200..299) throw ApiError(it.status, "subtitle_unavailable")
            it.readText() to (it.header("X-Subtitles-Complete") != "false")
        }

    /* Live TV */

    suspend fun guide(from: String, to: String): List<TvProgramme> =
        get("/api/v1/tv/guide?from=${esc(from)}&to=${esc(to)}", ListSerializer(TvProgramme.serializer()))

    /** The box's recordings; 403 when the administrator did not turn them on. */
    suspend fun recordings(): List<Recording> = get("/api/v1/tv/recordings", ListSerializer(Recording.serializer()))

    suspend fun channels(): List<Channel> = get("/api/v1/tv/channels", ListSerializer(Channel.serializer()))

    suspend fun watchChannel(id: String): ChannelWatch =
        call("POST", "/api/v1/tv/channels/${esc(id)}/watch", null, ChannelWatch.serializer())!!
}
