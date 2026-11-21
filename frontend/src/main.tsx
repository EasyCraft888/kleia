import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app'
import '@/shared/ui/theme/theme.css'

const root = document.getElementById('root')
if (root === null) {
  throw new Error('élément #root introuvable')
}

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
