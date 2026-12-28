package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement

/* The API's shapes (api/openapi.yaml); only what this client reads. Unknown fields are ignored. */

@Serializable
data class ServerInfo(
    val name: String = "",
    val api_version: String? = null,
    val version: String? = null,
    val setup_required: Boolean = false,
    val default_locale: String? = null,
    /** The installation's key, `ed25519:` and base64, its short form as mDNS announces it, and the proof of a nonce (audit V1, 6.6). */
    val key: String? = null,
    val fingerprint: String? = null,
    val proof: String? = null,
    /** The signed successions that led to [key], oldest first, absent while it never changed (ADR 0066). */
    val key_history: List<KeySuccession>? = null,
)

/** The way home through the boxes (ADR 0067): on when the server's meeting point is, and its `host:port` in UDP. */
@Serializable
data class AwayInfo(val on: Boolean = false, val meet: String? = null)

/**
 * One act of the installation key's succession (ADR 0066): [from] signed [to] as its successor. [sig] is the Ed25519
 * signature by [from] of `protoflix-key-succession-v1\n` ‖ from (32 bytes) ‖ to (32 bytes) ‖ [at] (8 bytes, big-endian).
 */
@Serializable
data class KeySuccession(
    val from: String = "",
    val to: String = "",
    /** When the key changed, in Unix seconds: information only, the chain does not depend on any clock. */
    val at: Long = 0,
    val sig: String = "",
)

@Serializable
data class Account(
    val id: String,
    val email: String? = null,
    val display_name: String = "",
    val color: String? = null,
    val role: String = "adult",
    val locale: String? = null,
    val policy: AccountPolicy? = null,
    /** An administrator signed in by quick code: administering asks for the password again (POST /auth/confirm-password). */
    val admin_password_required: Boolean = false,
    /** A quick code is set for this account on this device. */
    val has_quick_code: Boolean = false,
) {
    val isAdmin: Boolean get() = role == "admin"

    /** May add what all accounts then see: subtitles found online, downloads. */
    val mayFetch: Boolean get() = role == "admin" || policy?.downloads_allowed == true

    /** May keep titles on this device, to watch without a network (offline_allowed). */
    val mayKeep: Boolean get() = role == "admin" || policy?.offline_allowed == true
}

@Serializable
data class AccountPolicy(val downloads_allowed: Boolean = false, val offline_allowed: Boolean = false, val quick_code_allowed: Boolean = false)

@Serializable
data class QuickCodeRequest(val code: String)

@Serializable
data class MeUpdate(val locale: String? = null, val display_name: String? = null, val color: String? = null)

@Serializable
data class PasswordChange(val current_password: String, val new_password: String)

@Serializable
data class PairingCode(val code: String)

@Serializable
data class PairingDone(val device_name: String = "")

/** A subtitle file the server's subtitle module found; nothing is fetched until one is chosen. */
@Serializable
data class SubtitleResult(
    val id: String,
    val language: String = "",
    val release: String = "",
    val downloads: Int = 0,
    val hearing_impaired: Boolean = false,
    val hash_match: Boolean = false,
    val machine_made: Boolean = false,
    /** Already kept for this file: fetching it again would only be refused. */
    val saved: Boolean = false,
)

/** What the subtitle service still allows today, when it says. */
@Serializable
data class SubtitleQuota(val remaining: Int? = null, val reset_at: String? = null)

@Serializable
data class SubtitleSearch(val results: List<SubtitleResult> = emptyList(), val credit: String? = null, val quota: SubtitleQuota? = null)

@Serializable
data class SubtitleSearchRequest(val version_id: String? = null, val languages: List<String>)

@Serializable
data class SubtitleAddRequest(val version_id: String? = null, val result_id: String, val language: String, val hearing_impaired: Boolean = false)

@Serializable
data class DeviceInfo(val name: String, val client: String, val client_version: String? = null)

@Serializable
data class LoginRequest(val email: String, val password: String, val device: DeviceInfo, val session_mode: String = "token")

@Serializable
data class SecondFactorRequest(val challenge: String, val code: String, val session_mode: String = "token")

@Serializable
data class PairingRequest(val device: DeviceInfo)

