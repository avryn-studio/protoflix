// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DiagnosisView } from './DoctorPanel'
import type { Diagnosis } from './DoctorPanel'

const base: Diagnosis = {
  session_id: 'ses_1',
  live: false,
  mode: 'transcode',
  network: 'remote',
  verdict: 'stalled',
  stalls: 2,
  stall_ms: 14_000,
  software_fallback: false,
  findings: [],
  measures: { samples: 12, throughput_min_bps: 2_000_000, throughput_avg_bps: 3_500_000, needed_bps: 8_000_000, buffer_min_ms: 0, speed_min: null, speed_avg: null },
}

describe('playback doctor', () => {
  it('says where the trouble comes from and what to do', () => {
    render(
      <DiagnosisView
        who="self"
        dx={{
          ...base,
          findings: [
            { code: 'network_too_slow', cause: 'network', severity: 'problem', fix: 'lower_quality_remote', params: { throughput_bps: '2000000', needed_bps: '8000000' } },
            { code: 'plan.subtitle_burn_in_required', cause: 'file', severity: 'info', fix: 'pick_text_subtitles' },
          ],
        }}
      />,
    )
    expect(screen.getByText(/2 attentes pendant la lecture/)).toBeTruthy()
    expect(screen.getByText(/La connexion est descendue à 2 Mb\/s, sous les 8 Mb\/s/)).toBeTruthy()
    expect(screen.getByText(/débit montant de la box/)).toBeTruthy()
    expect(screen.getByText(/sous-titres en texte/i)).toBeTruthy()
    expect(screen.getByText('Débit reçu')).toBeTruthy()
  })

  it('says what the device said failed, in its own words', () => {
    render(
      <DiagnosisView
        who="device"
        dx={{
          ...base,
          verdict: 'unknown',
          stalls: 0,
          findings: [
            { code: 'client_error', cause: 'client', severity: 'problem', params: { error: 'decoder_failed', detail: 'hevc Main 10 3840x2160: 4003' } },
            { code: 'client_error', cause: 'client', severity: 'problem', params: { error: 'no_picture' } },
          ],
        }}
      />,
    )
    expect(screen.getByText('Le décodeur vidéo de l’appareil a échoué (hevc Main 10 3840x2160: 4003).')).toBeTruthy()
    expect(screen.getByText('L’appareil recevait la vidéo sans afficher d’image.')).toBeTruthy()
  })

  it('says when there is nothing to report', () => {
    render(<DiagnosisView who="device" dx={{ ...base, verdict: 'smooth', stalls: 0, stall_ms: 0 }} />)
    expect(screen.getByText('La lecture est fluide.')).toBeTruthy()
    expect(screen.getByText(/Rien à signaler/)).toBeTruthy()
  })
})
