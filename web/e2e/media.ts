import { execFileSync } from 'node:child_process'
import { existsSync, mkdirSync, utimesSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

/*
 * The end-to-end tests' films, made by FFmpeg from synthetic sources
 * (lavfi: testsrc2, smptebars, sine): free by construction, small, and the
 * same every time (docs/testing/media-corpus.md §1). One film per playback
 * path the server decides for a Chromium browser:
 * - direct: H.264 + AAC in MP4, read by the browser as is;
 * - remux: the same streams in Matroska (the browser does not open MKV),
 *   with a French SRT track (text subtitles on the player clock);
 * - transcode: HEVC, which a Chromium client is not assumed to decode.
 */

export type Fixture = { key: 'direct' | 'remux' | 'transcode'; title: string; year: number; file: string }

export const fixtures: Fixture[] = [
  { key: 'direct', title: 'Essai Direct', year: 2021, file: 'Essai Direct (2021)/Essai Direct (2021).mp4' },
  { key: 'remux', title: 'Essai Réassemblage', year: 2020, file: 'Essai Réassemblage (2020)/Essai Réassemblage (2020).mkv' },
  { key: 'transcode', title: 'Essai Conversion', year: 2019, file: 'Essai Conversion (2019)/Essai Conversion (2019).mkv' },
]

const SECONDS = 90

/** A short trailer beside « Essai Direct »: the server links it to the film by its name. */
export const trailerFile = 'Essai Direct (2021)/Essai Direct (2021)-trailer.mp4'

/** A line every 4 s, "Réplique 12" at 12 s: what the subtitle test looks for. */
function srt() {
  const t = (s: number) => `00:${String(Math.floor(s / 60)).padStart(2, '0')}:${String(s % 60).padStart(2, '0')},000`
  const out: string[] = []
  for (let i = 0, s = 0; s < SECONDS; i++, s += 4) out.push(`${i + 1}\n${t(s)} --> ${t(s + 3)}\nRéplique ${s}\n`)
  return out.join('\n')
}

/**
 * Makes the films that are missing in `dir` (kept between runs). Their date
 * is moved back: the scanner leaves a file changed less than 2 minutes ago
 * for later, as one still being copied.
 */
export function makeFixtures(dir: string, ffmpeg: string) {
  const old = new Date('2026-01-01T00:00:00Z')
  const subs = join(dir, 'lines.srt')
  writeFileSync(subs, srt())
  const video = (src: string) => ['-f', 'lavfi', '-i', `${src}=size=640x360:rate=24:duration=${SECONDS}`, '-f', 'lavfi', '-i', `sine=frequency=440:duration=${SECONDS}`]
  const args: Record<Fixture['key'], string[]> = {
    direct: [...video('testsrc2'), '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-movflags', '+faststart', '-shortest'],
    remux: [...video('smptebars'), '-i', subs, '-map', '0:v', '-map', '1:a', '-map', '2:s', '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-c:s', 'srt', '-metadata:s:s:0', 'language=fre', '-shortest'],
    transcode: [...video('testsrc2'), '-c:v', 'libx265', '-preset', 'ultrafast', '-x265-params', 'log-level=error', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-shortest'],
  }
  for (const f of fixtures) {
    const out = join(dir, f.file)
    if (existsSync(out)) continue
    mkdirSync(join(out, '..'), { recursive: true })
    execFileSync(ffmpeg, ['-v', 'error', '-y', ...args[f.key], out], { stdio: 'inherit' })
    utimesSync(out, old, old)
  }
  const trailer = join(dir, trailerFile)
  if (!existsSync(trailer)) {
    mkdirSync(join(trailer, '..'), { recursive: true })
    const src = ['-f', 'lavfi', '-i', 'mandelbrot=size=640x360:rate=24', '-f', 'lavfi', '-i', 'sine=frequency=660', '-t', '12']
    execFileSync(ffmpeg, ['-v', 'error', '-y', ...src, '-c:v', 'libx264', '-preset', 'veryfast', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-movflags', '+faststart', '-shortest', trailer], { stdio: 'inherit' })
    utimesSync(trailer, old, old)
  }
}

/*
 * The music: two albums of sine tones, tagged as a music library reads them.
 * « Matin clair » is FLAC with a cover beside it (read directly by Chromium);
 * « Grandes ondes » is ALAC in M4A, which the server converts (HLS), without a cover.
 */
export const albums = [
  { title: 'Matin clair', artist: 'Essai Orchestre', year: 2024, genre: 'Classique', ext: 'flac', codec: ['-c:a', 'flac'], cover: true, tracks: ['Aube', 'Rosée', 'Midi'] },
  { title: 'Grandes ondes', artist: 'Essai Radio', year: 2018, genre: 'Électronique', ext: 'm4a', codec: ['-c:a', 'alac'], cover: false, tracks: ['Porteuse', 'Modulation'] },
]

export function makeMusic(dir: string, ffmpeg: string) {
  const old = new Date('2026-01-01T00:00:00Z')
  for (const al of albums) {
    const folder = join(dir, al.artist, `${al.title} (${al.year})`)
    mkdirSync(folder, { recursive: true })
    al.tracks.forEach((title, i) => {
      const out = join(folder, `${String(i + 1).padStart(2, '0')} ${title}.${al.ext}`)
      if (existsSync(out)) return
      const meta = { title, artist: al.artist, album_artist: al.artist, album: al.title, track: `${i + 1}/${al.tracks.length}`, date: String(al.year), genre: al.genre }
      execFileSync(ffmpeg, ['-v', 'error', '-y', '-f', 'lavfi', '-i', `sine=frequency=${330 + i * 110}:duration=20`, ...al.codec, ...Object.entries(meta).flatMap(([k, v]) => ['-metadata', `${k}=${v}`]), out], { stdio: 'inherit' })
      utimesSync(out, old, old)
    })
    const cover = join(folder, 'cover.jpg')
    if (al.cover && !existsSync(cover)) {
      execFileSync(ffmpeg, ['-v', 'error', '-y', '-f', 'lavfi', '-i', 'color=c=0x2f5d7c:size=600x600', '-frames:v', '1', cover], { stdio: 'inherit' })
      utimesSync(cover, old, old)
    }
  }
}