@Serializable
/** public_url: the address a phone opens from anywhere, when the server's admin gave one (absent: the device's own). */
data class PairingStart(val code: String = "", val poll_token: String = "", val expires_at: String? = null, val interval_ms: Long = 3000, val public_url: String? = null)

@Serializable
data class PairingPoll(val poll_token: String)

@Serializable
data class SignInLinkRedeem(val token: String, val device: DeviceInfo)

@Serializable
data class LoginResponse(val account: Account, val token: String, val device_secret: String? = null, val expires_at: String? = null)

@Serializable
data class DeviceAccount(
    val account_id: String,
    val display_name: String = "",
    val color: String? = null,
    val role: String = "adult",
    val unlock_methods: List<String> = emptyList(),
    val locked: Boolean = false,
)

@Serializable
data class UnlockRequest(val method: String, val secret: String, val session_mode: String = "token")

@Serializable
data class Art(val kind: String, val url: String, val width: Int? = null, val height: Int? = null, val dominant_color: String? = null)

@Serializable
data class Progress(val position_ms: Long = 0, val completed: Boolean = false)

@Serializable
data class Item(
    val id: String,
    val kind: String,
    val title: String = "",
    val year: Int? = null,
    val index_number: Int? = null,
    /** A season or an episode nothing named: [title] is the server's stand-in ("Saison 2", "Épisode 3"); say it in the app's language. */
    val untitled: Boolean = false,
    val genres: List<String> = emptyList(),
    val duration_ms: Long? = null,
    val child_count: Int? = null,
    val badges: List<String> = emptyList(),
    val artwork: List<Art> = emptyList(),
    val availability: String = "available",
    /** Still downloading (availability "arriving", ADR 0048): how far, and when it can be watched without waiting. */
    val arrival: Arrival? = null,
    val progress: Progress? = null,
    /** A title another ProtoFlix shares through a link (ADR 0050): from whom. */
    val origin: Origin? = null,
) {
    fun art(kind: String): Art? = artwork.firstOrNull { it.kind == kind }
    val backdrop get() = art("backdrop") ?: art("still") ?: art("thumb")
    val poster get() = art("poster")
    val logo get() = art("logo")
}

/** The same work elsewhere (ADR 0050): its id here, and who shares it (null: this server's own). */
@Serializable
data class Also(val id: String, val origin: Origin? = null, val level: String? = null)

/** Where a received title comes from: the link, and what people call that server. [offline]: it does not answer now, its titles show grey. */
@Serializable
data class Origin(val link_id: String = "", val peer_name: String = "", val server: String? = null, val offline: Boolean = false)

@Serializable
data class Page<T>(val items: List<T> = emptyList(), val next_cursor: String? = null, val total: Int? = null)

/** What /search finds: titles, then people by name, sagas by name and genres with their counts (first page only). */
@Serializable
data class SearchResults(
    val items: List<Item> = emptyList(),
    val next_cursor: String? = null,
    val people: List<Person> = emptyList(),
    val sagas: List<Collection> = emptyList(),
    val genres: List<GenreHit> = emptyList(),
)

/** A genre found, with how many films and series of it this account sees; GET /items?kind=…&genre= lists them. */
@Serializable
data class GenreHit(val name: String, val movies: Int = 0, val series: Int = 0)

@Serializable
data class ResumeEntry(
    val item: Item,
    val parent_id: String? = null,
    val parent_title: String? = null,
    val season_number: Int? = null,
    val position_ms: Long = 0,
    val duration_ms: Long = 0,
    val updated_at: String? = null,
    val up_next: Boolean = false,
    /** From the account's private space (ADR 0018): never shown outside the app. */
    val private: Boolean = false,
)

@Serializable
data class Facet(val value: String, val count: Int = 0)

@Serializable
data class Facets(val total: Int = 0, val genres: List<Facet> = emptyList())

/** A recording kept by the box, relayed by the server. */
@Serializable
data class Recording(
    val id: String,
    val title: String = "",
    val subtitle: String? = null,
    val channel: String? = null,
    val start: String? = null,
    val end: String? = null,
    val size: Long = 0,
    val state: String = "",
) {
    /** Finished, or still being made: what there is plays. */
    val playable: Boolean get() = state == "finished" || state == "running" || state == ""
}

@Serializable
data class CollectionRef(val id: String, val name: String = "")

