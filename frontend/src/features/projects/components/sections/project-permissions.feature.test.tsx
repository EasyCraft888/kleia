import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ProjectPage } from '../ProjectPage'
import { SECTIONS } from '../sections'

// Kleia's side: the ProjectService binding (wails.ProjectService) and the
// projects:changed event.
const backend = vi.hoisted(() => ({
  tools: [] as unknown[],
  grants: [] as unknown[],
  calls: [] as unknown[][],
  service: {
    Get: (id: string) =>
      Promise.resolve({
        id,
        name: 'Acme',
        archived: false,
        scope: '',
        folders: [],
        instructions: '',
        provider: '',
        model: '',
        createdAt: '2026-11-27T09:00:00Z',
        updatedAt: '2026-11-27T09:00:00Z',
      }),
    Tools: () => Promise.resolve(backend.tools),
    ContaminatedGrants: () => Promise.resolve(backend.grants),
    SetToolLevel: (...args: unknown[]) => {
      backend.calls.push(['SetToolLevel', ...args])
      return Promise.resolve()
    },
    SetToolConstraints: (...args: unknown[]) => {
      backend.calls.push(['SetToolConstraints', ...args])
      return Promise.resolve()
    },
    SetContaminatedGrants: (...args: unknown[]) => {
      backend.calls.push(['SetContaminatedGrants', ...args])
      return Promise.resolve()
    },
  },
  settings: { Accounts: () => Promise.resolve([]), PickFolder: () => Promise.resolve('') },
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.service)
vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice',
  () => backend.settings,
)
vi.mock('@wailsio/runtime', () => ({ Events: { On: () => () => undefined } }))

const feature = await loadFeature('./project-permissions.feature')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  BeforeEachScenario(() => {
    backend.calls.length = 0
    backend.grants = []
  })
  Background(({ Given }) => {
    Given('the project {string} whose tools are:', (_ctx, _name: string, rows: Record<string, string>[]) => {
      backend.tools = rows.map((r) => ({
        tool: r['tool']?.trim(),
        module: (r['tool'] ?? '').trim().split('.')[0],
        level: r['level'],
        defaultLevel: r['default'],
        differs: r['level'] !== r['default'],
        allowed: (r['allowed'] ?? '').split(', ').map((s) => s.trim()),
        grantable: r['level'] !== 'forbidden',
      }))
    })
  })
  const shows = async () => {
    renderInLocale(<ProjectPage projectId="p1" sections={SECTIONS} />, 'en')
    await screen.findByRole('region', { name: 'Permissions' })
    await screen.findByRole('listitem', { name: 'files.read' })
  }
  const shown = 'the project page shows its Permissions section'

  Scenario("the section marks a tool the project sets apart from the user's default", ({ When, Then, And }) => {
    When(shown, shows)
    Then('{string} reads {string}', (_ctx, tool: string, text: string) => {
      expect(screen.getByRole('listitem', { name: tool })).toHaveTextContent(text)
    })
    And('{string} has no mark of its own', (_ctx, tool: string) => {
      expect(screen.getByRole('listitem', { name: tool })).not.toHaveTextContent(/Your default/)
    })
  })

  Scenario('changing a level saves it for the project', ({ When, And, Then }) => {
    When(shown, shows)
    And('I set {string} to {string}', async (_ctx, tool: string, level: string) => {
      const row = screen.getByRole('listitem', { name: tool })
      await userEvent.click(within(row).getByRole('radio', { name: level }))
    })
    Then("the project's level of {string} is saved as {string}", async (_ctx, tool: string, level: string) => {
      await waitFor(() => {
        expect(backend.calls).toContainEqual(['SetToolLevel', 'p1', tool, level])
      })
    })
  })

  Scenario("a level looser than the user's cannot be chosen", ({ When, Then }) => {
    When(shown, shows)
    Then('{string} cannot be chosen for {string}', (_ctx, level: string, tool: string) => {
      const row = screen.getByRole('listitem', { name: tool })
      expect(within(row).getByRole('radio', { name: level })).toBeDisabled()
    })
  })

  Scenario('the project\'s "even when contaminated" permissions are edited on its page', ({ When, And, Then }) => {
    When(shown, shows)
    And('I add {string} to the tools trusted even when contaminated', async (_ctx, tool: string) => {
      const section = screen.getByRole('region', { name: 'Even when contaminated' })
      await userEvent.selectOptions(within(section).getByRole('combobox', { name: 'Choose a tool' }), tool)
      await userEvent.click(within(section).getByRole('button', { name: 'Add' }))
    })
    Then('the project trusts {string} even when contaminated', async (_ctx, tool: string) => {
      await waitFor(() => {
        expect(backend.calls).toContainEqual(['SetContaminatedGrants', 'p1', [{ tool }]])
      })
    })
  })
})
