import { codecName as codecLabel } from '../lib/codecs'
import { formatNumber, t, type Dict } from '../i18n'
import { ApiError, shortReference } from '../lib/api'

/*
 * Every refusal the client shows, in one place (frontend.md §3.2): the
 * server's stable codes, said for a person. A code means the same thing
 * everywhere except where a context gives it a sharper sense ("forbidden"
 * on a folder is not "forbidden" on a download). An unknown code never
 * shows the server's raw text (often English, sometimes technical): a
 * generic sentence with the code, so the admin can still look it up.
 *
 * The texts live in i18n/{fr,en}/errors.ts; the codes and their retry sense here.
 */

export type ErrorContext = 'general' | 'accounts' | 'browse' | 'libraries' | 'downloads' | 'playback' | 'modules' | 'catalog'

export type Explained = {
  text: string
  /** Trying again may work (busy server, network); false for a refusal that will not change. */
  retry: boolean
  /** The server's code, shown small next to a generic text. */
  code?: string
  /** A server error's reference (5xx): the admin finds its log line with it. Already in `text`. */
  reference?: string
}

type Msg = string | ((e: ApiError) => string)
type Entry = { text: Msg; retry: boolean }

const minutes = (s: number) => Math.max(1, Math.ceil(s / 60))

/** Meaningful wherever they come from. Built when asked: the texts are those of the language shown. */
function shared(): Record<string, Entry> {
  const m = t.errors.shared
  return {
    network: { text: m.network, retry: true },
    rate_limited: { text: (e) => m.rateLimited(minutes(e.retryAfter)), retry: true },
    unauthenticated: { text: m.unauthenticated, retry: false },
    forbidden: { text: m.forbidden, retry: false },
    not_found: { text: m.notFound, retry: false },
    csrf_rejected: { text: m.csrfRejected, retry: false },
    module_disabled: { text: m.moduleDisabled, retry: false },
    remote_access_denied: { text: m.remoteAccessDenied, retry: false },
    https_required: { text: m.httpsRequired, retry: false },
    last_admin: { text: m.lastAdmin, retry: false },
    resources_exhausted: { text: m.resourcesExhausted, retry: true },
    session_limit_reached: { text: m.sessionLimitReached, retry: false },
    module_unavailable: { text: m.moduleUnavailable, retry: false },
    password_required: { text: m.passwordRequired, retry: false },
    confirmation_required: { text: m.confirmationRequired, retry: false },
    storage_offline: { text: m.storageOffline, retry: true },
    library_read_only: { text: m.libraryReadOnly, retry: false },
    unavailable: { text: m.unavailable, retry: true },
    internal: { text: m.internal, retry: true },
    bad_request: { text: m.badRequest, retry: false },
  }
}

/** Server texts for a field, as the identity service writes them. */
function fieldText(f: string): string | undefined {
  const texts: Record<string, string> = {
    '8 characters at least': t.errors.fields.passwordTooShort,
    'too common or too easy to guess': t.errors.fields.passwordTooCommon,
  }
  return texts[f]
}

