import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { Composer } from './Composer'

const recorder = vi.hoisted(() => ({ cancelled: 0, stopped: 0 }))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/speechmodelservice', () => ({
  Missing: () => Promise.resolve(null),
  Download: () => Promise.resolve(),
  CancelDownload: () => Promise.resolve(true),
}))
vi.mock('../api/recorder', () => ({
  startRecording: () =>
    Promise.resolve({
      stop: () => {
        recorder.stopped++
        return new Promise(() => undefined)
      },
      cancel: () => {
        recorder.cancelled++
      },
    }),
}))

describe('Esc in the composer while dictating', () => {
  it('closes the "/" skill menu first, and the recording goes on; the next Esc cancels it', async () => {
    const user = userEvent.setup()
    renderInLocale(
      <Composer
        running={false}
        progress={undefined}
        skills={[{ name: 'summarize', description: 'About summarize' }]}
        onSend={() => Promise.resolve(true)}
        onStop={() => undefined}
      />,
      'en',
    )
    await user.click(screen.getByRole('button', { name: 'Dictate' }))
    await screen.findByRole('button', { name: 'Stop dictation' })
    await user.click(screen.getByRole('textbox', { name: 'Message to the assistant' }))
    await user.keyboard('/')
    expect(screen.getByRole('listbox', { name: 'Skills' })).toBeVisible()

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(screen.getByRole('button', { name: 'Stop dictation' })).toBeEnabled()
    expect(recorder.cancelled).toBe(0)

    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Stop dictation' })).toBeNull()
    })
    expect(recorder.cancelled).toBe(1)
    expect(recorder.stopped).toBe(0)
  })
})
