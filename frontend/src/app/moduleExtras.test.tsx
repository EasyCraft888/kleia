import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SettingsView } from '@/features/settings'
import { renderInLocale } from '@/shared/i18n/testing'
import { renderModuleExtra } from './moduleExtras'

const backend = vi.hoisted(() => ({
  settings: {
    Get: () => Promise.resolve({}),
    Modules: () =>
      Promise.resolve([
        { id: 'memory', schema: { type: 'object', properties: {} }, config: {}, enabled: true },
        { id: 'websearch', schema: { type: 'object', properties: {} }, config: {}, enabled: false },
      ]),
  },
  models: { List: () => Promise.resolve([]) },
  preferences: { Language: () => new Promise(() => undefined) },
  memory: {
    List: () => Promise.resolve([{ id: '1', text: 'Paul heads finance', createdAt: '2026-11-21T12:00:00Z' }]),
    Delete: () => Promise.resolve(),
  },
}))

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/settingsservice', () => backend.settings)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/modelservice', () => backend.models)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/preferencesservice', () => backend.preferences)
vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/memoryservice', () => backend.memory)

describe('renderModuleExtra', () => {
  it('adds the memory list to the memory module only', async () => {
    render(<>{renderModuleExtra('memory')}</>)
    expect(await screen.findByText('Paul heads finance')).toBeVisible()
    expect(renderModuleExtra('websearch')).toBeNull()
  })

  it('shows the memory list below the generated form of the memory page', async () => {
    renderInLocale(<SettingsView initialSection="modules" renderModuleExtra={renderModuleExtra} />, 'en')
    const memory = await screen.findByText('Paul heads finance')
    const save = screen.getByRole('button', { name: 'Save' })
    expect(save.compareDocumentPosition(memory) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getByRole('heading', { level: 2, name: 'Memory' })).toBeVisible()
  })
})
