import { ArrowLeft } from 'lucide-react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { EmptyState } from '../../design/primitives/EmptyState'
import { usePageTitle } from '../../lib/title'
import { t } from '../../i18n'
import { iconOf } from './icons'
import { menuLabel } from './origin'
import { Surface } from './SurfaceBlocks'
import { paramsOf, useSurfaces } from './surfaces'
import styles from './Surfaces.module.css'

/**
 * A module's page (placement `nav`, or a page another one opened): its
 * blocks under its own title, its parameters in the address. A surface this
 * account may not see, or that no longer exists, says so.
 */
export function SurfacePage() {
  const { module = '', surface = '' } = useParams()
  const [search, setSearch] = useSearchParams()
  const navigate = useNavigate()
  const params = paramsOf(search)
  const listed = useSurfaces('nav').find((s) => s.module === module && s.name === surface)
  usePageTitle(listed && menuLabel(listed))
  const ts = t.catalog.surfaces
  if (!module || !surface) return <EmptyState icon={iconOf()} title={ts.notFound} />
  return (
    <div className={styles.page}>
      {/* A page opened from another page of the module has a way back. */}
      {!listed && (
        <button className={styles.back} onClick={() => navigate(-1)}>
          <ArrowLeft size={16} aria-hidden="true" /> {ts.back}
        </button>
      )}
      <Surface
        key={`${module}/${surface}`}
        module={module}
        name={surface}
        params={params}
        // A tab or a search: in the address, replacing it (Back leaves the page, not each letter).
        onParams={(p) => setSearch(new URLSearchParams(Object.entries(p).map(([k, v]) => [`p.${k}`, v])), { replace: true })}
        icon={listed?.icon}
        iconPaths={listed?.icon_paths}
        heading
      />
    </div>
  )
}
