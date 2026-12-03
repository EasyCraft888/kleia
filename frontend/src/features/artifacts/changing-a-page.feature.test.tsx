import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { expect, vi } from 'vitest'
import { ArtifactCard, artifactResultViews } from '.'

const FOLDER = '/Users/ada/Documents/Kleia'

const backend = vi.hoisted(() => ({
  /** The size of each file, as the status reads it now. */
  sizes: new Map<string, number>(),
  /** The view tokens Kleia gives, one per request, in order. */
  tokens: [] as string[],
  /** Who listens to Kleia writing an artifact's file. */
  listeners: new Set<(path: string) => void>(),
  api: {
    artifactStatus: vi.fn((path: string) => Promise.resolve({ exists: true, size: backend.sizes.get(path) ?? 0 })),
    openArtifact: vi.fn(() => Promise.resolve()),
    showArtifactInFolder: vi.fn(() => Promise.resolve()),
    artifactViewToken: vi.fn(() => Promise.resolve(backend.tokens.shift() ?? 'token-later')),
    onArtifactChanged: vi.fn((listener: (path: string) => void) => {
      backend.listeners.add(listener)
      return () => {
        backend.listeners.delete(listener)
      }
    }),
    /** The viewer of a page opens its session and lists the domains it may read from (F7-12): none here. */
    openPageSession: vi.fn((path: string) =>
      Promise.resolve({ id: 'session-1', name: path.slice(path.lastIndexOf('/') + 1), origin: 'clean' }),
    ),
    pageDomains: vi.fn(() => Promise.resolve([])),
  },
}))

vi.mock('./api/artifacts', () => backend.api)

const feature = await loadFeature('./changing-a-page.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.sizes.clear()
    backend.tokens.length = 0
    backend.listeners.clear()
    vi.clearAllMocks()
  })

  /** Renders the card of artifact.create's result, as the thread does. */
  const card = async (name: string, size: number) => {
    const path = `${FOLDER}/${name}`
    backend.sizes.set(path, size)
    render(<ArtifactCard data={{ id: 'a1', path, name, kind: 'page', size }} />)
    await waitFor(() => {
      expect(backend.api.artifactStatus).toHaveBeenCalledWith(path)
    })
  }
  /** Kleia wrote the file of path again: the event the backend emits. */
  const written = async (_ctx: unknown, path: string, size: number) => {
    backend.sizes.set(path, size)
    // The event reaches the open card and viewer, or it proves nothing.
    expect(backend.listeners.size).toBeGreaterThan(0)
    await act(async () => {
      for (const listener of backend.listeners) {
        listener(path)
      }
      await Promise.resolve()
    })
  }
  const frameTitled = async (title: string): Promise<HTMLElement> => {
    const titled = await screen.findAllByTitle(title)
    const found = titled.find((element) => element.tagName === 'IFRAME')
    if (found === undefined) {
      throw new Error(`no frame titled ${title}`)
    }
    return found
  }
  let shown: HTMLElement
  const viewing = async (_ctx: unknown, name: string, token: string) => {
    backend.tokens.push(token)
    await card(name, 2400)
    await userEvent.click(screen.getByRole('button', { name: 'View' }))
    shown = await frameTitled(name)
    expect(shown.getAttribute('src')).toBe(`/artifact-view/${token}`)
  }

  Scenario('the change of a page is a compact line, not a second card', ({ Given, Then, And }) => {
    Given('the assistant changed the page {string} of {int} bytes', (_ctx, name: string, size: number) => {
      const views: Partial<Record<string, (data: unknown) => ReactNode>> = artifactResultViews()
      const view = views['artifact.update']
      if (view === undefined) {
        throw new Error('the thread has no view of artifact.update')
      }
      render(<>{view({ id: 'a1', path: `${FOLDER}/${name}`, name, kind: 'page', size, changed: true })}</>)
    })
    Then('the thread shows {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
    And(
      'the line offers {string}, and neither {string} nor {string}',
      (_ctx, view: string, open: string, reveal: string) => {
        expect(screen.getByRole('button', { name: view })).toBeEnabled()
        expect(screen.queryByRole('button', { name: open })).toBeNull()
        expect(screen.queryByRole('button', { name: reveal })).toBeNull()
      },
    )
    And('the line shows neither the kind {string} nor the size {string}', (_ctx, kind: string, size: string) => {
      expect(screen.queryByText(kind)).toBeNull()
      expect(screen.queryByText(size)).toBeNull()
    })
  })

  Scenario('the card of the page shows its new size once its file changes', ({ Given, When, Then }) => {
    Given(
      'the assistant made the page {string} of {int} bytes, whose file is there',
      async (_ctx, name: string, size: number) => {
        await card(name, size)
      },
    )
    When('Kleia writes {string} again, now {int} bytes', written)
    Then('the card shows {string}', async (_ctx, size: string) => {
      expect(await screen.findByText(size)).toBeVisible()
    })
  })

  Scenario('an open viewer loads the page again when its file changes', ({ Given, When, Then }) => {
    Given('the user is viewing the page {string} through the view token {string}', viewing)
    When('Kleia writes {string} again, now {int} bytes', written)
    Then('the frame titled {string} loads the page again', async (_ctx, title: string) => {
      const before = '/artifact-view/token-1'
      await waitFor(async () => {
        const current = await frameTitled(title)
        // A fresh token, a query that busts the cache, or a new frame: the
        // page is asked for again either way.
        expect(current !== shown || current.getAttribute('src') !== before).toBe(true)
        expect(current.getAttribute('src')).toMatch(/^\/artifact-view\//)
      })
    })
  })

  Scenario('an open viewer is left alone when another page changes', ({ Given, When, Then }) => {
    Given('the user is viewing the page {string} through the view token {string}', viewing)
    When('Kleia writes {string} again, now {int} bytes', written)
    Then(
      'the frame titled {string} still shows {string}, not loaded again',
      async (_ctx, title: string, source: string) => {
        const current = await frameTitled(title)
        expect(current).toBe(shown)
        expect(current.getAttribute('src')).toBe(source)
        expect(backend.api.artifactViewToken).toHaveBeenCalledTimes(1)
      },
    )
  })
})
