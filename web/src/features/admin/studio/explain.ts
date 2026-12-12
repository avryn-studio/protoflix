import { t } from '../../../i18n'
import { pinLabel, typeLabel } from './pins'

/*
 * What the server says is wrong with a graph, said again for an author: the
 * check's messages are short technical sentences in English (internal/blueprint);
 * here each known one becomes a sentence in the person's language, with the
 * cards' and pins' own names, and what to do. An unknown one keeps a sentence of
 * its kind, and the server's words as a technical detail.
 */

export type Why = { text: string; fix?: string; detail?: string }

type Names = {
  /** A card's title from its id in the graph. */
  card: (id: string) => string
  /** A card's title from its kind. */
  kind: (kind: string) => string
}

const q = '"([^"]+)"'

// i18n-ignore: the server's messages, matched to be said again
const rules: [RegExp, (m: string[], n: Names) => Why][] = [
  [new RegExp(`^input ${q} needs a link or a value$`), (m) => t.server.studio.why.unlinked(pinLabel(m[1]))], // i18n-ignore
  [new RegExp(`^input ${q} has two links$`), (m) => t.server.studio.why.twoLinks(pinLabel(m[1]))], // i18n-ignore
  [new RegExp(`^input ${q} is linked and has a value$`), (m) => t.server.studio.why.linkedAndValue(pinLabel(m[1]))], // i18n-ignore
  [new RegExp(`^input ${q} takes (.+), not (.+)$`), (m) => t.server.studio.why.wrongType(pinLabel(m[1]), typeLabel(m[2]), typeLabel(m[3]))], // i18n-ignore
  [new RegExp(`^input ${q} is (.+) where (.+) is expected$`), (m) => t.server.studio.why.wrongType(pinLabel(m[1]), typeLabel(m[3]), typeLabel(m[2]))], // i18n-ignore
  [/^the type of this card is unknown/, () => t.server.studio.why.unknownType()], // i18n-ignore
  [new RegExp(`^execution output ${q} leads to one card only`), (m) => t.server.studio.why.oneExec(pinLabel(m[1], true))], // i18n-ignore
  [/^a loop of data links/, () => t.server.studio.why.dataLoop()], // i18n-ignore
  [/^a loop of execution links/, () => t.server.studio.why.execLoop()], // i18n-ignore
  [/^it reads a value of (\S+), which has not run when (\S+) starts it$/, (m, n) => t.server.studio.why.notYetRun(n.card(m[1]), n.card(m[2]))], // i18n-ignore
  [/^card (\S+) cannot stand here$/, (m, n) => t.server.studio.why.cannotStand(n.kind(m[1]))], // i18n-ignore
  [/^the function has no entry card$/, () => t.server.studio.why.noEntry()], // i18n-ignore
  [new RegExp(`^a secret cannot go into ${q}`), (m) => t.server.studio.why.secretInto(pinLabel(m[1]))], // i18n-ignore
  [new RegExp(`^the manifest has no surface ${q}$`), (m) => t.server.studio.why.noSurface(m[1])], // i18n-ignore
  [new RegExp(`^the addresses come from a text setting; the manifest has no text setting ${q}$`), (m) => t.server.studio.why.noSetting(m[1])], // i18n-ignore
  [/^surface (\S+) is shown by two events$/, (m) => t.server.studio.why.surfaceTwice(m[1])], // i18n-ignore
  [/^action (\S+) is handled by two events$/, (m) => t.server.studio.why.actionTwice(m[1])], // i18n-ignore
  [new RegExp(`^the module has no image ${q}$`), (m) => t.server.studio.why.noImage(m[1])], // i18n-ignore
  [/^an address \(url\), or a setting holding one, is required$/, () => t.server.studio.why.noAddress()], // i18n-ignore
  [new RegExp(`^setting ${q} is required$`), (m) => t.server.studio.why.emptyField(t.server.studio.configNames[m[1]] ?? m[1])], // i18n-ignore
  [/^(\d+) cards, (\d+) at most$/, (m) => t.server.studio.why.tooMany(m[1], m[2])], // i18n-ignore
  [new RegExp(`^no (?:input|output|execution output) ${q}$`), (m) => t.server.studio.why.noPin(pinLabel(m[1]))], // i18n-ignore
]

export function explain(err: { code: string; message: string }, names: Names): Why {
  for (const [re, say] of rules) {
    const m = err.message.match(re)
    if (m) return say(m, names)
  }
  const tw = t.server.studio.why
  return { text: tw.byCode[err.code] ?? err.message, detail: tw.byCode[err.code] ? err.message : undefined }
}
