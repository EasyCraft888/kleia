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
