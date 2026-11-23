import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App, LockGate } from './app'
import { followIncognitoLogs } from '@/features/incognito'
import '@/shared/ui/theme/theme.css'

const root = document.getElementById('root')
if (root === null) {
  throw new Error('#root element not found')
}

followIncognitoLogs()

createRoot(root).render(
  <StrictMode>
    <LockGate>
      <App />
    </LockGate>
  </StrictMode>,
)
