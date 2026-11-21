// Préparation des tests de l'interface (projet Vitest « interface », jsdom).
// Ce fichier vit hors de src/ : il n'appartient à aucune couche de
// l'architecture par features (règle kleia/feature-boundaries).
import '@testing-library/jest-dom/vitest'
import { setVitestCucumberConfiguration } from '@amiceli/vitest-cucumber'
import { cleanup } from '@testing-library/react'
import { afterEach, vi } from 'vitest'

// .feature files are written in English (ADR 0008). vitest-cucumber ignores
// the "# language:" header (a comment for editors): the language is set here
// once for all tests. Features still in French (until E14) pass
// `{ language: 'fr' }` to loadFeature.
setVitestCucumberConfiguration({ language: 'en', predefinedSteps: [], mappedExamples: {} })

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

// jsdom has neither ResizeObserver (resizable panels, Radix) nor matchMedia
// (system theme). Tests that depend on the theme stub matchMedia themselves.
if (typeof globalThis.ResizeObserver !== 'function') {
  globalThis.ResizeObserver = class {
    observe(): void {
      // jsdom does no layout: nothing to observe.
    }
    unobserve(): void {
      // idem
    }
    disconnect(): void {
      // idem
    }
  }
}
if (typeof window.matchMedia !== 'function') {
  window.matchMedia = (query: string): MediaQueryList =>
    ({
      matches: false,
      media: query,
      onchange: null,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      dispatchEvent: () => false,
    }) as unknown as MediaQueryList
}

// No Wails backend in tests: a binding call never settles and events never
// fire, unless a test mocks the binding module or the runtime itself.
vi.mock('@wailsio/runtime', async (importOriginal) => {
  const runtime = await importOriginal<typeof import('@wailsio/runtime')>()
  return {
    ...runtime,
    Call: { ...runtime.Call, ByID: () => new runtime.CancellablePromise(() => undefined) },
    Events: { ...runtime.Events, On: () => () => undefined },
  }
})
