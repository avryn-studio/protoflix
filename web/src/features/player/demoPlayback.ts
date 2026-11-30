import { useEffect, useState } from 'react'

/*
 * The demo's playback: no media, so a clock stands in for the <video>
 * (frontend.md §5.1). The view reads `position` and asks `seek`, as it does
 * of the server engine (useServerPlayback); only one of the two runs.
 */

type Options = {
  start: number
  duration: number
  /** False with a real file: the server engine owns the position then. */
  active: boolean
  /** Playing, past the opening, nothing being prepared. */
  running: boolean
  speed: number
  /** Jump the opening of an episode (50 s to 110 s), when the viewer asked for it. */
  skipIntro: boolean
}

export type DemoClock = { position: number; seek: (seconds: number) => void }

export function useDemoClock({ start, duration, active, running, speed, skipIntro }: Options): DemoClock {
  const [position, setPosition] = useState(start)

  useEffect(() => {
    if (!active || !running) return
    const id = window.setInterval(
      () =>
        setPosition((x) => {
          const n = Math.min(duration, x + 0.25 * speed)
          return skipIntro && n >= 50 && n < 110 ? 110 : n
        }),
      250,
    )
    return () => window.clearInterval(id)
  }, [active, running, speed, duration, skipIntro])

  return { position, seek: setPosition }
}
