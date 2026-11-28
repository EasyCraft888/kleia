import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ConversationPanel } from './components/ConversationPanel'

interface Tool {
  tool: string
  module: string
  level: string
  defaultLevel: string
  differs: boolean
  allowed: string[]
  grantable: boolean
}

// In-memory backend behind the generated bindings of the conversation's
// settings and files; each conversation (incognito ones too) by its id.
const backend = vi.hoisted(() => {
  const state = {
    files: [] as { path: string; exists: boolean }[],
    attachments: [] as { id: string; name: string; type: string; size: number }[],
    scopes: [] as { id: string; name: string; default: boolean }[],
    scope: '',
    scopeMissing: false,
    instructions: '',
    tools: [] as Tool[],
    grants: [] as { tool: string }[],
    refuseLevel: undefined as { code: string; params: Record<string, string> } | undefined,
    calls: [] as string[],
  }
  const reject = (error: { code: string; params: Record<string, string> }) =>
    Promise.reject(new Error(error.code, { cause: JSON.stringify(error) }))
  return {
    state,
    reset() {
      state.files = []
      state.attachments = []
      state.scopes = []
      state.scope = ''
      state.scopeMissing = false
      state.instructions = ''
      state.tools = []
      state.grants = []
      state.refuseLevel = undefined
      state.calls = []
    },
    settings: {
      Get: () =>
        Promise.resolve({
          permissions: [],
          contaminatedGrants: state.grants,
          instructions: state.instructions,
          custom: true,
          scope: state.scope,
          scopeMissing: state.scopeMissing,
        }),
      Tools: () => Promise.resolve(state.tools),
      Scopes: () => Promise.resolve(state.scopes),
      SetToolLevel: (id: string, tool: string, level: string) => {
        if (state.refuseLevel !== undefined) {
          return reject(state.refuseLevel)
        }
        state.calls.push(`level ${id} ${tool} ${level}`)
        return Promise.resolve()
      },
      SetContaminatedGrants: (id: string, grants: { tool: string }[]) => {
        state.calls.push(`grants ${id} ${grants.map((g) => g.tool).join(', ')}`)
        state.grants = grants
        return Promise.resolve()
      },
      ResetPermissions: (id: string) => {
        state.calls.push(`reset ${id}`)
        return Promise.resolve()
      },
      SetInstructions: (id: string, text: string) => {
        state.calls.push(`instructions ${id} ${text}`)
        state.instructions = text
        return Promise.resolve()
      },
      SetScope: (id: string, scope: string) => {
        state.calls.push(`scope ${id} ${scope}`)
        state.scope = scope
        state.scopeMissing = false
        return Promise.resolve()
      },
    },
    files: {
      ConversationFiles: () => Promise.resolve({ files: state.files, attachments: state.attachments }),
    },
  }
})

vi.mock(
  '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/conversationsettingsservice',
  () => backend.settings,
)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice', () => backend.files)

const feature = await loadFeature('./conversation-panel.feature')