/**
 * Someone credited on titles: GET /people/{id}. The provider's biography, dates (YYYY-MM-DD) and birthplace are ""
 * when unknown; [credits], what they did on each title this account can see.
 */
@Serializable
data class Person(
    val id: String,
    val name: String = "",
    val photo_url: String? = null,
    val biography: String = "",
    val birthday: String = "",
    val deathday: String = "",
    val birthplace: String = "",
    val credits: List<PersonCredit> = emptyList(),
)

/** What a person did on a title: actor, director, writer or creator; the character for an actor. */
@Serializable
data class PersonCredit(val item_id: String, val role: String = "", val character: String? = null)

/**
 * A saga, as GET /collections/{id} gives it: how many titles this account can see in it, and its [parts] at the
 * provider, in order, held here or not (empty while unknown).
 */
@Serializable
data class Collection(
    val id: String,
    val name: String = "",
    val poster_url: String? = null,
    val backdrop_url: String? = null,
    val item_count: Int = 0,
    val parts: List<SagaPart> = emptyList(),
)

/** A title of a saga: [item_id] when it is here and this account can see it; otherwise it is absent. */
@Serializable
data class SagaPart(val title: String = "", val year: Int? = null, val poster_url: String? = null, val item_id: String? = null)

@Serializable
data class Credit(val person_id: String? = null, val name: String = "", val role: String = "", val character: String? = null, val photo_url: String? = null)

@Serializable
data class Track(
    val id: String,
    val kind: String = "",
    val language: String? = null,
    val label: String? = null,
    val codec: String? = null,
    val profile: String? = null,
    val width: Int? = null,
    val height: Int? = null,
    val frame_rate: String? = null,
    val bit_depth: Int? = null,
    val hdr_format: String? = null,
    val dv_profile: Int? = null,
    val channels: Int? = null,
    val channel_layout: String? = null,
    val subtitle_format: String? = null,
    val external: Boolean = false,
    val forced: Boolean = false,
    val hearing_impaired: Boolean = false,
    val default: Boolean = false,
    /** Fetched by a module and kept by the server, outside the library. */
    val saved: Boolean = false,
    /** Made by a model (ADR 0069). */
    val translated: Boolean = false,
)

@Serializable
data class Chapter(val start_ms: Long = 0, val end_ms: Long = 0, val title: String? = null)

@Serializable
data class Marker(val kind: String, val start_ms: Long, val end_ms: Long)

@Serializable
data class Previews(
    val interval_ms: Long,
    val tile_width: Int,
    val tile_height: Int,
    val columns: Int,
    val rows: Int,
    val frames: Int = 0,
    val sheets: List<String> = emptyList(),
)

@Serializable
data class Technical(val container: String? = null, val size_bytes: Long? = null, val duration_ms: Long? = null, val bitrate_bps: Long? = null)

@Serializable
data class Version(
    val id: String,
    val label: String? = null,
    val badges: List<String> = emptyList(),
    val availability: String = "available",
    val arrival: Arrival? = null,
    val technical: Technical? = null,
    val video: List<Track> = emptyList(),
    val audio: List<Track> = emptyList(),
    val subtitles: List<Track> = emptyList(),
    val chapters: List<Chapter> = emptyList(),
    val markers: List<Marker> = emptyList(),
    val previews: Previews? = null,
)

@Serializable
data class Edition(val id: String, val label: String? = null, val versions: List<Version> = emptyList())

/** Sorted by the server, the viewer's languages first. A file kept with the film has a [stream_url], else it is a YouTube video. */
@Serializable
data class Trailer(val id: String = "", val source: String = "", val name: String = "", val youtube_key: String? = null, val stream_url: String? = null)

