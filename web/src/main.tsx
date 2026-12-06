// First: the public demo answers /api/ in the page, before anything asks (lib/openDemo.ts).
import './lib/openDemo'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App.tsx'
import { getLocale, loadLocale } from './i18n'
import { InterfaceLanguage } from './lib/interfaceLanguage'
import { startVersionWatch } from './lib/versionWatch'
import { installClientErrors } from './lib/clientErrors'
import { refreshServerSession } from './lib/serverSession'

// A server updated under this page reloads it with the interface of its version.
startVersionWatch()
// What the page does not catch goes to the server's log (ADR 0053 § 5).
installClientErrors()

// Who this browser is, asked at once: the answer comes while the language and the first paint are prepared, not after.
void refreshServerSession()

// The interface's language is fetched before the first paint: no French flash for an English account.
void loadLocale(getLocale()).then(() =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <InterfaceLanguage>
        <App />
      </InterfaceLanguage>
    </StrictMode>,
  ),
)
