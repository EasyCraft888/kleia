import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n } from '@/shared/i18n'

const backend = vi.hoisted(() => ({
  state: [] as (() => Promise<unknown>)[],
  language: '',
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice', () => ({
  State: () => (backend.state.shift() ?? (() => Promise.resolve({ decision: 'open' })))(),
  Language: () => Promise.resolve(backend.language),
}))

import { LockGate } from './LockGate'

const rejected = () => Promise.reject(new Error('internal', { cause: { code: 'internal', params: {} } }))

beforeEach(async () => {
  backend.state = []
  backend.language = ''
  await i18n.changeLanguage('en')
})

describe('LockGate', () => {
  it('shows nothing of the app until the lock is read', () => {
    backend.state = [() => new Promise(() => undefined)]
    render(
      <LockGate>
        <p>the shell</p>
      </LockGate>,
    )
    expect(screen.queryByText('the shell')).toBeNull()
  })

  it('fails closed when the lock cannot be read, then retries', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    backend.state = [rejected, () => Promise.resolve({ decision: 'unlocked', factor: 'none', platform: 'none' })]
    const user = userEvent.setup()
    render(
      <LockGate>
        <p>the shell</p>
      </LockGate>,
    )
    expect(await screen.findByRole('heading', { name: 'Kleia could not read its lock' })).toBeVisible()
    expect(screen.getByRole('alert')).toBeVisible()
    expect(screen.queryByText('the shell')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('the shell')).toBeVisible()
  })

  it('shows the unlock screen in the language override', async () => {
    backend.language = 'fr'
    backend.state = [() => Promise.resolve({ decision: 'locked', factor: 'none', platform: 'none' })]
    render(
      <LockGate>
        <p>the shell</p>
      </LockGate>,
    )
    expect(await screen.findByRole('button', { name: 'Déverrouiller' })).toBeVisible()
    expect(screen.queryByText('the shell')).toBeNull()
  })
})
