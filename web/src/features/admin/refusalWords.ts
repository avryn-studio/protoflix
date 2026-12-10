import type { DeviceRefusals as Device } from '../../api/resources/admin'
import { t } from '../../i18n'

type Refusal = Device['refusals'][number]

/** What one refusal was, in a few words: who made it, the codec, its bits and HDR. */
export function describeRefusal(r: Refusal, chainLabel: (name: string) => string): string {
  const tr = t.server.refusals
  const parts = [r.chain ? chainLabel(r.chain) : tr.file, r.codec.toUpperCase()]
  if (r.bit_depth) parts.push(tr.bits(r.bit_depth))
  parts.push(r.hdr ? r.hdr.toUpperCase() : tr.sdr)
  return parts.join(' · ')
}
