import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { Composer, type SkillOption } from './components/Composer'

const feature = await loadFeature('./skill-invoke.feature')

describeFeature(feature, ({ Background, BeforeEachScenario, Scenario }) => {
  let user: UserEvent
  // Mock calls are cleared between steps: the sends are recorded here.
  let sends: [string, string | undefined][] = []
  // The composer sends the attachments too (E17-4): none here.
  const onSend = (text: string, _attachments: unknown[], skill?: string) => {
    sends.push([text, skill])
    return Promise.resolve(true)
  }
  let skills: SkillOption[] = []
  let rendered = false

  BeforeEachScenario(() => {
    user = userEvent.setup()
    sends = []
    rendered = false
  })
  const render = () => {
    if (!rendered) {
      rendered = true
      renderInLocale(
        <Composer running={false} progress={undefined} skills={skills} onSend={onSend} onStop={() => undefined} />,
        'en',
      )
    }
  }

  const composer = () => screen.getByRole('textbox', { name: 'Message to the assistant' })
  const field = () => screen.queryByRole('combobox') ?? composer()
  const type = async (_ctx: unknown, text: string) => {
    render()
    await user.click(field())
    await user.keyboard(text.replaceAll('{', '{{').replaceAll('[', '[['))
  }
  const press = async (_ctx: unknown, key: string) => {
    await user.keyboard(`{${key}}`)
  }
  const writeAndSend = async (ctx: unknown, text: string) => {
    await type(ctx, text)
    await user.keyboard('{Enter}')
  }
  const sentWithout = (_ctx: unknown, text: string) => {
    expect(sends.at(-1)).toEqual([text, undefined])
  }

  Background(({ Given }) => {
    Given('the enabled skills are {string}', (_ctx, names: string) => {
      skills = names.split(', ').map((name) => ({ name, description: `About ${name}` }))
    })
  })

  Scenario('"/" lists the enabled skills, filtered as the user types', ({ When, Then }) => {
    When('the user types {string} in the composer', type)
    Then('the skill menu offers {string}', (_ctx, names: string) => {
      const options = screen.getAllByRole('option').map((o) => o.textContent.split('About')[0])
      expect(options.join(', ')).toBe(
        names
          .split(', ')
          .map((n) => `/${n}`)
          .join(', '),
      )
    })
  })

  Scenario('choose a skill with the keyboard and send', ({ When, Then, And }) => {
    When('the user types {string} in the composer', type)
    And('the user presses {string} then {string}', async (_ctx, a: string, b: string) => {
      await user.keyboard(`{${a}}{${b}}`)
    })
    Then('the composer shows the chip {string}', (_ctx, text: string) => {
      expect(screen.getByText(text)).toBeVisible()
    })
    When('the user writes {string} and sends it', writeAndSend)
    Then('the message {string} is sent with the skill {string}', (_ctx, text: string, skill: string) => {
      expect(sends.at(-1)).toEqual([text, skill])
    })
    And('the composer shows no chip', () => {
      expect(screen.queryByText(/^Skill /)).toBeNull()
    })
  })

  Scenario('a disabled skill is never offered', ({ When, Then }) => {
    When('the user types {string} in the composer', type)
    Then('no skill menu is shown', () => {
      expect(screen.queryByRole('listbox')).toBeNull()
    })
  })

  Scenario('an unknown "/name" is sent as plain text', ({ When, Then, And }) => {
    When('the user types {string} in the composer', type)
    And('the user presses {string}', press)
    Then('the message {string} is sent without a skill', sentWithout)
  })

  Scenario('the chip can be removed', ({ When, Then, And }) => {
    When('the user types {string} in the composer', type)
    And('the user presses {string}', press)
    And('the user clicks {string}', async (_ctx, name: string) => {
      await user.click(screen.getByRole('button', { name }))
    })
    And('the user writes {string} and sends it', writeAndSend)
    Then('the message {string} is sent without a skill', sentWithout)
  })
})
