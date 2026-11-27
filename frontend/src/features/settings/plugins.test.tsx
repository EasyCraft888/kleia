import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { changeLanguage } from '@/shared/i18n'
import en from '@/shared/i18n/locales/en.json'
import { SettingsView } from './components/SettingsView'
import type { InstallPreview, InstalledPlugin } from './api/plugins'

const plugins = vi.hoisted(() => {
  const installed: InstalledPlugin[] = [{ id: 'weather', enabled: true }]
  const preview: InstallPreview = {
    id: 'weather',
    class: 'local',
    accepted: false,
    tools: ['local.weather.forecast'],
    moduleTools: ['notes.list'],
    dependencies: [],
    dependencyTools: [],
  }
  return { installed, preview }
})

vi.mock('./api/plugins', () => ({
  listInstalled: () => Promise.resolve(plugins.installed),
  previewInstall: () => Promise.resolve(plugins.preview),
  acceptInstall: () => Promise.resolve(),
  cancelInstall: () => Promise.resolve(),
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => ({
  Get: () =>
    Promise.resolve({
      providers: [],
      defaultModel: '',
      permissions: [],
      allowedFolders: [],
      notifications: { native: true, sources: {} },
      budget: { monthlyLimit: 0, currency: 'EUR' },
      language: 'en',
      safeMode: false,
    }),
  Modules: () => Promise.resolve([]),
}))
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => ({
  List: () => Promise.resolve([]),
}))

async function openDialog() {
  render(<SettingsView />)
  const nav = await screen.findByRole('navigation', { name: en.settings.navigation })
  await userEvent.click(within(nav).getByRole('button', { name: en.settings.section.plugins }))
  await screen.findByRole('heading', { level: 2, name: en.settings.section.plugins })
  await userEvent.click(screen.getByRole('button', { name: en.settings.plugins.install }))
  return screen.findByRole('dialog', { name: en.settings.plugins.dialogTitle })
}

describe('plugin install dialog', () => {
  beforeEach(async () => {
    plugins.installed = [{ id: 'weather', enabled: true }]
    plugins.preview = {
      id: 'weather',
      class: 'local',
      accepted: false,
      tools: ['local.weather.forecast'],
      moduleTools: ['notes.list'],
      dependencies: [],
      dependencyTools: [],
    }
    await changeLanguage('en')
  })

  it('opens the dialog with the local badge and the prefixed tool', async () => {
    const dialog = await openDialog()
    expect(within(dialog).getByText(en.settings.plugins.badge.local)).toBeVisible()
    expect(within(dialog).getByText('local.weather.forecast')).toBeVisible()
    expect(within(dialog).getByText('notes.list')).toBeVisible()
    expect(screen.getByText('weather')).toBeVisible()
  })

  it('marks an author who is not accepted yet', async () => {
    plugins.preview = { ...plugins.preview, class: 'unknown', accepted: false }
    const dialog = await openDialog()
    expect(within(dialog).getByText(en.settings.plugins.badge.unknown)).toBeVisible()
  })

  it('shows no badge for a trusted author', async () => {
    plugins.preview = { ...plugins.preview, class: 'trusted', accepted: true }
    const dialog = await openDialog()
    expect(within(dialog).queryByText(en.settings.plugins.badge.local)).not.toBeInTheDocument()
    expect(within(dialog).queryByText(en.settings.plugins.badge.unknown)).not.toBeInTheDocument()
    expect(within(dialog).getByText('local.weather.forecast')).toBeVisible()
  })

  it('lists the plugins it depends on and the tools of theirs it calls', async () => {
    plugins.preview = {
      ...plugins.preview,
      dependencies: [{ id: 'contacts', version: '^1.0.0' }],
      dependencyTools: ['local.contacts.lookup'],
    }
    const dialog = await openDialog()
    expect(within(dialog).getByText(en.settings.plugins.dependencies)).toBeVisible()
    expect(within(dialog).getByText('contacts ^1.0.0')).toBeVisible()
    expect(within(dialog).getByText(en.settings.plugins.dependencyTools)).toBeVisible()
    expect(within(dialog).getByText('local.contacts.lookup')).toBeVisible()
  })

  it('shows no dependency section for a plugin without dependencies', async () => {
    const dialog = await openDialog()
    expect(within(dialog).queryByText(en.settings.plugins.dependencies)).not.toBeInTheDocument()
    expect(within(dialog).queryByText(en.settings.plugins.dependencyTools)).not.toBeInTheDocument()
  })
})
