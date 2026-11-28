import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { SkillsSection } from './index'

interface FileText {
  path: string
  content: string
}
interface Draft {
  name: string
  description: string
  version: string
  instructions: string
  files: FileText[]
}

// Kleia's side: the SkillsService binding.
const backend = vi.hoisted(() => {
  const view = (d: { name: string; description: string }) => ({
    name: d.name,
    description: d.description,
    version: '',
    enabled: true,
    origin: 'created',
    source: '',
    importedAt: '',
    allowedTools: [],
    resources: [],
  })
  const state = {
    skills: new Map<string, Draft>(),
    saves: [] as { original: string; draft: Draft }[],
    failure: undefined as { code: string; field: string } | undefined,
  }
  return {
    state,
    service: {
      List: () => Promise.resolve([...state.skills.values()].map(view)),
      Get: (name: string) => {
        const d = state.skills.get(name)
        return d === undefined
          ? Promise.reject(new Error('skills.not_found', { cause: { code: 'skills.not_found', params: { name } } }))
          : Promise.resolve({ ...view(d), instructions: d.instructions, files: d.files })
      },
      Save: (original: string, draft: Draft) => {
        state.saves.push({ original, draft })
        if (state.failure !== undefined) {
          const { code, field } = state.failure
          return Promise.reject(new Error(code, { cause: { code, params: { field } } }))
        }
        state.skills.delete(original)
        state.skills.set(draft.name, draft)
        return Promise.resolve(view(draft))
      },
      SetEnabled: () => Promise.resolve(),
      Delete: () => Promise.resolve(),
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/skillsservice', () => backend.service)
vi.mock('@wailsio/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  Events: { On: () => () => undefined },
}))

const feature = await loadFeature('./skill-editor.feature')

const form = () => screen.getByRole('dialog')

describeFeature(feature, ({ BeforeEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    backend.state.skills.clear()
    backend.state.saves = []
    backend.state.failure = undefined
    user = userEvent.setup()
  })

  const noSkill = () => {
    backend.state.skills.clear()
  }
  const open = () => {
    renderInLocale(<SkillsSection />, 'en')
  }
  const click = async (_ctx: unknown, name: string) => {
    await user.click(await screen.findByRole('button', { name }))
  }
  const fill = async (_ctx: unknown, name: string, description: string, doc: string) => {
    const f = within(await screen.findByRole('dialog'))
    await user.type(f.getByLabelText('Name'), name)
    if (description !== '') {
      await user.type(f.getByLabelText('Description'), description)
    }
    await user.click(f.getByLabelText('Instructions'))
    await user.paste(doc)
  }
  const save = async () => {
    await user.click(within(form()).getByRole('button', { name: 'Save' }))
  }
  const lastSave = async () => {
    await waitFor(() => {
      expect(backend.state.saves.length).toBeGreaterThan(0)
    })
    const last = backend.state.saves.at(-1)
    if (last === undefined) {
      throw new Error('no save')
    }
    return last
  }

  Scenario('create a skill with a resource file', ({ Given, When, Then, And }) => {
    Given('Kleia holds no skill', noSkill)
    And('the user opened the skills', open)
    When('the user clicks {string}', click)
    And(
      'the user fills the name {string}, the description {string} and the instructions:',
      (ctx, name: string, description: string, doc: string) => fill(ctx, name, description, doc),
    )
    And('the user adds the file {string} reading {string}', async (_ctx, path: string, content: string) => {
      await user.upload(screen.getByTestId('skill-files'), new File([content], path, { type: 'text/markdown' }))
      expect(await within(form()).findByText(path)).toBeVisible()
    })
    And('the user saves the skill', save)
    Then(
      'Kleia was asked to create the skill {string} with those instructions and the files {string}',
      async (_ctx, name: string, files: string) => {
        const { original, draft } = await lastSave()
        expect(original).toBe('')
        expect(draft.name).toBe(name)
        expect(draft.instructions).toBe('List the open tasks.\nThen the notes of the week.')
        expect(draft.files.map((f) => f.path).join(', ')).toBe(files)
        expect(draft.files[0]?.content).toBe('# Week {n}')
      },
    )
    And('the list shows the skill {string}', async (_ctx, name: string) => {
      expect(await screen.findByRole('switch', { name: `Enable the skill ${name}` })).toBeVisible()
      expect(screen.queryByRole('dialog')).toBeNull()
    })
  })

  Scenario('edit a skill', ({ Given, When, Then, And }) => {
    Given(
      'Kleia holds the skill {string} described {string} with the instructions {string} and the file {string}',
      (_ctx, name: string, description: string, instructions: string, path: string) => {
        backend.state.skills.set(name, {
          name,
          description,
          version: '',
          instructions,
          files: [{ path, content: 'x' }],
        })
      },
    )
    And('the user opened the skills', open)
    When('the user clicks {string}', click)
    Then(
      'the form shows the description {string} and the instructions {string}',
      async (_ctx, description: string, instructions: string) => {
        const f = within(await screen.findByRole('dialog'))
        await waitFor(() => {
          expect(f.getByLabelText('Description')).toHaveValue(description)
        })
        expect(f.getByLabelText('Instructions')).toHaveValue(instructions)
      },
    )
    When('the user replaces the description with {string}', async (_ctx, text: string) => {
      const field = within(form()).getByLabelText('Description')
      await user.clear(field)
      await user.type(field, text)
    })
    And('the user saves the skill', save)
    Then(
      'Kleia was asked to replace the skill {string} with the description {string} and the files {string}',
      async (_ctx, name: string, description: string, files: string) => {
        const { original, draft } = await lastSave()
        expect(original).toBe(name)
        expect(draft.description).toBe(description)
        expect(draft.files.map((f) => f.path).join(', ')).toBe(files)
      },
    )
  })

  Scenario('a refusal is shown next to its field', ({ Given, When, Then, And }) => {
    Given('Kleia holds no skill', noSkill)
    And('saving a skill fails with the code {string} for the field {string}', (_ctx, code: string, field: string) => {
      backend.state.failure = { code, field }
    })
    And('the user opened the skills', open)
    When('the user clicks {string}', click)
    And(
      'the user fills the name {string}, the description {string} and the instructions:',
      (ctx, name: string, description: string, doc: string) => fill(ctx, name, description, doc),
    )
    And('the user saves the skill', save)
    Then('the error {string} is shown under the field {string}', async (_ctx, message: string, label: string) => {
      const alert = await within(form()).findByRole('alert')
      expect(alert).toHaveTextContent(message)
      const field = within(form()).getByLabelText(label)
      expect(field.parentElement?.contains(alert)).toBe(true)
    })
    And('the form is still open', () => {
      expect(form()).toBeVisible()
    })
  })
})
