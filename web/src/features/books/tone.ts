import { useEffect, useState } from 'react'

/** A cloth binding's colour, always the same for a book: hue 0 to 359. */
export function clothOf(id: string) {
  let h = 2166136261
  for (let i = 0; i < id.length; i++) h = Math.imul(h ^ id.charCodeAt(i), 16777619)
  return (h >>> 0) % 360
}

/** The colour a cover gives to its page, read on this device from the picture shown. */
export function useCoverTone(url: string | null | undefined) {
  const [tone, setTone] = useState<{ url: string; color?: string } | null>(null)
  useEffect(() => {
    if (!url) return
    const run = { on: true }
    const img = new Image()
    img.onload = () => {
      const c = document.createElement('canvas')
      c.width = c.height = 16
      const ctx = c.getContext('2d', { willReadFrequently: true })
      if (!ctx || !run.on) return
      ctx.drawImage(img, 0, 0, 16, 16)
      const d = ctx.getImageData(0, 0, 16, 16).data
      const sum = [0, 0, 0, 0]
      for (let i = 0; i < d.length; i += 4) {
        const vivid = Math.max(d[i], d[i + 1], d[i + 2]) - Math.min(d[i], d[i + 1], d[i + 2])
        if (vivid < 40) continue
        for (let k = 0; k < 3; k++) sum[k] += d[i + k] * vivid
        sum[3] += vivid
      }
      setTone({ url, color: sum[3] > 1200 ? `rgb(${sum.slice(0, 3).map((x) => Math.round(x / sum[3])).join(' ')})` : undefined }) // i18n-ignore: CSS
    }
    img.src = url
    return () => {
      run.on = false
    }
  }, [url])
  return tone && tone.url === url ? tone.color : undefined
}
