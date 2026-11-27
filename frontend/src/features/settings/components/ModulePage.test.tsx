import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import en from '@/shared/i18n/locales/en.json'
import { renderInLocale } from '@/shared/i18n/testing'
import type { ModuleView } from '../api/settings'
import { ModulePage } from './ModulePage'

function page(over: Partial<ModuleView>) {
  const module: ModuleView = {
    id: 'gh',
    schema: { type: 'object', properties: {} },
    config: {},
    enabled: false,
    ...over,
  }
  renderInLocale(
    <ModulePage module={module} onSave={() => Promise.resolve(undefined)} onAccountsChanged={() => undefined} />,
    'en',
  )
}

describe('ModulePage of a privileged module (E13-1)', () => {
  it('says it runs programs, and which are not installed', () => {
    page({ privileged: true, programs: [{ name: 'gh', installed: false }, { name: 'git', installed: true }] })
    expect(screen.getByText(en.settings.modules.privileged)).toBeInTheDocument()
    expect(screen.getByText(en.settings.modules.programMissing.replace('{{program}}', 'gh'))).toBeInTheDocument()
    expect(screen.getByText(en.settings.modules.programInstalled.replace('{{program}}', 'git'))).toBeInTheDocument()
  })

  it('says nothing of programs for a plain module', () => {
    page({ id: 'memory' })
    expect(screen.queryByText(en.settings.modules.privileged)).not.toBeInTheDocument()
    expect(screen.queryByRole('list', { name: en.settings.modules.programs })).not.toBeInTheDocument()
  })
})

describe('ModulePage of a module whose kinds are added elsewhere (E29-2)', () => {
  const kind = { schema: { type: 'object', properties: {} }, available: false }

  it('lists its accounts but offers no new one', () => {
    page({
      id: 'calendar',
      accountKinds: { google: kind },
      accounts: [{ id: 'perso', kind: 'google', config: { address: 'alice@gmail.test' } }],
    })
    expect(screen.getByText('perso')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: en.settings.accounts.add })).not.toBeInTheDocument()
  })

  it('offers a new account when a kind is available', () => {
    page({ id: 'calendar', accountKinds: { google: kind, ics: { ...kind, available: true } } })
    expect(screen.getByRole('button', { name: en.settings.accounts.add })).toBeInTheDocument()
  })
})
