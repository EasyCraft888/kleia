// Préparation des tests de l'interface (projet Vitest « interface », jsdom).
// Ce fichier vit hors de src/ : il n'appartient à aucune couche de
// l'architecture par features (règle kleia/feature-boundaries).
import '@testing-library/jest-dom/vitest'
import { setVitestCucumberConfiguration } from '@amiceli/vitest-cucumber'
import { cleanup } from '@testing-library/react'
import { afterEach } from 'vitest'

// Les fichiers .feature sont écrits en français (Fonctionnalité, Scénario,
// Étant donné, Quand, Alors). vitest-cucumber ignore l'en-tête
// « # language: fr » (simple commentaire pour les éditeurs) : la langue se
// fixe ici, une fois pour tous les tests.
setVitestCucumberConfiguration({ language: 'fr', predefinedSteps: [], mappedExamples: {} })

// jsdom ne fait aucune mise en page : scrollIntoView n'existe pas. Les tests
// qui en dépendent l'espionnent avec vi.spyOn.
if (typeof Element.prototype.scrollIntoView !== 'function') {
  Element.prototype.scrollIntoView = () => undefined
}

// Avec vitest-cucumber, un scénario est une suite et chaque étape un test :
// le rendu doit survivre d'une étape à l'autre. Dans un *.feature.test.tsx,
// on ne démonte donc qu'après la dernière étape du scénario.
afterEach(({ task }) => {
  const gherkin = /\.feature\.test\.tsx?$/.test(task.file.name)
  if (gherkin && task.suite?.tasks.at(-1) !== task) {
    return
  }
  cleanup()
})
