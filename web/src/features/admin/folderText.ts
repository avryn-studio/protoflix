import { getLocale } from '../../i18n'
import en from '../../i18n/en/folderActions'
import fr from '../../i18n/fr/folderActions'

/** Making and removing a folder, in the language shown: this text travels with the picker. */
export const folderText = () => (getLocale() === 'en' ? en : fr)
