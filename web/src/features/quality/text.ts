import { getLocale } from '../../i18n'
import en from '../../i18n/en/quality'
import fr from '../../i18n/fr/quality'

/** Quality control's text in the language shown: it travels with the feature, out of the first load. */
export const qualityText = () => (getLocale() === 'en' ? en : fr)
