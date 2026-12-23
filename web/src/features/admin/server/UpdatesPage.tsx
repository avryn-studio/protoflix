import { t } from '../../../i18n'
import { PageHeader } from '../ui'
import { UpdatePanel } from '../UpdatePanel'

/** Gestion › Serveur › Mises à jour (ADR 0027). */
export function UpdatesPage() {
  const tu = t.server.updates
  return (
    <>
      <PageHeader title={tu.title} description={tu.hint} />
      <UpdatePanel />
    </>
  )
}
