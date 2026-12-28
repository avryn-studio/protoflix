import { textLocale } from '../i18n'
import en from '../i18n/en/remote'
import fr from '../i18n/fr/remote'

/**
 * The text of « Lire sur… » and the TV's remote, in the language shown. Read
 * apart from `t`: it comes with these screens, not with the first load.
 */
export const remoteText = (): typeof fr => (textLocale() === 'en' ? en : fr)
