import { getLocale } from '../../i18n'
import en from '../../i18n/en/downloadSearch'
import fr from '../../i18n/fr/downloadSearch'

/** The texts loaded with the page, read at each render: the language shown now. */
export const words = () => (getLocale() === 'en' ? en : fr)
