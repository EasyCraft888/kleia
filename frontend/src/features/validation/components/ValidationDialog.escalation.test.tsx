import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { TooltipProvider } from '@/shared/ui/tooltip'
import type { Answer, PendingApproval } from '../api/approvals'
import { ValidationDialog } from './ValidationDialog'

const BESIDE = 'Write a new file beside it'

function escalated(tool: string, escalations: string[], details: Record<string, string>): PendingApproval {
  return {
    id: 'a1',
    conversation: 'c1',
    requestedAt: '2026-12-03T09:20:00Z',
    tool,
    args: { artifact: 'f3a9c2e1', content: '<button onclick="add()">Add</button>' },
    chain: ['agent:agent'],
    reason: 'contaminated',
    contaminated: true,
    scopes: ['once'],
    escalations,
    details,
  }
}

function show(approval: PendingApproval): Answer[] {
  const answers: Answer[] = []
  render(
    <TooltipProvider>
      <ValidationDialog
        queue={[approval]}
        onAnswer={(_id, answer) => {
          answers.push(answer)
        }}
      />
    </TooltipProvider>,
  )
  return answers
}

describe('ValidationDialog, escalated pages', () => {
  it('offers no page beside a change escalated for its script alone', () => {
    show(
      escalated('artifact.update', ['artifact.page_has_script', 'artifact.conversation_contaminated'], {
        script: 'onclick',
      }),
    )
    expect(screen.queryByRole('button', { name: BESIDE })).toBeNull()
    expect(screen.getByRole('dialog')).not.toHaveTextContent('File:')
  })

  it('offers it with every reason, the file and the script named', async () => {
    const answers = show(
      escalated(
        'artifact.update',
        ['artifact.edited_outside', 'artifact.page_has_script', 'artifact.conversation_contaminated'],
        { file: 'budget.html', script: 'onclick' },
      ),
    )
    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveTextContent('File: budget.html')
    expect(dialog).toHaveTextContent('Script found: onclick')
    await userEvent.click(screen.getByRole('button', { name: BESIDE }))
    expect(answers).toEqual([
      {
        verdict: 'approved',
        scope: 'once',
        editedArgs: { artifact: 'f3a9c2e1', content: '<button onclick="add()">Add</button>', beside: true },
      },
    ])
  })
})
