import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { findPage, resolveSection } from '../model/pages'
import { HelpPanel } from './HelpPanel'

describe('HelpPanel', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('opens the page chosen in the contents and marks it as current', async () => {
    const user = userEvent.setup()
    renderInLocale(<HelpPanel />, 'fr')
    const contents = screen.getByRole('navigation', { name: "Sommaire de l'aide" })

    await user.click(within(contents).getByRole('button', { name: 'Valider les actions' }))

    expect(screen.getByRole('heading', { level: 1, name: 'Valider les actions' })).toBeVisible()
    expect(within(contents).getByRole('button', { name: 'Valider les actions' })).toHaveAttribute(
      'aria-current',
      'page',
    )
    expect(within(contents).getByRole('button', { name: 'Bienvenue dans Kleia' })).not.toHaveAttribute(
      'aria-current',
    )
  })

  it('shows the English guide when the interface is in English', () => {
    renderInLocale(<HelpPanel />, 'en')
    const contents = screen.getByRole('navigation', { name: 'Help contents' })

    expect(screen.getByRole('heading', { level: 1, name: 'Welcome to Kleia' })).toBeVisible()
    expect(within(contents).getByRole('button', { name: 'Validating actions' })).toBeVisible()
  })

  it('follows a link to the section of another page without leaving the help', async () => {
    const scrollIntoView = vi.spyOn(Element.prototype, 'scrollIntoView')
    const user = userEvent.setup()
    renderInLocale(<HelpPanel />, 'fr')

    await user.click(screen.getByRole('link', { name: 'Configuration' }))

    expect(screen.getByRole('heading', { level: 1, name: 'Configuration' })).toBeVisible()
    const section = screen.getByRole('heading', { level: 2, name: 'Fournisseurs de modèles' })
    expect(section).toHaveAttribute('id', 'fournisseurs-de-modeles')
    expect(scrollIntoView).toHaveBeenCalledOnce()
    expect(scrollIntoView.mock.contexts[0]).toBe(section)
  })

  it('opens a contextual section given by its English anchor, in the active language', () => {
    const scrollIntoView = vi.spyOn(Element.prototype, 'scrollIntoView')
    const page = findPage('configuration', 'fr')
    const id = page === undefined ? undefined : resolveSection(page, 'model-providers')
    renderInLocale(<HelpPanel initialTarget={{ page: 'configuration', section: 'model-providers' }} />, 'fr')

    expect(id).toBe('fournisseurs-de-modeles')
    expect(scrollIntoView).toHaveBeenCalledOnce()
    expect(scrollIntoView.mock.contexts[0]).toBe(
      screen.getByRole('heading', { level: 2, name: 'Fournisseurs de modèles' }),
    )
  })
})
