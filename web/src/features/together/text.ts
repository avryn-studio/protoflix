import { getLocale } from '../../i18n'
import en from '../../i18n/en/together'
import fr from '../../i18n/fr/together'

/** Synced playback's text in the language shown: it travels with the feature, out of the first load. */
export const togetherText = () => (getLocale() === 'en' ? en : fr)