function byContext(ctx: ErrorContext): Record<string, Entry> {
  const e = t.errors
  switch (ctx) {
    case 'general':
      return {}
    case 'accounts':
      return {
        invalid_credentials: { text: e.accounts.invalidCredentials, retry: false },
        email_taken: { text: e.accounts.emailTaken, retry: false },
        invitation_expired: { text: e.accounts.invitationExpired, retry: false },
        quick_code_not_allowed: { text: e.accounts.quickCodeNotAllowed, retry: false },
        validation_failed: {
          text: (err) => {
            const f = Object.values(err.fields)[0]
            return (f && fieldText(f)) || e.accounts.invalidField
          },
          retry: false,
        },
      }
    case 'browse':
      return {
        forbidden: { text: e.browse.forbidden, retry: false },
        permission_denied: { text: e.browse.permissionDenied, retry: false },
        not_found: { text: e.browse.notFound, retry: false },
        validation_failed: { text: e.browse.invalidPath, retry: false },
      }
    case 'libraries':
      return {
        validation_failed: { text: e.libraries.invalidSource, retry: false },
        // One code, two cases (library.go): told apart by the server's fixed wording.
        conflict: { text: (err) => (/at least one source/.test(err.message) ? e.libraries.lastSource : e.libraries.nameTaken), retry: false },
      }
    case 'downloads': {
      const d = e.downloads
      return {
        module_disabled: { text: d.moduleDisabled, retry: false },
        forbidden: { text: d.forbidden, retry: false },
        destination_not_allowed: { text: d.destinationNotAllowed, retry: false },
        debrid_route_disabled: { text: d.debridRouteDisabled, retry: false },
        too_many_downloads: { text: d.tooMany, retry: true },
        download_forbidden: { text: d.linkForbidden, retry: false },
        torrents_unavailable: { text: d.torrentsUnavailable, retry: false },
        search_unavailable: { text: d.searchUnavailable, retry: false },
        search_failed: { text: d.searchFailed, retry: true },
        search_result_gone: { text: d.searchResultGone, retry: false },
        // The indexer's reason, said by the module.
        torrent_file_unavailable: { text: (err) => d.torrentFileUnavailable(err.message), retry: true },
        torrent_file_unreadable: { text: d.torrentFileUnreadable, retry: false },
        debrid_not_linked: { text: d.debridNotLinked, retry: false },
        debrid_bad_credentials: { text: d.debridBadCredentials, retry: false },
        debrid_not_premium: { text: d.debridNotPremium, retry: false },
        debrid_token_expired: { text: d.debridTokenExpired, retry: false },
        // Mega-Debrid's own wording, said as such.
        debrid_refused: { text: (err) => (err.message ? d.debridSays(err.message) : d.debridRefused), retry: false },
        debrid_unavailable: { text: d.debridUnavailable, retry: true },
        validation_failed: { text: d.invalidLink, retry: false },
        not_found: { text: d.notFound, retry: false },
      }
    }
    case 'playback': {
      const p = e.playback
      return {
        transcoder_unavailable: { text: p.transcoderUnavailable, retry: false },
        hdr_tonemap_unavailable: { text: p.hdrTonemapUnavailable, retry: false },
        resources_exhausted: { text: p.resourcesExhausted, retry: true },
        analysis_pending: { text: p.analysisPending, retry: true },
        storage_offline: { text: p.storageOffline, retry: true },
        media_unavailable: { text: p.mediaUnavailable, retry: false },
        media_unreadable: { text: p.mediaUnreadable, retry: false },
        no_compatible_plan: { text: p.noCompatiblePlan, retry: false },
        no_compatible_profile: { text: p.noCompatiblePlan, retry: false },
        transcode_failed: { text: p.transcodeFailed, retry: true },
        session_ended: { text: p.sessionEnded, retry: true },
        session_stopped: { text: p.sessionStopped, retry: false },
      }
    }
    case 'catalog':
      return {
        module_disabled: { text: e.catalog.moduleDisabled, retry: false },
        provider_unavailable: { text: e.catalog.providerUnavailable, retry: true },
        validation_failed: { text: e.catalog.rejected, retry: false },
        not_found: { text: e.catalog.notFound, retry: false },
      }
    case 'modules':
      return {
        module_dependency: { text: e.modules.dependency, retry: false },
        validation_failed: { text: e.modules.invalidValue, retry: false },
        module_store_busy: { text: e.modules.busy, retry: true },
        module_capabilities_changed: { text: e.modules.capabilitiesChanged, retry: false },
        module_risk_not_accepted: { text: e.modules.riskNotAccepted, retry: false },
        module_id_taken: { text: e.modules.idTaken, retry: false },
        module_other_source: { text: e.modules.otherSource, retry: false },
        module_downgrade: { text: e.modules.downgrade, retry: false },
        module_no_previous: { text: e.modules.noPrevious, retry: false },
        module_unknown_key: { text: e.modules.unknownKey, retry: false },
        module_refused: { text: (err) => e.modules.refused(err.message), retry: false },
        module_no_platform: { text: e.modules.noPlatform, retry: false },
        module_repository_unreachable: { text: e.modules.unreachable, retry: true },
        module_update_rolled_back: { text: (err) => e.modules.rolledBack(err.message), retry: false },
        module_too_many_sources: { text: e.modules.tooManySources, retry: false },
        module_data_too_large: { text: e.modules.dataTooLarge, retry: false },
      }
  }
}

