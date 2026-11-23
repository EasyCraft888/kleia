import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const rejection = (code: string, params: Record<string, string> = {}) => new Error(code, { cause: { code, params } })

const backend = vi.hoisted(() => ({
  decision: 'undecided',
  declined: 0,
  set: [] as string[],
  unlockError: undefined as Error | undefined,
  lockNow: 0,
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/lockservice', () => ({
  State: () => Promise.resolve({ decision: backend.decision, factor: 'none', platform: 'none' }),
  Language: () => Promise.resolve(''),
  Decline: () => {
    backend.declined++
    backend.decision = 'open'
    return Promise.resolve()
  },
  SetPassphrase: (passphrase: string) => {
    backend.set.push(passphrase)
    backend.decision = 'locked'
    return Promise.resolve()
  },
  Unlock: () => (backend.unlockError === undefined ? Promise.resolve() : Promise.reject(backend.unlockError)),
  LockNow: () => {
    backend.lockNow++
    backend.decision = 'locked'
    return Promise.resolve()
  },
}))

import { FirstChoice, LockControl, LockProvider, LockSection, UnlockScreen, useLock } from './index'

/** Shows what the provider read, so a test sees the reread after an action. */
function Decision() {
  const { status } = useLock()
  return <output aria-label="decision">{status.kind === 'ready' ? status.state.decision : status.kind}</output>
}

const inProvider = (ui: React.ReactNode) =>
  render(
    <LockProvider>
      <Decision />
      {ui}
    </LockProvider>,
  )

const decision = () => screen.getByRole('status', { name: 'decision' })

beforeEach(() => {
  backend.decision = 'undecided'
  backend.declined = 0
  backend.set = []
  backend.unlockError = undefined
  backend.lockNow = 0
})

describe('FirstChoice', () => {
  it('leaves Kleia unlocked, then rereads the lock', async () => {
    const user = userEvent.setup()
    inProvider(<FirstChoice />)
    await user.click(await screen.findByRole('button', { name: 'Leave Kleia unlocked' }))
    await waitFor(() => {
      expect(decision()).toHaveTextContent('open')
    })
    expect(backend.declined).toBe(1)
    expect(backend.set).toEqual([])
  })

  it('sends nothing while the confirmation differs', async () => {
    const user = userEvent.setup()
    inProvider(<FirstChoice />)
    await user.type(await screen.findByLabelText('Passphrase'), 'correct horse')
    await user.type(screen.getByLabelText('Confirm the passphrase'), 'correct hose')
    await user.click(screen.getByRole('button', { name: 'Set a passphrase' }))
    expect(screen.getByRole('alert')).toHaveTextContent('The two passphrases differ.')
    expect(backend.set).toEqual([])
  })

  it('sets the passphrase once confirmed; Kleia is then locked', async () => {
    const user = userEvent.setup()
    inProvider(<FirstChoice />)
    await user.type(await screen.findByLabelText('Passphrase'), 'correct horse')
    await user.type(screen.getByLabelText('Confirm the passphrase'), 'correct horse')
    await user.click(screen.getByRole('button', { name: 'Set a passphrase' }))
    await waitFor(() => {
      expect(decision()).toHaveTextContent('locked')
    })
    expect(backend.set).toEqual(['correct horse'])
  })
})

describe('UnlockScreen', () => {
  it('shows why an attempt was refused', async () => {
    backend.decision = 'locked'
    backend.unlockError = rejection('lock.passphrase_wrong')
    const user = userEvent.setup()
    inProvider(<UnlockScreen />)
    await user.type(screen.getByLabelText('Passphrase'), 'wrong guess{Enter}')
    expect(await screen.findByRole('alert')).toHaveTextContent('Wrong passphrase.')
    expect(screen.getByRole('button', { name: 'Unlock' })).toBeEnabled()
  })
})

describe('LockControl and LockSection', () => {
  it('render nothing outside the lock gate', () => {
    const { container } = render(
      <>
        <LockControl />
        <LockSection />
      </>,
    )
    expect(container).toBeEmptyDOMElement()
  })

  it('offer nothing while the lock is not read', () => {
    backend.decision = 'undecided'
    inProvider(
      <>
        <LockControl />
        <LockSection />
      </>,
    )
    expect(screen.queryByRole('button', { name: 'Lock Kleia' })).toBeNull()
    expect(screen.queryByRole('form')).toBeNull()
  })

  it('locks from the control', async () => {
    backend.decision = 'unlocked'
    const user = userEvent.setup()
    inProvider(<LockControl />)
    await user.click(await screen.findByRole('button', { name: 'Lock Kleia' }))
    await waitFor(() => {
      expect(decision()).toHaveTextContent('locked')
    })
    expect(backend.lockNow).toBe(1)
  })
})

describe('useLock', () => {
  it('needs a LockProvider', () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    expect(() => render(<Decision />)).toThrow('useLock outside a LockProvider')
  })
})
