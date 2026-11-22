import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SkillsSection } from './index'

// Kleia's side: the SkillsService binding (Review, Import, Discard, List).
const backend = vi.hoisted(() => {
  const state = {
    review: undefined as Record<string, unknown> | undefined,
    failure: undefined as string | undefined,
    imported: [] as string[],
    discarded: [] as string[],
    skills: [] as Record<string, unknown>[],
  }
  return {
    state,
    service: {
      List: () => Promise.resolve(state.skills),
      Review: () =>
        state.failure === undefined
          ? Promise.resolve(state.review)
          : Promise.reject(new Error(state.failure, { cause: { code: state.failure, params: {} } })),
      Import: (token: string) => {
        state.imported.push(token)
        const r = state.review ?? {}
        state.skills = [
          {
            name: r['name'],
            description: r['description'],
            version: '',
            enabled: false,
            origin: 'imported',
            source: r['source'],
            importedAt: '2026-11-22T10:00:00Z',
            allowedTools: [],
            resources: [],
          },
        ]
        return Promise.resolve(state.skills[0])
      },
      Discard: (token: string) => {
        state.discarded.push(token)
        return Promise.resolve()
      },
      SetEnabled: () => Promise.resolve(),
      Delete: () => Promise.resolve(),
      Get: () => Promise.reject(new Error('unused')),
      Save: () => Promise.reject(new Error('unused')),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/skillsservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./skill-import.feature')

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.review = undefined
    backend.state.failure = undefined
    backend.state.imported = []
    backend.state.discarded = []
    backend.state.skills = []
    user = userEvent.setup()
  })

  const picked = (_ctx: unknown, name: string, source: string, instructions: string, files: string) => {
    backend.state.review = {
      token: 't1',
      source,
      name,
      description: 'Run the weekly review.',
      version: '2',
      allowedTools: [],
      instructions,
      files: files.split(', '),
    }
  }
  const open = () => {
    renderInLocale(<SkillsSection />, 'en')
  }
  const click = async (_ctx: unknown, name: string) => {
    await user.click(await screen.findByRole('button', { name }))
  }
  const confirm = async (_ctx: unknown, name: string) => {
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name }))
  }
  const nothingImported = () => {
    expect(backend.state.imported).toEqual([])
  }

  Scenario('review then import', ({ Given, When, Then, And }) => {
    Given(
      'the picked skill is {string} from {string} with the instructions {string} and the files {string}',
      picked,
    )
    And('the user opened the skills', open)
    When('the user clicks {string}', click)
    Then(
      'the review shows {string}, {string}, {string} and {string}',
      async (_ctx, name: string, from: string, instructions: string, file: string) => {
        const d = within(await screen.findByRole('dialog'))
        for (const text of [name, from, instructions, file]) {
          expect(d.getByText(text)).toBeVisible()
        }
      },
    )
    And('the review warns that the skill is added disabled', () => {
      expect(within(screen.getByRole('dialog')).getByText(/added disabled/)).toBeVisible()
    })
    And('nothing was imported yet', nothingImported)
    When('the user confirms with {string}', confirm)
    Then('Kleia was asked to import the reviewed skill', async () => {
      await waitFor(() => {
        expect(backend.state.imported).toEqual(['t1'])
      })
    })
    And('the list shows the skill {string} from {string}', async (_ctx, name: string, origin: string) => {
      const card = await screen.findByLabelText(name, { selector: '[data-slot=card]' })
      expect(within(card).getByText(origin)).toBeVisible()
    })
  })

  Scenario('cancelling the review discards it', ({ Given, When, Then, And }) => {
    Given(
      'the picked skill is {string} from {string} with the instructions {string} and the files {string}',
      picked,
    )
    And('the user opened the skills', open)
    When('the user clicks {string}', click)
    And('the user confirms with {string}', confirm)
    Then('nothing was imported yet', nothingImported)
    And('the reviewed skill was discarded', async () => {
      await waitFor(() => {
        expect(backend.state.discarded).toEqual(['t1'])
      })
    })
  })

  Scenario('an invalid skill is refused with a clear message', ({ Given, When, Then, And }) => {
    Given('reading the picked skill fails with the code {string}', (_ctx, code: string) => {
      backend.state.failure = code
    })
    And('the user opened the skills', open)
    When('the user clicks {string}', click)
    Then('the error {string} is shown', async (_ctx, message: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    })
    And('no review is shown', () => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
  })
})