const textOf = (m: Msg, e: ApiError) => (typeof m === 'function' ? m(e) : m)

/** A refusal, for a person: its text, whether trying again may help, and the code. */
export function describeError(e: unknown, ctx: ErrorContext = 'general'): Explained {
  if (!(e instanceof ApiError)) return { text: t.errors.noAnswer, retry: true }
  const entry = byContext(ctx)[e.code] ?? shared()[e.code]
  const out: Explained = entry
    ? { text: textOf(entry.text, e), retry: entry.retry, code: e.code }
    : // Unknown: never the server's raw text. 5xx may pass, 4xx will not.
      { text: t.errors.refused, retry: e.status >= 500 || e.status === 0, code: e.code }
  // The server's side failed: the reference lets the admin find what happened (Gestion › Serveur › Erreurs récentes).
  // Not a full server (resources_exhausted): nothing went wrong there.
  if (e.status >= 500 && e.correlationId && e.code !== 'resources_exhausted') {
    out.reference = shortReference(e.correlationId)
    out.text = t.errors.withReference(out.text, out.reference)
  }
  return out
}

/** The text alone, for places that show one line. */
export const errorText = (e: unknown, ctx: ErrorContext = 'general') => describeError(e, ctx).text

/* ---------- Folders (FolderReason in the contract) ---------- */

const folderKeys: Record<string, keyof Dict['errors']['folders']> = {
  relative_path: 'relativePath',
  whole_drive: 'wholeDrive',
  system_folder: 'systemFolder',
  data_directory: 'dataDirectory',
  overlaps_source: 'overlapsSource',
  overlaps_request: 'overlapsRequest',
  unavailable: 'unavailable',
  permission_denied: 'permissionDenied',
  io_error: 'ioError',
  invalid_path: 'invalidPath',
}

/** Why the server refuses a folder: by its code, else a generic text; nothing when there is no refusal. */
export function folderReason(code: string | null | undefined, fallback?: string | null): string | undefined {
  if (!code && !fallback) return undefined
  const key = code ? folderKeys[code] : undefined
  return key ? t.errors.folders[key] : t.errors.folders.other
}

/* ---------- Playback plan reasons (PlanReason in the contract) ---------- */

export type PlanReason = { code: string; track?: string; params?: Record<string, unknown>; message?: string }

/** « 1080p » from a height the plan names (« la taille d’image » when absent). */
const heightName = (h: unknown) => (typeof h === 'number' && h > 0 ? `${h}p` : '')

const codecName = (c: unknown) => (typeof c === 'string' ? codecLabel(c, null, t.errors.plan.movText) : '')

const containerNames: Record<string, string> = { matroska: 'MKV', 'matroska,webm': 'MKV', mpegts: 'TS', mov: 'MOV', 'mov,mp4,m4a,3gp,3g2,mj2': 'MP4', mp4: 'MP4', avi: 'AVI', webm: 'WebM' }
const containerName = (c: unknown) => (typeof c === 'string' && c ? (containerNames[c.toLowerCase()] ?? c.toUpperCase()) : '')

/*
 * Why a download failed, from the code the server put on it (ApiDownload.error).
 * Its own `message` is not shown: only Mega-Debrid's words are, said as such.
 */
const downloadFailureKeys: Record<string, Exclude<keyof Dict['errors']['downloadFailures'], 'debridRefused' | 'failed' | 'retrying'>> = {
  link_dead: 'linkDead',
  link_refused: 'linkRefused',
  not_a_file: 'notAFile',
  not_media: 'notMedia',
  too_large: 'tooLarge',
  disk_full: 'diskFull',
  library_read_only: 'libraryReadOnly',
  bad_link: 'badLink',
  bad_payload: 'badPayload',
  compressed_response: 'compressedResponse',
  download_forbidden: 'forbidden',
  torrents_unavailable: 'torrentsUnavailable',
  module_too_old: 'moduleTooOld',
  torrent_bad_magnet: 'torrentUnreadable',
  torrent_file_unreadable: 'torrentUnreadable',
  client_refused: 'clientRefused',
  client_unavailable: 'clientUnavailable',
  client_file_missing: 'clientFileMissing',
  client_file_refused: 'clientFileRefused',
  module_disabled: 'moduleDisabled',
  source_unreadable: 'sourceUnreadable',
  debrid_not_linked: 'debridNotLinked',
  debrid_token_expired: 'debridTokenExpired',
  debrid_not_premium: 'debridNotPremium',
  debrid_host_busy: 'debridHostBusy',
  debrid_no_source: 'debridNoSource',
  download_failed: 'failedAfterRetries',
  upload_waiting: 'uploadWaiting',
}

