import type { TitleDetail, Trailer } from '../data/titles'

/* What a title page says about a title's files and trailers, demo or server alike. */

const langOrder: Record<'fr' | 'en', Trailer['lang'][]> = { fr: ['VF', 'VOSTFR', 'VO'], en: ['VO', 'VOSTFR', 'VF'] }

/** Trailers in the viewer's language first, then subtitled, then original. */
export const trailersFor = (t: TitleDetail, language: 'fr' | 'en') =>
  t.trailers.some((x) => x.ordered) ? t.trailers : [...t.trailers].sort((a, b) => langOrder[language].indexOf(a.lang) - langOrder[language].indexOf(b.lang))

/** Audio languages and subtitle languages, without codecs: what a viewer asks first. */
export function languages(t: TitleDetail) {
  const audio = [...new Set(t.file.audio.map((a) => a.split(' · ')[0]))]
  const subs = [...new Set(t.file.subtitles.map((s) => s.replace(/ \(.*\)| SDH/, '')))]
  return { audio, subs }
}

/**
 * Versions of a title (editions/files). 4K titles also carry a 1080p SDR file
 * for devices that can't take the original.
 */
export function versionsOf(t: TitleDetail): { id: string; label: string; file: TitleDetail['file'] }[] {
  // Server titles carry their real versions (lib/library.ts): never invent a second file.
  if ('versionFiles' in t) return (t as TitleDetail & { versionFiles: { id: string; label: string; file: TitleDetail['file'] }[] }).versionFiles
  const main = { id: 'main', label: t.file.video.startsWith('2160') ? `4K · ${t.file.video.split(' · ')[2] ?? 'SDR'}` : '1080p', file: t.file }
  if (!t.file.video.startsWith('2160')) return [main]
  return [
    main,
    {
      id: 'hd',
      label: '1080p · SDR', // i18n-ignore: format names (demo titles only)
      file: { ...t.file, size: '11,8 Go', video: '1080p · H.264 High', audio: t.file.audio.map((a) => a.replace(/TrueHD 7.1 Atmos|DTS-HD MA 5.1/, 'AC-3 5.1')) },
    },
  ]
}
