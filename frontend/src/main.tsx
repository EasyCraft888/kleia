import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app'
import { followIncognitoLogs } from '@/features/incognito'
import '@/shared/ui/theme/theme.css'

const root = document.getElementById('root')
if (root === null) {
  throw new Error('élément #root introuvable')
}

followIncognitoLogs()

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
