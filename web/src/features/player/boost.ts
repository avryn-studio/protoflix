/*
 * The volume above 100 %, as VLC does: the <video> cannot go past 1, so its sound goes through
 * Web Audio, a gain, then a limiter so the loud passages are not clipped.
 *
 * The graph is made only the first time the volume goes above 100 % (a click, a key or the wheel:
 * the browser lets the sound start), and kept for that <video>: once routed, an element plays only
 * through it. At 100 % and below the gain is 1 and the limiter does nothing.
 */

type Graph = { gain: GainNode; limiter: DynamicsCompressorNode }

let context: AudioContext | null = null
const graphs = new WeakMap<HTMLMediaElement, Graph>()

/** Where the video's own volume stops and the gain takes over. */
export const MAX_VOLUME = 2

function graphOf(video: HTMLMediaElement): Graph | null {
  const known = graphs.get(video)
  if (known) return known
  if (typeof AudioContext === 'undefined') return null
  try {
    context ??= new AudioContext()
    const source = context.createMediaElementSource(video)
    const gain = context.createGain()
    const limiter = context.createDynamicsCompressor()
    source.connect(gain).connect(limiter).connect(context.destination)
    const graph = { gain, limiter }
    graphs.set(video, graph)
    return graph
  } catch {
    return null // no Web Audio here: the volume stays at 100 % at most
  }
}

/** Applies a volume between 0 and MAX_VOLUME to a video. */
export function applyVolume(video: HTMLMediaElement, volume: number) {
  video.volume = Math.min(1, Math.max(0, volume))
  const extra = Math.min(MAX_VOLUME, volume)
  const graph = extra > 1 ? graphOf(video) : graphs.get(video)
  if (!graph || !context) return
  if (context.state === 'suspended') void context.resume()
  const boosted = extra > 1
  graph.gain.gain.value = boosted ? extra : 1
  // A limiter only when boosted: just under full scale, hard and fast.
  graph.limiter.threshold.value = boosted ? -1 : 0
  graph.limiter.knee.value = 0
  graph.limiter.ratio.value = boosted ? 20 : 1
  graph.limiter.attack.value = 0.003
  graph.limiter.release.value = 0.25
}
