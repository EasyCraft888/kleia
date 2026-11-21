// Préparation des tests de l'interface (projet Vitest « interface », jsdom).
// Ce fichier vit hors de src/ : il n'appartient à aucune couche de
// l'architecture par features (règle kleia/feature-boundaries).
import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach } from 'vitest'

// jsdom ne fait aucune mise en page : scrollIntoView n'existe pas. Les tests
// qui en dépendent l'espionnent avec vi.spyOn.
if (typeof Element.prototype.scrollIntoView !== 'function') {
  Element.prototype.scrollIntoView = () => undefined
}

afterEach(() => {
  cleanup()
})