describeFeature(feature, ({ Background, Scenario, BeforeEachScenario }) => {
  let user: UserEvent
  let conversation: string | undefined
  let opened: string[]
  let unmount: () => void
  BeforeEachScenario(() => {
    backend.reset()
    window.localStorage.clear()
    user = userEvent.setup()
    opened = []
  })

  const panel = (): ReactElement => (
    <ConversationPanel
      conversationId={conversation}
      onOpenFile={(path) => {
        opened.push(path)
      }}
    />
  )
  const openPanel = () => {
    ;({ unmount } = render(panel()))
  }
  const openOnTab = async (_ctx: unknown, name: string) => {
    openPanel()
    await user.click(screen.getByRole('tab', { name }))
  }
  const tabsShown = (_ctx: unknown, ...names: string[]) => {
    expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(names)
  }
  const panelShows = async (_ctx: unknown, text: string) => {
    expect(await screen.findByText(text)).toBeVisible()
  }
  const toolsOf = (_ctx: unknown, table: Record<string, string>[]) => {
    backend.state.tools = table.map((row) => {
      const tool = row['tool'] ?? ''
      const level = row['level'] ?? ''
      const defaultLevel = row['default'] ?? ''
      return {
        tool,
        module: tool.includes('.') ? (tool.split('.')[0] ?? '') : '',
        level,
        defaultLevel,
        differs: level !== defaultLevel,
        allowed: (row['allowed'] ?? '').split(','),
        grantable: level !== 'forbidden' && row['once-only'] !== 'yes',
      }
    })
  }
  const setLevel = async (_ctx: unknown, tool: string, level: string) => {
    const group = await screen.findByRole('radiogroup', { name: `Level of ${tool}` })
    await user.click(within(group).getByRole('radio', { name: level }))
  }
  const scopes = () => {
    backend.state.scopes = [
      { id: 'default', name: 'Everything', default: true },
      { id: 's-project', name: 'Project', default: false },
    ]
  }
  const scopePicker = () => screen.findByRole('combobox', { name: 'Search scope' })
  const replaceInstructions = async (_ctx: unknown, text: string) => {
    const box = await screen.findByRole('textbox', { name: 'Instructions for this conversation' })
    await waitFor(() => {
      expect(box).toBeEnabled()
    })
    await user.clear(box)
    await user.type(box, text)
    await user.click(screen.getByRole('button', { name: 'Save' }))
  }
  const instructionsSaved = async (_ctx: unknown, id: string, text: string) => {
    await waitFor(() => {
      expect(backend.state.calls).toEqual([`instructions ${id} ${text}`])
    })
  }

  Background(({ Given }) => {
    Given('the conversation {string}', (_ctx, id: string) => {
      conversation = id
    })
  })

  Scenario('the panel has four tabs and remembers the last one', ({ When, Then, And }) => {
    When('I open the conversation panel', openPanel)
    Then('the tabs {string}, {string}, {string} and {string} are shown', tabsShown)
    When('I choose the tab {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('tab', { name }))
    })
    And('I close and open the conversation panel again', () => {
      unmount()
      openPanel()
    })
    Then('the tab {string} is selected', (_ctx, name: string) => {
      expect(screen.getByRole('tab', { name })).toHaveAttribute('aria-selected', 'true')
    })
  })

  Scenario('without an active conversation the panel says so', ({ When, Then }) => {
    When('I open the conversation panel without a conversation', () => {
      conversation = undefined
      openPanel()
    })
    Then('the panel shows {string}', panelShows)
  })

  Scenario('the files written, then the attachments', ({ Given, And, When, Then }) => {
    Given(
      'the conversation wrote {string} and {string}, which no longer exists',
      (_ctx, present: string, missing: string) => {
        backend.state.files = [
          { path: present, exists: true },
          { path: missing, exists: false },
        ]
      },
    )
    And('the conversation has the attachment {string} of {int} bytes', (_ctx, name: string, size: number) => {
      backend.state.attachments = [{ id: 'a1', name, type: 'application/pdf', size }]
    })
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('the section {string} lists {string} and {string}', async (_ctx, section: string, a: string, b: string) => {
      const region = await screen.findByRole('region', { name: section })
      const items = within(region).getAllByRole('listitem')
      expect(items.map((item) => item.getAttribute('aria-label'))).toEqual([a, b])
    })
    And('{string} is shown as missing and cannot be opened', (_ctx, name: string) => {
      const item = screen.getByRole('listitem', { name })
      expect(within(item).getByText('Missing')).toBeVisible()
      expect(within(item).queryByRole('button')).toBeNull()
    })
    And('the section {string} lists {string} with {string}', (_ctx, section: string, name: string, size: string) => {
      const item = within(screen.getByRole('region', { name: section })).getByRole('listitem', { name })
      expect(within(item).getByText(size)).toBeVisible()
    })
    When('I click the file {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name: `Preview ${name}` }))
    })
    Then('the preview of {string} is opened', (_ctx, path: string) => {
      expect(opened).toEqual([path])
    })
  })

  Scenario('a conversation without files says so', ({ When, Then, And }) => {
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('the panel shows {string}', panelShows)
    And('the panel shows {string}', panelShows)
  })

  Scenario('choose the search scope, then go back to the default', ({ Given, When, Then }) => {
    Given('the scopes "Everything", the default, and "Project"', scopes)
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('the scope picker offers {string}, {string} and {string}', async (_ctx: unknown, ...names: string[]) => {
      const options = within(await scopePicker()).getAllByRole('option')
      expect(options.map((o) => o.textContent)).toEqual(names)
    })
    When('I choose the scope {string}', async (_ctx, name: string) => {
      await user.selectOptions(await scopePicker(), name)
    })
    Then('the scope of {string} is saved as {string}', async (_ctx, id: string, scope: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toEqual([`scope ${id} ${scope}`])
      })
    })
    When('I choose the scope "Use my default (Everything)"', async () => {
      await waitFor(async () => {
        expect(await scopePicker()).toHaveValue('s-project')
      })
      await user.selectOptions(await scopePicker(), 'Use my default (Everything)')
    })
    Then('the scope of "c1" is saved as ""', async () => {
      await waitFor(() => {
        expect(backend.state.calls.at(-1)).toEqual('scope c1 ')
      })
    })
  })

  Scenario('a deleted scope falls back to the default', ({ Given, And, When, Then }) => {
    Given('the scopes "Everything", the default, and "Project"', scopes)
    And('the conversation chose a scope deleted since', () => {
      backend.state.scope = 's-gone'
      backend.state.scopeMissing = true
    })
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('the panel shows {string}', panelShows)
    And('the scope picker shows {string}', async (_ctx, name: string) => {
      const picker = (await scopePicker()) as HTMLSelectElement
      expect(picker.selectedOptions[0]?.textContent).toBe(name)
    })
  })

  Scenario('the tools by module with their level', ({ Given, When, Then, And }) => {
    Given('the tools of the conversation', toolsOf)
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('{string} is listed under {string} at {string}', async (_ctx, tool: string, module: string, level: string) => {
      const region = await screen.findByRole('region', { name: module })
      const group = within(region).getByRole('radiogroup', { name: `Level of ${tool}` })
      expect(within(group).getByRole('radio', { name: level })).toHaveAttribute('aria-checked', 'true')
    })
    And('{string} is listed under {string} at {string}', (_ctx, tool: string, module: string, level: string) => {
      const group = within(screen.getByRole('region', { name: module })).getByRole('radiogroup', {
        name: `Level of ${tool}`,
      })
      expect(within(group).getByRole('radio', { name: level })).toHaveAttribute('aria-checked', 'true')
    })
    And('{string} is marked {string}', (_ctx, tool: string, mark: string) => {
      expect(within(screen.getByRole('listitem', { name: tool })).getByText(mark)).toBeVisible()
    })
    And('{string} is not marked', (_ctx, tool: string) => {
      expect(within(screen.getByRole('listitem', { name: tool })).queryByText(/^Your default/)).toBeNull()
    })
    And(
      'for {string} the levels {string} and {string} cannot be chosen',
      (_ctx, tool: string, a: string, b: string) => {
        const group = screen.getByRole('radiogroup', { name: `Level of ${tool}` })
        expect(within(group).getByRole('radio', { name: a })).toBeDisabled()
        expect(within(group).getByRole('radio', { name: b })).toBeDisabled()
        expect(within(group).getByRole('radio', { name: 'Forbidden' })).toBeEnabled()
      },
    )
    When('I set {string} to {string}', setLevel)
    Then('{string} of {string} is saved at {string}', async (_ctx, tool: string, id: string, level: string) => {
      await waitFor(() => {
        expect(backend.state.calls).toEqual([`level ${id} ${tool} ${level}`])
      })
    })
    When('I reset to my defaults', async () => {
      await user.click(screen.getByRole('button', { name: 'Reset to my defaults' }))
    })
    Then('the permissions of {string} are reset', async (_ctx, id: string) => {
      await waitFor(() => {
        expect(backend.state.calls.at(-1)).toBe(`reset ${id}`)
      })
    })
  })

  Scenario('a looser level is refused with its message', ({ Given, And, When, Then }) => {
    Given('the tools of the conversation', toolsOf)
    And(
      'the backend refuses the level with the code {string} for the rule {string}',
      (_ctx, code: string, pattern: string) => {
        backend.state.refuseLevel = { code, params: { pattern, tool: pattern } }
      },
    )
    When('I open the conversation panel on the tab {string}', openOnTab)
    And('I set {string} to {string}', setLevel)
    Then('the error {string} is shown', async (_ctx, text: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
    })
  })

  Scenario(
    'the dedicated "even when contaminated" permissions are listed apart, added and revoked',
    ({ Given, When, Then, And }) => {
      Given('the tools of the conversation', toolsOf)
      And('the conversation trusts {string} even when contaminated', (_ctx, tool: string) => {
        backend.state.grants = [{ tool }]
      })
      When('I open the conversation panel on the tab {string}', openOnTab)
      Then('the section {string} lists {string}', async (_ctx, name: string, tool: string) => {
        const region = await screen.findByRole('region', { name })
        expect(within(region).getByText(tool)).toBeVisible()
      })
      And('the tools offered for a dedicated permission are {string}', (_ctx, list: string) => {
        const options = within(screen.getByRole('combobox', { name: 'Choose a tool' }))
          .getAllByRole('option')
          .map((o) => o.textContent)
          .slice(1)
        expect(options).toEqual(list.split(', '))
      })
      When('I pick {string} and click {string}', async (_ctx, tool: string, button: string) => {
        await user.selectOptions(screen.getByRole('combobox', { name: 'Choose a tool' }), tool)
        await user.click(screen.getByRole('button', { name: button }))
      })
      Then('the dedicated permissions of {string} are saved as {string}', async (_ctx, id: string, list: string) => {
        await waitFor(() => {
          expect(backend.state.calls.at(-1)).toBe(`grants ${id} ${list}`)
        })
      })
      When('I click {string}', async (_ctx, button: string) => {
        await user.click(await screen.findByRole('button', { name: button }))
      })
      Then('only {string} is left in the dedicated permissions of {string}', async (_ctx, list: string, id: string) => {
        await waitFor(() => {
          expect(backend.state.calls.at(-1)).toBe(`grants ${id} ${list}`)
        })
      })
    },
  )

  Scenario('the instructions of the conversation are saved', ({ Given, When, Then, And }) => {
    Given('the instructions of the conversation are {string}', (_ctx, text: string) => {
      backend.state.instructions = text
    })
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('the instructions read {string}', async (_ctx, text: string) => {
      const box = await screen.findByRole('textbox', { name: 'Instructions for this conversation' })
      await waitFor(() => {
        expect(box).toHaveValue(text)
      })
    })
    And('the panel shows {string}', panelShows)
    When('I replace the instructions with {string} and save', replaceInstructions)
    Then('the instructions of {string} are saved as {string}', instructionsSaved)
    And('the panel shows "Saved."', async () => {
      expect(await screen.findByRole('status')).toHaveTextContent('Saved.')
    })
  })

  Scenario('an incognito conversation shows the same tabs', ({ Given, When, Then }) => {
    Given('the incognito conversation {string}', (_ctx, id: string) => {
      conversation = id
    })
    When('I open the conversation panel on the tab {string}', openOnTab)
    Then('the tabs {string}, {string}, {string} and {string} are shown', tabsShown)
    When('I replace the instructions with {string} and save', replaceInstructions)
    Then('the instructions of {string} are saved as {string}', instructionsSaved)
  })

  Scenario('the panel is translated', ({ When, Then }) => {
    When('I open the conversation panel in {string}', () => {
      renderInLocale(panel(), 'fr')
    })
    Then('the tabs {string}, {string}, {string} and {string} are shown', tabsShown)
  })
})
