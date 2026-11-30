import { useEffect, useState } from 'react'
import type { components } from '../../api/schema'
import { getLocale } from '../../i18n'
import en from '../../i18n/en/welcome'
import fr from '../../i18n/fr/welcome'
import { api } from '../../lib/api'
import { useActiveModules } from '../../lib/catalog'

export type Welcome = components['schemas']['Welcome']
export type WelcomeCheck = components['schemas']['WelcomeCheck']
export type Device = 'tv' | 'phone' | 'computer' | 'other'

/** Module id in the catalogue (ADR 0040). */
export const WELCOME = 'welcome' // i18n-ignore: module id

/** The welcome's text in the language shown: it travels with the feature, out of the first load. */
export const welcomeText = () => (getLocale() === 'en' ? en : fr)

/** The welcome while the module is on; null otherwise or until the server answers. */
export function useWelcome(): Welcome | null {
  const on = useActiveModules().has(WELCOME)
  const [info, setInfo] = useState<Welcome | null>(null)
  useEffect(() => {
    if (!on) return
    let alive = true
    api<Welcome>('/api/v1/welcome')
      .then((w) => alive && setInfo(w))
      .catch(() => alive && setInfo(null))
    return () => {
      alive = false
    }
  }, [on])
  return on ? info : null
}

/** The address friends open: the module's public address, else this site's. */
export const publicBase = (w: Welcome | null) => w?.public_url || window.location.origin

/**
 * Whether this page was opened by an address that only works at home: a
 * private or local IP, localhost, a .local or .lan name. A link built on it
 * reaches nobody outside, and some phone browsers refuse it even at home (they
 * try https first, which such a port does not speak).
 */
export function isHomeAddress(hostname: string) {
  const h = hostname.toLowerCase().replace(/^\[|\]$/g, '')
  if (h === 'localhost' || h.endsWith('.local') || h.endsWith('.lan') || h.endsWith('.home') || h.endsWith('.internal')) return true
  const v4 = h.match(/^(\d+)\.(\d+)\.\d+\.\d+$/)
  if (v4) {
    const [a, b] = [Number(v4[1]), Number(v4[2])]
    return a === 10 || a === 127 || (a === 192 && b === 168) || (a === 172 && b >= 16 && b <= 31) || (a === 169 && b === 254) || (a === 100 && b >= 64 && b <= 127)
  }
  return h === '::1' || /^f[cd][0-9a-f]{2}:/.test(h) || h.startsWith('fe80:')
}

/** A link of this site, on the public address. */
export function onPublic(link: string, w: Welcome | null) {
  const base = publicBase(w)
  return link.startsWith(window.location.origin) ? base + link.slice(window.location.origin.length) : link
}

const TEST = '/api/v1/playback/bandwidth-test' // i18n-ignore: API path

async function timed(bytes: number, signal: AbortSignal) {
  const t0 = performance.now()
  const r = await fetch(`${TEST}?bytes=${bytes}`, {
    cache: 'no-store',
    credentials: 'same-origin',
    signal,
  })
  if (!r.ok) throw new Error(String(r.status))
  const got = (await r.arrayBuffer()).byteLength
  return { got, ms: performance.now() - t0 }
}

/**
 * The link to the server: the round trip (best of three tiny reads), then the throughput of a read
 * large enough to last, from 1 to 32 MiB as the link allows. Null when it cannot be measured.
 */
export async function measureLink(): Promise<{
  bps: number
  rttMs: number
} | null> {
  const ctl = new AbortController()
  const timer = setTimeout(() => ctl.abort(), 20_000)
  try {
    let rtt = Infinity
    for (let i = 0; i < 3; i++) rtt = Math.min(rtt, (await timed(1024, ctl.signal)).ms)
    let size = 1024 * 1024
    let probe = await timed(size, ctl.signal)
    while (probe.ms - rtt < 1500 && size < 32 * 1024 * 1024) {
      size *= 4
      probe = await timed(Math.min(size, 32 * 1024 * 1024), ctl.signal)
    }
    const seconds = Math.max(probe.ms - rtt, 20) / 1000
    return {
      bps: Math.round((probe.got * 8) / seconds),
      rttMs: Math.round(rtt),
    }
  } catch {
    return null
  } finally {
    clearTimeout(timer)
  }
}

/** What a throughput allows, from the bitrates ProtoFlix asks for each quality. */
export function verdictOf(bps: number): 'uhd' | 'fhd' | 'hd' | 'low' {
  if (bps >= 40_000_000) return 'uhd'
  if (bps >= 12_000_000) return 'fhd'
  if (bps >= 6_000_000) return 'hd'
  return 'low'
}

/** Keeps the measure for the administrator; a failure only costs that. */
export const recordSpeed = (bps: number, rttMs: number, device: Device | '') =>
  api<WelcomeCheck>('/api/v1/me/welcome/speed', {
    method: 'POST',
    body: { down_bps: bps, rtt_ms: rttMs, device },
  }).catch(() => null)

/** Each account's last measure, for the administrator, while the module is on. */
export function useWelcomeChecks(): Map<string, WelcomeCheck> {
  const on = useActiveModules().has(WELCOME)
  const [checks, setChecks] = useState<Map<string, WelcomeCheck>>(new Map())
  useEffect(() => {
    if (!on) return
    let alive = true
    api<{ items: WelcomeCheck[] }>('/api/v1/admin/welcome/checks')
      .then((r) => alive && setChecks(new Map(r.items.map((c) => [c.account_id, c]))))
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [on])
  return on ? checks : new Map()
}
