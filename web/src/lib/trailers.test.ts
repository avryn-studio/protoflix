import { describe, expect, it } from 'vitest'
import { canPlay, mimeOf, toTrailers } from './trailers'
import type { ApiTrailer } from './trailers'

const yt: ApiTrailer = { id: 'tr_1', source: 'youtube', type: 'trailer', language: 'fr', name: 'Bande-annonce officielle', youtube_key: 'xsTnE532KAo' }
const file: ApiTrailer = {
  id: 'tr_2',
  source: 'local',
  type: 'trailer',
  language: null,
  name: 'Dune-trailer',
  stream_url: '/api/v1/items/it_1/trailers/tr_2/file',
  container: 'mov,mp4,m4a,3gp,3g2,mj2',
  video_codec: 'h264',
  audio_codec: 'aac',
}
const all = () => 'maybe' as const
const none = () => '' as const

describe('server trailers', () => {
  it('says a file’s type with codecs the browser understands', () => {
    expect(mimeOf(file)).toBe('video/mp4; codecs="avc1.640028, mp4a.40.2"')
    expect(mimeOf({ container: 'webm', video_codec: 'vp9', audio_codec: 'opus' })).toBe('video/webm; codecs="vp09.00.40.08, opus"')
    expect(mimeOf({ container: 'mp4', video_codec: 'h264' })).toBe('video/mp4; codecs="avc1.640028"')
  })

  it('cannot say the type of a Matroska file or an unknown codec', () => {
    expect(mimeOf({ container: 'matroska,webm', video_codec: 'h264', audio_codec: 'aac' })).toBeUndefined()
    expect(mimeOf({ container: 'mp4', video_codec: 'mpeg4', audio_codec: 'aac' })).toBeUndefined()
    expect(mimeOf({ container: 'mp4', video_codec: 'h264', audio_codec: 'dts' })).toBeUndefined()
    expect(canPlay(undefined, all)).toBe(false)
  })

  it('keeps the server’s order and offers a file only when the browser reads it', () => {
    const list = toTrailers([file, yt], 'fr', all)
    expect(list.map((x) => [x.source, x.id])).toEqual([
      ['local', 'tr_2'],
      ['youtube', 'xsTnE532KAo'],
    ])
    expect(list[0]).toMatchObject({ src: file.stream_url, label: undefined, ordered: true })
    expect(toTrailers([file, yt], 'fr', none).map((x) => x.source)).toEqual(['youtube'])
  })

  it('names the language, and says whether it is the viewer’s', () => {
    const [fr] = toTrailers([yt], 'fr', all)
    expect(fr).toMatchObject({ lang: 'VF', label: 'Français' })
    const [en] = toTrailers([{ ...yt, language: 'en' }], 'fr', all)
    expect(en).toMatchObject({ lang: 'VO', label: 'Anglais' })
  })

  it('skips what it could not play', () => {
    expect(toTrailers([{ ...yt, youtube_key: undefined }, { ...file, stream_url: undefined }], 'fr', all)).toEqual([])
    expect(toTrailers(undefined, 'fr')).toEqual([])
  })
})
