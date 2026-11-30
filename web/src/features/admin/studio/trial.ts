import { useEffect, useRef, useState } from 'react'
import { t } from '../../../i18n'
import { errorText } from '../../../api/errors'
import type { Block, FormBlock, Action } from '../../surfaces/types'
import { studioApi } from './api'
import type { Manifest, Trial, TrialRequest } from './api'
import type { Graph } from './model'

/*
 * Trials of the module being written: run again a moment after each change, and
 * the buttons of a screen run as trials of their own.
 */

export type Shown = { blocks: Block[]; title?: string }

type Doc = { draft: string; manifest: Manifest; graph: Graph; settings: Record<string, unknown> }

/**
 * A trial run again a moment after what it depends on changes (when live), or
 * on demand. A newer run cancels the one under way.
 */
export function useTrial(doc: Doc, req: TrialRequest | null, live: boolean, wait = 600, force = 0) {
  const [res, setRes] = useState<Trial | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [round, setRound] = useState(0)
  const key = req ? JSON.stringify([doc.draft, doc.manifest, doc.graph, doc.settings, req]) : ''
  // The key of the last run: a live trial runs again only when it changed.
  const ran = useRef('')
  const asked = useRef(force)
  useEffect(() => {
    if (!req || !key) return
    // Asked here (round) or from outside (force): run at once, whatever changed.
    const forced = round + force !== asked.current
    if (!forced && (!live || ran.current === key)) return
    asked.current = round + force
    const ctl = new AbortController()
    const timer = setTimeout(
      () => {
        ran.current = key
        setBusy(true)
        studioApi
          .trial(doc.manifest, doc.graph, { ...req, settings: doc.settings })
          .then((r) => {
            if (ctl.signal.aborted) return
            setRes(r)
            setError('')
          })
          .catch((e) => !ctl.signal.aborted && setError(errorText(e, 'modules')))
          .finally(() => !ctl.signal.aborted && setBusy(false))
      },
      forced ? 0 : wait,
    )
    return () => {
      clearTimeout(timer)
      ctl.abort()
    }
    // The key holds the document and the request.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, live, round, wait, force])
  return { res, error, busy, run: () => setRound((n) => n + 1) }
}

/** What a trial's answer says is wrong, in words; empty when it went through. */
export function problemOf(r: Trial | null): string {
  if (!r) return ''
  if (r.check_error) return t.server.studio.check.refused(r.check_error.message)
  if (r.error) return r.error
  if (r.preview_error) return t.server.studio.preview.refused(r.preview_error)
  return ''
}

type Where = { surface: string; params: Record<string, string>; locale: string; audience: 'admin' | 'member' }

/** A screen's buttons and forms, run as trials: a message, a form, another screen, or the same one read again. */
export function useScreenActions(doc: Doc, where: Where, go: (surface: string, params: Record<string, string>) => void, refresh: () => void) {
  const ts = t.server.studio.preview
  const [message, setMessage] = useState('')
  const [problem, setProblem] = useState('')
  const [form, setForm] = useState<FormBlock | null>(null)
  const [busy, setBusy] = useState(false)
  const [asking, setAsking] = useState<{ a: Action; values?: Record<string, unknown>; done?: () => void } | null>(null)

  const run = async (a: Action, values?: Record<string, unknown>, done?: () => void, confirmed = false) => {
    setMessage('')
    setProblem('')
    setAsking(null)
    if (a.type === 'open_surface') {
      setForm(null)
      go(a.surface, a.params ?? {})
      return
    }
    if (a.type !== 'invoke') {
      setMessage(a.type === 'play' ? ts.wouldPlay(a.item_id) : ts.wouldOpen(a.item_id))
      return
    }
    if (a.confirm && !confirmed) {
      setAsking({ a, values, done })
      return
    }
    setBusy(true)
    try {
      const r = await studioApi.trial(doc.manifest, doc.graph, {
        draft: doc.draft,
        event: 'surface_action',
        surface: where.surface,
        action: a.action,
        params: { ...where.params, ...a.params },
        values,
        locale: where.locale,
        audience: where.audience,
        settings: doc.settings,
      })
      done?.()
      setForm(null)
      if (r.error || r.preview_error) {
        setProblem(r.error || ts.refused(r.preview_error ?? ''))
        return
      }
      const res = r.preview as { type: string; text?: string; surface?: string; params?: Record<string, string>; item_id?: string; form?: FormBlock }
      if (res.type === 'toast') setMessage(res.text ?? '')
      else if (res.type === 'open_surface' && res.surface) go(res.surface, res.params ?? {})
      else if (res.type === 'open_item') setMessage(ts.wouldOpen(res.item_id ?? ''))
      else if (res.type === 'form' && res.form) setForm(res.form)
      refresh()
    } catch (e) {
      setProblem(errorText(e, 'modules'))
    } finally {
      setBusy(false)
    }
  }
  return { run, message, problem, form, busy, asking, cancel: () => setAsking(null) }
}

