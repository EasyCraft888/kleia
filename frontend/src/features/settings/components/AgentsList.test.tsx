import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import en from '@/shared/i18n/locales/en.json'
import { renderInLocale } from '@/shared/i18n/testing'
import type { AgentProfileView } from '../api/settings'
import { AgentsList } from './AgentsList'

const mine = {
  name: 'digest',
  description: 'Digests.',
  standard: false,
  enabled: true,
  tools: [],
  model: '',
  prompt: 'Go.',
}
const draft = (): Promise<AgentProfileView> => new Promise(() => undefined)

describe('"Write with help" in the agent editor (E39-4)', () => {
  const list = () => {
    renderInLocale(
      <AgentsList
        agents={[mine]}
        onToggle={() => Promise.resolve(true)}
        onSaveAgent={() => Promise.resolve(undefined)}
        onDraftAgent={draft}
      />,
      'en',
    )
  }

  it('is offered for a new agent', async () => {
    list()
    await userEvent.click(screen.getByRole('button', { name: en.settings.subagents.newAgent }))
    expect(screen.getByRole('button', { name: en.settings.subagents.writeWithHelp })).toBeInTheDocument()
  })

  it('is not offered when editing one of the user agents', async () => {
    list()
    await userEvent.click(
      screen.getByRole('button', { name: en.settings.subagents.edit.replace('{{name}}', 'digest') }),
    )
    expect(screen.getByRole('textbox', { name: en.settings.subagents.name })).toHaveValue('digest')
    expect(screen.queryByRole('button', { name: en.settings.subagents.writeWithHelp })).toBeNull()
  })

  it('keeps Draft disabled while the description is blank', async () => {
    list()
    await userEvent.click(screen.getByRole('button', { name: en.settings.subagents.newAgent }))
    await userEvent.click(screen.getByRole('button', { name: en.settings.subagents.writeWithHelp }))
    await userEvent.type(await screen.findByRole('textbox', { name: en.settings.subagents.describeAgent }), '   ')
    expect(screen.getByRole('button', { name: en.settings.subagents.draft })).toBeDisabled()
  })
})
