import { expect, test } from 'vitest'
import type { ApiTrack } from '../../lib/library'
import { t } from '../../i18n'
import { planOf } from './serverPlayback'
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
