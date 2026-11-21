import { HelpPanel } from '@/features/help'

// En attendant le shell de l'interface (E7), l'aide occupe la fenêtre ; elle
// rejoindra ensuite le panneau droit.
export function App() {
  return (
    <main style={{ height: '100vh' }}>
      <HelpPanel />
    </main>
  )
}
