import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { WaitLine } from './WaitLine'

const wait = (args: unknown) => ({ id: 'w', name: 'core.subagent_wait', args, status: 'running' as const })

describe('the wait for sub-agents', () => {
  it('is a plain line naming the sub-agents, in the language of the interface', () => {
    renderInLocale(<WaitLine call={wait({ names: ['minutes', 'budget'] })} />, 'en')
    expect(screen.getByText('Waiting for minutes and budget')).toBeVisible()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('names no one when it waits for every sub-agent', () => {
    renderInLocale(<WaitLine call={wait({})} />, 'fr')
    expect(screen.getByText('En attente des sous-agents')).toBeVisible()
  })
})
