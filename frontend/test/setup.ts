// Setup of the interface tests (Vitest "interface" project, jsdom).
// This file lives outside src/: it belongs to no layer of the feature
// architecture (kleia/feature-boundaries rule).
import '@testing-library/jest-dom/vitest'
import { setVitestCucumberConfiguration } from '@amiceli/vitest-cucumber'
import { cleanup } from '@testing-library/react'
import { afterEach, vi } from 'vitest'

// .feature files are written in English (ADR 0008). vitest-cucumber ignores
// the "# language:" header (a comment for editors): the language is set here
// once for all tests.
setVitestCucumberConfiguration({ language: 'en', predefinedSteps: [], mappedExamples: {} })

// jsdom does no layout: scrollIntoView does not exist. Tests that depend on
// it spy on it with vi.spyOn.
if (typeof Element.prototype.scrollIntoView !== 'function') {
  Element.prototype.scrollIntoView = () => undefined
}

// With vitest-cucumber a scenario is a suite and each step a test: the
// render must survive from one step to the next. In a *.feature.test.tsx we
// therefore unmount only after the last step of the scenario.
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
      // same
    }
    disconnect(): void {
      // same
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

// Testing Library detects fake timers through a global `jest`: without it,
// under Vitest's fake clock, the wrapper user-event calls through waits on a
// zero-delay timer nobody advances, and every interaction hangs. Expose the
// one function it calls, backed by Vitest.
Object.defineProperty(globalThis, 'jest', {
  configurable: true,
  value: {
    advanceTimersByTime: (ms: number) => {
      vi.advanceTimersByTime(ms)
    },
  },
})
