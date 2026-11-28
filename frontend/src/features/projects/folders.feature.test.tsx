import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { ProjectPage, SECTIONS } from './index'

// Kleia's side: the ProjectService binding (wails.ProjectService: Get,
// SetFolders, PickFolder, OutsideFolders) and the projects:changed event. Each step is a
// test: what the section saved is recorded here.
const backend = vi.hoisted(() => {
  const state = {
    folders: [] as string[],
    picked: '',
    // pending, when set, keeps the picker open until it is called.
    pending: undefined as ((folder: string) => void) | undefined,
    holdPicker: false,
    outside: [] as string[],
    refused: new Map<string, string>(),
    saved: [] as string[][],
  }
  const row = () => ({
    id: 'p1',
    name: 'Acme',
    archived: false,
    scope: '',
    folders: state.folders.length === 0 ? null : [...state.folders],
    instructions: '',
    provider: '',
    model: '',
    createdAt: '2026-11-27T09:00:00Z',
    updatedAt: '2026-11-27T09:00:00Z',
  })
  return {
    state,
    service: {
      Get: () => Promise.resolve(row()),
      PickFolder: () =>
        state.holdPicker
          ? new Promise<string>((resolve) => {
              state.pending = resolve
            })
          : Promise.resolve(state.picked),
      OutsideFolders: () => Promise.resolve(state.folders.filter((f) => state.outside.includes(f))),
      SetFolders: (_id: string, folders: string[]) => {
        state.saved.push([...folders])
        for (const folder of folders) {
          const code = state.refused.get(folder)
          if (code !== undefined) {
            return Promise.reject(new Error(code, { cause: { code, params: { folder } } }))
          }
        }
        state.folders = [...folders]
        return Promise.resolve(row())
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/projectservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wailsio/runtime')>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./folders.feature')

/** "a" / "a" and "b" → the paths. */
function paths(list: string): string[] {
  return list.split('"').filter((part) => part.trim() !== '' && part.trim() !== 'and')
}

async function open() {
  const folders = SECTIONS.filter((s) => s.id === 'folders')
  if (folders.length === 0) {
    throw new Error('no "folders" section in SECTIONS')
  }
  renderInLocale(<ProjectPage projectId="p1" sections={folders} />, 'en')
  await screen.findByRole('region', { name: 'Working folders' })
}

function section(): HTMLElement {
  return screen.getByRole('region', { name: 'Working folders' })
}

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.folders = []
    backend.state.picked = ''
    backend.state.pending = undefined
    backend.state.holdPicker = false
    backend.state.outside = []
    backend.state.refused.clear()
    backend.state.saved = []
    user = userEvent.setup()
  })

  const worksIn = (_ctx: unknown, list: string) => {
    backend.state.folders = paths(`"${list}"`)
  }
  const add = async (_ctx: unknown, folder: string) => {
    backend.state.picked = folder
    await user.click(within(section()).getByRole('button', { name: 'Add a folder…' }))
  }
  const lists = async (_ctx: unknown, list: string) => {
    const want = paths(`"${list}"`)
    await waitFor(() => {
      const shown = within(section())
        .getAllByRole('listitem')
        .map((item) => item.textContent)
      expect(shown).toEqual(want)
    })
  }
  const saved = async (_ctx: unknown, list: string) => {
    await waitFor(() => {
      expect(backend.state.saved.at(-1)).toEqual(paths(`"${list}"`))
    })
  }

  Scenario('a project without working folders says the files tools are not narrowed', ({ Given, When, Then }) => {
    Given('the project "Acme" has no working folder', () => {
      backend.state.folders = []
    })
    When('the user opens the project "Acme"', open)
    Then('the section "Working folders" says {string}', (_ctx, text: string) => {
      expect(within(section()).getByText(text)).toBeTruthy()
    })
  })

  Scenario('a folder chosen with the picker is added to the working folders', ({ Given, And, When, Then }) => {
    Given('the project "Acme" works in "/Users/claire/Work/acme"', () => {
      worksIn(undefined, '/Users/claire/Work/acme')
    })
    And('the user opened the project "Acme"', open)
    When('the user adds the folder {string} with the picker', add)
    Then('the working folders "/Users/claire/Work/acme" and "/Users/claire/Work/clients" are saved', async () => {
      await saved(undefined, '/Users/claire/Work/acme" and "/Users/claire/Work/clients')
    })
    And('the section "Working folders" lists "/Users/claire/Work/acme" and "/Users/claire/Work/clients"', async () => {
      await lists(undefined, '/Users/claire/Work/acme" and "/Users/claire/Work/clients')
    })
  })

  Scenario('removing a working folder saves the list without it', ({ Given, And, When, Then }) => {
    Given('the project "Acme" works in "/Users/claire/Work/acme" and "/Users/claire/Work/clients"', () => {
      worksIn(undefined, '/Users/claire/Work/acme" and "/Users/claire/Work/clients')
    })
    And('the user opened the project "Acme"', open)
    When('the user removes the working folder {string}', async (_ctx, folder: string) => {
      await user.click(within(section()).getByRole('button', { name: `Remove ${folder}` }))
    })
    Then('the working folders {string} are saved', saved)
  })

  Scenario("a folder outside the allowed folders is refused in the user's language", ({ Given, And, When, Then }) => {
    Given('the project "Acme" works in {string}', worksIn)
    And('Kleia refuses the folder {string} as not allowed', (_ctx, folder: string) => {
      backend.state.refused.set(folder, 'project.folder_not_allowed')
    })
    And('the user opened the project "Acme"', open)
    When('the user adds the folder {string} with the picker', add)
    Then('the message {string} is shown', async (_ctx, text: string) => {
      expect(await within(section()).findByText(text)).toBeTruthy()
    })
    And('the section "Working folders" lists {string}', lists)
  })
  Scenario(
    'a saved folder no longer inside the allowed folders is marked, so the user removes it',
    ({ Given, And, When, Then }) => {
      Given('the project "Acme" works in "/Users/claire/Work/acme" and "/Users/claire/Old"', () => {
        worksIn(undefined, '/Users/claire/Work/acme" and "/Users/claire/Old')
      })
      And('{string} is no longer inside the folders the user allows', (_ctx, folder: string) => {
        backend.state.outside = [folder]
      })
      When('the user opens the project "Acme"', open)
      Then('the working folder {string} is marked {string}', async (_ctx, folder: string, mark: string) => {
        const item = within(section()).getByText(folder).closest('li')
        if (item === null) throw new Error(`no item for ${folder}`)
        expect(await within(item).findByText(mark)).toBeTruthy()
      })
      And('the working folder {string} is not marked', (_ctx, folder: string) => {
        const item = within(section()).getByText(folder).closest('li')
        expect(item?.textContent).toBe(folder)
      })
    },
  )

  Scenario('while the folder picker is open, a second one cannot be opened', ({ Given, And, When, Then }) => {
    const addButton = () => within(section()).getByRole('button', { name: 'Add a folder…' })
    Given('the project "Acme" has no working folder', () => {
      backend.state.folders = []
    })
    And('the user opened the project "Acme"', open)
    When('the user clicks "Add a folder…" and the picker stays open', async () => {
      backend.state.holdPicker = true
      await user.click(addButton())
    })
    Then('the button "Add a folder…" is disabled', async () => {
      await waitFor(() => {
        expect(addButton()).toHaveProperty('disabled', true)
      })
    })
    When('the user cancels the picker', () => {
      backend.state.pending?.('')
    })
    Then('the button "Add a folder…" is enabled again', async () => {
      await waitFor(() => {
        expect(addButton()).toHaveProperty('disabled', false)
      })
      expect(backend.state.saved).toEqual([])
    })
  })
})
