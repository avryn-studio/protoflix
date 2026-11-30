import { PosterCard } from '../../components/PosterCard'
import { Shelf } from '../../components/Shelf'
import { browseItems } from '../../data/mock'
import type { toPoster } from '../../lib/library'
import { t } from '../../i18n'

type Item = (typeof browseItems)[number] | ReturnType<typeof toPoster>

export function RecentlyAdded({ items = browseItems }: { items?: readonly Item[] }) {
  if (items.length === 0) return null
  return (
    <Shelf title={t.catalog.home.recentlyAdded} to="/films" columns={7} minItemWidth={140}>
      {items.map((item) => (
        // i18n-ignore: CSS
        <PosterCard key={item.id} item={item} sizes="(min-width: 1400px) 210px, 160px" />
      ))}
    </Shelf>
  )
}
