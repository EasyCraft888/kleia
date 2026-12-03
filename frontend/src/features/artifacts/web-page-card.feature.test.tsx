import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { ArtifactCard } from '.'

const FOLDER = '/Users/ada/Documents/Kleia'

const backend = vi.hoisted(() => ({
  present: true,
  tokens: new Map<string, string>(),
  asked: [] as string[],
  opened: [] as string[],
  revealed: [] as string[],
  api: {
    artifactStatus: vi.fn((path: string) => {
      backend.asked.push(path)
      return Promise.resolve({ exists: backend.present, size: 0 })
    }),
    openArtifact: vi.fn((path: string) => {
      backend.opened.push(path)
      return Promise.resolve()
    }),
    showArtifactInFolder: vi.fn((path: string) => {
      backend.revealed.push(path)
      return Promise.resolve()
    }),
    artifactViewToken: vi.fn((path: string) => Promise.resolve(backend.tokens.get(path) ?? '')),
    onArtifactChanged: vi.fn(() => () => undefined),
    /** The viewer of a page opens its session and lists the domains it may read from (F7-12): none here. */
    openPageSession: vi.fn((path: string) =>
      Promise.resolve({ id: 'session-1', name: path.slice(path.lastIndexOf('/') + 1), origin: 'clean' }),
    ),
    pageDomains: vi.fn(() => Promise.resolve([])),
  },
}))

vi.mock('./api/artifacts', () => backend.api)

const feature = await loadFeature('./web-page-card.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.present = true
    backend.tokens.clear()
    backend.asked.length = 0
    backend.opened.length = 0
    backend.revealed.length = 0
    vi.clearAllMocks()
    user = userEvent.setup()
  })

  /** Renders the card of artifact.create's result, as the thread does. */
  const card = async (name: string, kind: string, size: number, present: boolean) => {
    backend.present = present
    render(<ArtifactCard data={{ id: 'a1', path: `${FOLDER}/${name}`, name, kind, size }} />)
    await waitFor(() => {
      expect(backend.asked).toEqual([`${FOLDER}/${name}`])
    })
  }
  const action = (name: string) => screen.getByRole('button', { name })
  const shows = (...texts: string[]) => {
    for (const text of texts) {
      expect(screen.getByText(text)).toBeVisible()
    }
  }

  Scenario('the card of a web page shows its name, kind and size, and its three actions', ({ Given, Then, And }) => {
    Given(
      'the assistant made the page {string} of {int} bytes, whose file is there',
      async (_ctx, name: string, size: number) => {
        await card(name, 'page', size, true)
      },
    )
    Then('the card shows {string}, {string} and {string}', (_ctx, name: string, kind: string, size: string) => {
      shows(name, kind, size)
    })
    And(
      'the card offers the actions {string}, {string} and {string}',
      (_ctx, view: string, open: string, reveal: string) => {
        for (const name of [view, open, reveal]) {
          expect(action(name)).toBeEnabled()
        }
      },
    )
  })

  Scenario('a spreadsheet has no viewer', ({ Given, Then, And }) => {
    Given(
      'the assistant made the spreadsheet {string} of {int} bytes, whose file is there',
      async (_ctx, name: string, size: number) => {
        await card(name, 'spreadsheet', size, true)
      },
    )
    Then('the card shows {string}, {string} and {string}', (_ctx, name: string, kind: string, size: string) => {
      shows(name, kind, size)
    })
    And(
      'the card offers the actions {string} and {string}, and no {string}',
      (_ctx, open: string, reveal: string, view: string) => {
        expect(action(open)).toBeEnabled()
        expect(action(reveal)).toBeEnabled()
        expect(screen.queryByRole('button', { name: view })).toBeNull()
      },
    )
  })

  Scenario('Open hands the file to the default application', ({ Given, When, Then }) => {
    Given(
      'the assistant made the page {string} of {int} bytes, whose file is there',
      async (_ctx, name: string, size: number) => {
        await card(name, 'page', size, true)
      },
    )
    When('the user clicks {string} on the card', async (_ctx, name: string) => {
      await user.click(action(name))
    })
    Then('Kleia opens {string} in the default application', async (_ctx, path: string) => {
      await waitFor(() => {
        expect(backend.opened).toEqual([path])
      })
      expect(backend.revealed).toEqual([])
    })
  })

  Scenario('Show in folder reveals the file in its folder', ({ Given, When, Then }) => {
    Given(
      'the assistant made the page {string} of {int} bytes, whose file is there',
      async (_ctx, name: string, size: number) => {
        await card(name, 'page', size, true)
      },
    )
    When('the user clicks {string} on the card', async (_ctx, name: string) => {
      await user.click(action(name))
    })
    Then('Kleia shows {string} in its folder', async (_ctx, path: string) => {
      await waitFor(() => {
        expect(backend.revealed).toEqual([path])
      })
      expect(backend.opened).toEqual([])
    })
  })

  Scenario('a file that is no longer there', ({ Given, Then, And }) => {
    Given(
      'the assistant made the page {string} of {int} bytes, whose file was since deleted',
      async (_ctx, name: string, size: number) => {
        await card(name, 'page', size, false)
      },
    )
    Then('the card says {string}', async (_ctx, text: string) => {
      expect(await screen.findByText(text)).toBeVisible()
    })
    And('the actions {string} and {string} are disabled', (_ctx, view: string, open: string) => {
      expect(action(view)).toBeDisabled()
      expect(action(open)).toBeDisabled()
    })
  })

  Scenario('the viewer runs the page in a sandboxed frame served by Kleia', ({ Given, And, When, Then }) => {
    let frame: HTMLElement
    Given(
      'the assistant made the page {string} of {int} bytes, whose file is there',
      async (_ctx, name: string, size: number) => {
        await card(name, 'page', size, true)
      },
    )
    And('Kleia gives the view token {string} for {string}', (_ctx, token: string, path: string) => {
      backend.tokens.set(path, token)
    })
    When('the user clicks {string} on the card', async (_ctx, name: string) => {
      await user.click(action(name))
    })
    Then('a frame titled {string} shows {string}', async (_ctx, title: string, source: string) => {
      const titled = await screen.findAllByTitle(title)
      const found = titled.find((element) => element.tagName === 'IFRAME')
      if (found === undefined) {
        throw new Error(`no frame titled ${title}`)
      }
      frame = found
      expect(frame.getAttribute('src')).toBe(source)
    })
    And('the frame is sandboxed with {string} only, never {string}', (_ctx, allowed: string, forbidden: string) => {
      expect(frame.getAttribute('sandbox')).toBe(allowed)
      expect(frame.getAttribute('sandbox')).not.toContain(forbidden)
      expect(frame.hasAttribute('srcdoc')).toBe(false)
    })
    And('the frame sends no referrer', () => {
      expect(frame.getAttribute('referrerpolicy')).toBe('no-referrer')
    })
  })
})