@Serializable
data class Detail(
    val id: String,
    val kind: String,
    val title: String = "",
    val year: Int? = null,
    val index_number: Int? = null,
    /** A season or an episode nothing named: [title] is the server's stand-in ("Saison 2", "Épisode 3"); say it in the app's language. */
    val untitled: Boolean = false,
    val genres: List<String> = emptyList(),
    val duration_ms: Long? = null,
    val child_count: Int? = null,
    val badges: List<String> = emptyList(),
    val artwork: List<Art> = emptyList(),
    val availability: String = "available",
    /** Still downloading (availability "arriving", ADR 0048): how far, and when it can be watched without waiting. */
    val arrival: Arrival? = null,
    val progress: Progress? = null,
    val synopsis: String? = null,
    val original_title: String? = null,
    val age_rating: String? = null,
    val next_episode_id: String? = null,
    val trailers: List<Trailer> = emptyList(),
    val credits: List<Credit> = emptyList(),
    val collection: CollectionRef? = null,
    val editions: List<Edition> = emptyList(),
    /** Shared by another ProtoFlix through a link (ADR 0050). */
    val origin: Origin? = null,
    /** The same work elsewhere: on this server (origin null) or a linked one. */
    val also: List<Also> = emptyList(),
) {
    val version: Version? get() = editions.firstOrNull()?.versions?.firstOrNull()
    fun art(kind: String): Art? = artwork.firstOrNull { it.kind == kind }
    val backdrop get() = art("backdrop") ?: art("still") ?: art("thumb")
    val logo get() = art("logo")
}

@Serializable
data class Preferences(
    val audio_languages: List<String> = emptyList(),
    val subtitle_languages: List<String> = emptyList(),
    val subtitle_mode: String = "forced_only",
    val max_quality_local: String = "original",
    /**
     * Dialogues 3 dB louder when the server brings 5.1 or 7.1 sound down to stereo. Null: not sent, so the server keeps
     * it (a client that does not know it never clears it).
     */
    val voice_boost: Boolean? = null,
    /**
     * Styled subtitles (ASS/SSA) that come with their fonts drawn into the picture by the server; false: sent as plain
     * text. Null: not sent, so the server keeps it (true until the account turns it off).
     */
    val burn_styled_subtitles: Boolean? = null,
)

/* Playback */

@Serializable
data class VideoCap(
    val codec: String,
    val max_width: Int? = null,
    val max_height: Int? = null,
    val bit_depths: List<Int>? = null,
    val hdr: List<String>? = null,
)

@Serializable
data class AudioCap(val codec: String, val max_channels: Int? = null)

@Serializable
data class Capabilities(
    val profile: String,
    val containers: List<String> = emptyList(),
    val video: List<VideoCap> = emptyList(),
    val audio: List<AudioCap> = emptyList(),
    /** Subtitle formats the app draws itself: a picture one listed here can stay in a file sent as it is. */
    val subtitles: List<String> = emptyList(),
    val max_bitrate_bps: Long = 0,
)

@Serializable
data class SessionRequest(
    val item_id: String,
    val version_id: String? = null,
    val start_position_ms: Long = 0,
    val audio_track_id: String? = null,
    val subtitle_track_id: String? = null,
    val quality: String = "auto",
    val capabilities: Capabilities,
    /** The session this device still plays, that this one is prepared to follow (the next episode, during the credits). */
    val follows: String? = null,
)

@Serializable
data class SubtitleDelivery(
    val track_id: String,
    val url: String,
    val external: Boolean = false,
    val language: String? = null,
    val title: String? = null,
    val default: Boolean = false,
    val forced: Boolean = false,
    val hearing_impaired: Boolean = false,
)

@Serializable
data class Delivery(
    val protocol: String = "",
    val url: String = "",
    val subtitles: List<SubtitleDelivery> = emptyList(),
)

@Serializable
data class PlanReason(val code: String, val track: String? = null, val params: JsonElement? = null)

@Serializable
data class Selected(val version_id: String? = null, val audio_track_id: String? = null, val subtitle_track_id: String? = null, val subtitle_delivery: String? = null)

@Serializable
data class PlaybackSession(
    val id: String,
    val state: String = "",
    val mode: String = "direct_play",
    val delivery: Delivery = Delivery(),
    val duration_ms: Long = 0,
    val position_ms: Long = 0,
    val timeline_offset_ms: Long = 0,
    val output_complete: Boolean = true,
    val seek_to_continue: Boolean = false,
    val conversion_speed: Double? = null,
    val software_fallback: Boolean = false,
    val selected: Selected = Selected(),
    val reasons: List<PlanReason> = emptyList(),
    val support: String? = null,
    val client_profile: String? = null,
    val renew_after_ms: Long? = null,
    val adapted: AdaptNote? = null,
    /** What goes out to this player: the whole stream's rate, picture and sound (server ab83206). */
    val output: SessionOutput? = null,
    /** « Jamais de pause » lowered the picture: its size since then. The playlist goes on by itself. */
    val lowered: LoweredSize? = null,
)

