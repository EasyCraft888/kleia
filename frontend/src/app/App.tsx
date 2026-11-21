import { HelpPanel } from '@/features/help'
import { useLanguagePreference } from '@/features/settings'

// Until the interface shell (E7-1), the help fills the window; it will then
// move to the right panel.
export function App() {
  useLanguagePreference()
  return (
    <main style={{ height: '100vh' }}>
      <HelpPanel />
    </main>
  )
}
