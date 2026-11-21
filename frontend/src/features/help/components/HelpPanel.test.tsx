import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { HelpPanel } from './HelpPanel'

describe('HelpPanel', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('ouvre la page choisie dans le sommaire et la marque comme courante', async () => {
    const user = userEvent.setup()
    renderInLocale(<HelpPanel />, 'fr')
    const sommaire = screen.getByRole('navigation', { name: "Sommaire de l'aide" })

    await user.click(within(sommaire).getByRole('button', { name: 'Valider les actions' }))

    expect(screen.getByRole('heading', { level: 1, name: 'Valider les actions' })).toBeVisible()
    expect(within(sommaire).getByRole('button', { name: 'Valider les actions' })).toHaveAttribute(
      'aria-current',
      'page',
    )
    expect(within(sommaire).getByRole('button', { name: 'Bienvenue dans Kleia' })).not.toHaveAttribute(
      'aria-current',
    )
  })

  it("suit un lien vers la section d'une autre page sans quitter l'aide", async () => {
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
})
