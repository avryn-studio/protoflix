import { describe, expect, it } from 'vitest'
import { hardwareOf } from './format'

describe('hardwareOf', () => {
  it('names a known hardware encoder the way people know it', () => {
    expect(hardwareOf('h264_v4l2m2m')).toEqual({ name: 'V4L2 M2M (H.264)', what: 'bloc vidéo du processeur, Linux et Android' })
    expect(hardwareOf('hevc_vaapi')?.name).toBe('VA-API (HEVC)')
  })

  it('keeps an unknown one as the server says it, and nothing without one', () => {
    expect(hardwareOf('h264_foo')?.name).toBe('h264_foo (H.264)')
    expect(hardwareOf(undefined)).toBeNull()
  })
})
