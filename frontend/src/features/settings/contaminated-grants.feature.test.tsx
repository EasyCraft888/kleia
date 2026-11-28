import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { GrantView } from './api/settings'
import { PermissionsSection } from './components/PermissionsSection'

const feature = await loadFeature('./contaminated-grants.feature')

const tools = ['email.send', 'files.write', 'notes.create']

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  let grants: GrantView[] = []
  const saved: GrantView[][] = []
  BeforeEachScenario(() => {
    grants = []
    saved.length = 0
  })
  const section = (): ReactElement => (
    <PermissionsSection
      rules={[]}
      onSave={() => Promise.resolve(true)}
      grants={grants}
      tools={tools}
      onSaveGrants={(next) => {
        saved.push(next)
        return Promise.resolve(true)
      }}
    />
  )
  const trusting = (_ctx: unknown, tool: string, bound: string) => {
    grants = [{ tool, recipients: [bound] }]
  }
  const trustingNone = () => {
    grants = []
  }
  const open = () => {
    render(section())
  }

  Scenario('the dedicated permissions are listed apart from the rules', ({ Given, When, Then }) => {
    Given('the settings trust {string} even when contaminated, only within {string}', trusting)
    When('I open Settings › Permissions', open)
    Then(
      'the section {string} lists {string} only within {string}',
      (_ctx, name: string, tool: string, bound: string) => {
        const region = screen.getByRole('region', { name })
        expect(region).toHaveTextContent(tool)
        expect(region).toHaveTextContent(`Only within: ${bound}`)
      },
    )
  })

  Scenario('add a dedicated permission by picking a tool', ({ Given, When, And, Then }) => {
    Given('the settings trust no tool even when contaminated', trustingNone)
    When('I open Settings › Permissions', open)
    And('I pick {string} and click {string}', async (_ctx, tool: string, button: string) => {
      await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Choose a tool' }), tool)
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('the dedicated permissions saved are {string}', async (_ctx, tool: string) => {
      await waitFor(() => {
        expect(saved).toEqual([[{ tool }]])
      })
    })
  })

  Scenario('revoke a dedicated permission', ({ Given, When, And, Then }) => {
    Given('the settings trust {string} even when contaminated, only within {string}', trusting)
    When('I open Settings › Permissions', open)
    And('I click {string}', async (_ctx, button: string) => {
      await userEvent.click(screen.getByRole('button', { name: button }))
    })
    Then('no dedicated permission is saved any more', () => {
      expect(saved).toEqual([[]])
    })
  })

  Scenario('the section is translated', ({ Given, When, Then }) => {
    Given('the settings trust no tool even when contaminated', trustingNone)
    When('I open Settings › Permissions in "fr"', () => {
      renderInLocale(section(), 'fr')
    })
    Then('the section {string} says {string}', (_ctx, name: string, text: string) => {
      expect(within(screen.getByRole('region', { name })).getByText(text)).toBeVisible()
    })
  })
})
