// Setup of the interface tests (Vitest "interface" project, jsdom).
// This file lives outside src/: it belongs to no layer of the feature
// architecture (kleia/feature-boundaries rule).
import '@testing-library/jest-dom/vitest'
import { setVitestCucumberConfiguration } from '@amiceli/vitest-cucumber'
import { cleanup, configure } from '@testing-library/react'
import { afterAll, afterEach, vi } from 'vitest'

// .feature files are written in English (ADR 0008). vitest-cucumber ignores
// the "# language:" header (a comment for editors): the language is set here
// once for all tests.
setVitestCucumberConfiguration({ language: 'en', predefinedSteps: [], mappedExamples: {} })

// waitFor and findBy* give up after 1 s by default: too short when the tests
// run beside the Go tests (task check, CI) on a loaded machine. A passing
// test goes on as soon as its condition holds.
configure({ asyncUtilTimeout: 5_000 })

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

// Once loaded, @wailsio/runtime polls every 50 ms (window.setInterval, its
// drag handlers) until a first tick stops it. A test file done sooner tears
// jsdom down first, and that tick throws "window is not defined", an
// unhandled error that fails the run. Each file waits for one tick.
afterAll(() => new Promise((resolve) => setTimeout(resolve, 60)))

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
