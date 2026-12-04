import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import type { Attachment, Turn } from '../model/thread'
import { UserTurn } from './UserTurn'

const attachment: Attachment = {
  id: 'a1',
  name: 'notes.md',
  mediaType: 'text/markdown',
  size: 12,
  kind: 'text',
  available: true,
}

const turn = (extra: Partial<Turn> = {}): Turn => ({
  role: 'user',
  text: 'Hello',
  toolCalls: [],
  parts: [],
  index: 0,
  ...extra,
})

const editing = async (props: { turn: Turn; noModel?: boolean }) => {
  const onEdit = vi.fn()
  renderInLocale(<UserTurn conversationId="c1" onEdit={onEdit} {...props} />, 'en')
  await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
  return onEdit
}

describe('the editor of a sent message (ADR 0090)', () => {
  it('cannot send a blank text when the message has no attachment', async () => {
    const onEdit = await editing({ turn: turn() })
    await userEvent.clear(screen.getByRole('textbox', { name: 'Edit your message' }))
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled()
    await userEvent.keyboard('{Enter}')
    expect(onEdit).not.toHaveBeenCalled()
  })

  it('sends a blank text when the message keeps an attachment, shown read-only', async () => {
    const onEdit = await editing({ turn: turn({ attachments: [attachment] }) })
    // The attachments stay as they are: no way to remove one from the editor.
    expect(screen.getByText('notes.md')).toBeVisible()
    expect(screen.queryByRole('button', { name: /remove/i })).toBeNull()
    await userEvent.clear(screen.getByRole('textbox', { name: 'Edit your message' }))
    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    expect(onEdit).toHaveBeenCalledWith('')
  })

  it('cannot send without a model', async () => {
    const onEdit = await editing({ turn: turn(), noModel: true })
    expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled()
    await userEvent.keyboard('{Enter}')
    expect(onEdit).not.toHaveBeenCalled()
  })

  it('cancels with its button and restores the text', async () => {
    const onEdit = await editing({ turn: turn() })
    await userEvent.type(screen.getByRole('textbox', { name: 'Edit your message' }), ' there')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onEdit).not.toHaveBeenCalled()
    expect(screen.queryByRole('textbox', { name: 'Edit your message' })).toBeNull()
    expect(screen.getByText('Hello')).toBeVisible()
  })

  it.each([
    ['its button', () => userEvent.click(screen.getByRole('button', { name: 'Cancel' }))],
    ['Escape', () => userEvent.keyboard('{Escape}')],
  ])('gives the focus back to Edit when cancelled with %s', async (_, cancel) => {
    await editing({ turn: turn() })
    expect(screen.getByRole('textbox', { name: 'Edit your message' })).toHaveFocus()
    await cancel()
    expect(screen.getByRole('button', { name: 'Edit' })).toHaveFocus()
  })

  it('is not offered without onEdit', () => {
    renderInLocale(<UserTurn conversationId="c1" turn={turn()} />, 'en')
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
  })
})
