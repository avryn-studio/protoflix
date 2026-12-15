import { expect, test } from 'vitest'
import type { ApiTrack } from '../../lib/library'
import { t } from '../../i18n'
import { bandWait, parseVtt, planOf } from './serverPlayback'
import type { ApiSession } from './serverPlayback'

const video = { codec: 'hevc', height: 2160 } as ApiTrack

const converted = (more: Partial<ApiSession>): ApiSession => ({
  id: 's',
  state: 'playing',
  mode: 'transcode',
  delivery: { protocol: 'hls_fmp4', url: '' },
  output: { video_codec: 'h264', height: 1080 },
  reasons: [{ code: 'video_codec_unsupported', track: 'video' }],
  ...more,
})

test('a picture converted by the card is not called software', () => {
  expect(planOf(converted({ video_encoder: 'hardware' }), video).encoder).toBe(t.player.plan.hardware)
})

test('a picture converted by the processor is called software', () => {
  expect(planOf(converted({ video_encoder: 'software' }), video).encoder).toBe(t.player.plan.software)
})

test('nothing is said of an encoder the server does not tell, nor of a picture kept', () => {
  expect(planOf(converted({}), video).encoder).toBeUndefined()
  expect(planOf(converted({ mode: 'remux', reasons: [] }), video).encoder).toBeUndefined()
})

test('a translation over burned-in text says where its black band goes', () => {
  const body = 'WEBVTT\n\n00:00:02.000 --> 00:00:04.500 line:94.2%,end position:50.0%,center size:40.0% align:center\n<c.bg_black.band084>Où vont-ils ?</c>\n\n00:00:06.000 --> 00:00:07.000 line:90%\nSans bandeau\n'
  const [over, plain] = parseVtt(body)
  expect(over).toMatchObject({ start: 1.92, end: 4.58, text: 'Où vont-ils ?', band: { center: 50, width: 40, height: 8.4 } })
  expect(over.band!.bottom).toBeCloseTo(5.8)
  expect(plain).toEqual({ start: 6, end: 7, text: 'Sans bandeau' })
  expect(bandWait([over, plain], 1.8)).toBeCloseTo(0.12)
  expect(bandWait([over, plain], 4.5)).toBeCloseTo(0.08)
  expect(bandWait([over, plain], 5)).toBeUndefined()
})
