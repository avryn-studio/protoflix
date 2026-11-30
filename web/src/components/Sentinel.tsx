import { useEffect, useRef } from 'react'

/** Loads the next page as the end of the grid comes near (the button stays for keyboards). */
export function Sentinel({ onVisible }: { onVisible: () => void }) {
  const ref = useRef<HTMLSpanElement>(null)
  const cb = useRef(onVisible)
  useEffect(() => {
    cb.current = onVisible
  })
  useEffect(() => {
    const el = ref.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && cb.current(), { rootMargin: '600px 0px' })
    io.observe(el)
    return () => io.disconnect()
  }, [])
  return <span ref={ref} aria-hidden="true" />
}