export function downloadFailure(error: { code: string; message?: string }): string {
  const f = t.errors.downloadFailures
  if (error.code === 'debrid_refused') return error.message ? t.errors.downloads.debridSays(error.message) : f.debridRefused
  const key = downloadFailureKeys[error.code]
  return key ? f[key] : f.failed
}

/** A passing failure (`retrying`): another attempt follows. A function: the text of the language shown. */
export const downloadRetrying = () => t.errors.downloadFailures.retrying

/** Why bitmap subtitles (PGS, VobSub) cannot be burnt into this playback. */
export function burnBlocked(cause: unknown): string {
  const b = t.errors.burn
  switch (cause) {
    case 'no_encoder':
      return b.noEncoder
    case 'hdr_video':
      return b.hdrVideo
    case 'no_video':
      return b.noVideo
    default:
      return b.other
  }
}

/**
 * Why the server's plan touches a track. "self": the viewer's own browser
 * (player, title page); "device": someone else's, seen by the admin.
 */
export function planReason(r: PlanReason, who: 'self' | 'device' = 'self'): string {
  const p = r.params ?? {}
  const m = t.errors.plan
  const it = who === 'self' ? m.self : m.device
  switch (r.code) {
    case 'video_codec_unsupported':
      return m.videoCodec(it, codecName(p.codec))
    case 'video_profile_unsupported':
      return m.videoProfile(who === 'self', p.bit_depth ? String(p.bit_depth) : '')
    case 'video_resolution_exceeds_limit':
      return m.resolution
    case 'hdr_unsupported':
      return m.hdrUnsupported(it)
    case 'hdr_tone_mapped':
      return m.hdrToneMapped(it)
    case 'hdr_tonemap_unavailable':
      return m.hdrTonemapUnavailable
    case 'video_interlaced':
      return m.interlaced
    case 'video_refused_by_device':
      return m.refusedByDevice
    case 'user_policy_limit':
      return m.userPolicy
    case 'user_requested_quality':
      return m.requestedQuality(heightName(p.max_height))
    case 'output_limited_by_server':
      return m.serverLimit(heightName(p.max_height))
    case 'bitrate_exceeds_limit':
      return m.bitrate
    case 'audio_codec_unsupported':
      return m.audioCodec(it, codecName(p.codec))
    case 'audio_channels_unsupported':
      return m.audioChannels(it, String(p.max_channels ?? 2))
    case 'audio_track_selection':
      return m.audioTrack
    case 'audio_object_metadata_dropped':
      return m.audioObjects
    case 'container_unsupported':
      return m.container(it, containerName(p.container))
    case 'file_arriving':
      return m.fileArriving
    case 'not_arrived_yet':
      return m.notArrivedYet(typeof p.reachable_ms === 'number' ? Math.floor(p.reachable_ms / 60000) : 0)
    case 'subtitle_converted':
      return m.subtitleConverted(codecName(p.from))
    case 'subtitle_style_lost':
      return m.subtitleStyleLost(codecName(p.from))
    case 'subtitle_burn_in_required':
      return m.burnIn(codecName(p.format))
    case 'subtitle_burn_in_unavailable':
      return m.burnInUnavailable(codecName(p.format), burnBlocked(p.cause))
    case 'subtitle_not_yet_supported':
      return m.subtitleNotYet(codecName(p.format))
    case 'client_profile_fallback':
      return m.profileFallback
    case 'server_too_slow':
      return m.serverTooSlow(typeof p.speed === 'number' && p.speed > 0 ? formatNumber(p.speed, 1) : '')
    default:
      // A reason this version of the client does not know yet: said as such, its code kept for whoever reports it.
      return m.unknownReason(r.code)
  }
}