/** The picture's size since « Jamais de pause » lowered it. */
@Serializable
data class LoweredSize(val width: Int = 0, val height: Int = 0)

@Serializable
data class SessionOutput(
    val bitrate_bps: Long? = null,
    /** The picture's codec as converted (a conversion's: the one a set that shows nothing must stop declaring). */
    val video_codec: String? = null,
)

@Serializable
data class ProgressReport(
    val position_ms: Long,
    val state: String,
    val seq: Long,
    val client_event_at: String,
    /** What the player measures, for the automatic quality (ADR 0026). */
    val throughput_bps: Long? = null,
    val buffer_ms: Long? = null,
    /** What failed on this device, said once: kept in the session's history for the administrator. */
    val error: ClientError? = null,
)

/** decoder_failed, audio_failed, no_picture or player_error, and what the player said (200 characters at most). */
@Serializable
data class ClientError(
    val code: String,
    val detail: String = "",
    /** The picture's decoder, as it names itself: with no_picture, the server stops sending this device that picture. */
    val decoder: String? = null,
)

/** The server's advice: start again under this limit; 0 means none. */
@Serializable
data class AdaptAdvice(val max_bitrate_bps: Long = 0, val direction: String = "", val reason: String = "")

@Serializable
/**
 * What a heartbeat brings back: an advice in automatic quality; server_behind, the player waits for the conversion;
 * lowered, « Jamais de pause » lowered the picture (said once by the player).
 */
data class ProgressReply(val adapt: AdaptAdvice? = null, val server_behind: Boolean = false, val lowered: LoweredSize? = null)

/** Why a plan has its limit, when it follows an advice. */
@Serializable
data class AdaptNote(val direction: String = "", val reason: String = "", val from_bps: Long = 0, val to_bps: Long = 0)

@Serializable
data class SeekRequest(val position_ms: Long)

/* Live TV */

@Serializable
data class TvProgramme(val id: String = "", val channel_id: String = "", val start: String = "", val end: String = "", val title: String = "", val subtitle: String? = null, val description: String? = null, val image: String? = null)

@Serializable
data class Channel(val id: String, val name: String = "", val number: Int? = null, val logo: String? = null, val source: String? = null, val category: String? = null, val now: TvProgramme? = null, val next: TvProgramme? = null)

@Serializable
data class ChannelWatch(val channel_id: String = "", val playlist: String = "", val quality: String? = null)

@Serializable
data class HistoryEntry(val item: Item, val parent_id: String? = null, val parent_title: String? = null, val season_number: Int? = null, val watched_at: String? = null)

/** The account's own space: present once something was sent to it. */
@Serializable
data class MyLibrary(
    val library_id: String? = null,
    val used_bytes: Long = 0,
    /** 0: the administrator gives this account no space. */
    val quota_bytes: Long = 0,
    /** The announced size of the uploads under way. */
    val reserved_bytes: Long = 0,
)

@Serializable
data class Photo(
    val id: String,
    val name: String = "",
    val width: Int = 0,
    val height: Int = 0,
    /** The camera's clock, without a time zone. */
    val taken_at: String? = null,
    val camera: String? = null,
    val thumbnail_url: String = "",
    val created_at: String = "",
    val size_bytes: Long = 0,
    /** The original file, as it was sent. */
    val url: String = "",
) {
    /** The server's straightened copy, at one of the two widths it makes. */
    fun thumbnail(width: Int): String = thumbnail_url + (if ('?' in thumbnail_url) "&" else "?") + "width=$width"
}

@Serializable
data class PhotoPage(val items: List<Photo> = emptyList(), val total: Int = 0, val next_cursor: String? = null)

/** A version of this app that the server carries in its package. */
@Serializable
data class ClientBuild(val version_code: Long = 0, val version_name: String = "", val size_bytes: Long = 0, val sha256: String = "", val url: String = "")

/**
 * A film or an episode still downloading (ADR 0048): the share of the file already there, the download's rate, and
 * when it can be watched from the start without catching the download up (0: now; -1: unknown, e.g. paused).
 */
@Serializable
data class Arrival(val percent: Int = 0, val rate_bps: Long = 0, val watchable_in_s: Int = -1, val paused: Boolean = false)
