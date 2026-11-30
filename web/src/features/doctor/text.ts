import { getLocale } from '../../i18n'
import en from '../../i18n/en/doctor'
import fr from '../../i18n/fr/doctor'

/** The doctor's text in the language shown: it travels with the feature, out of the first load. */
export const doctorText = () => (getLocale() === 'en' ? en : fr)
