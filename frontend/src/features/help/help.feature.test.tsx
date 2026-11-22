import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { HelpPanel } from './components/HelpPanel'

const feature = await loadFeature('./aide.feature', { language: 'fr' })

describeFeature(feature, ({ BeforeEachScenario, AfterEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.restoreAllMocks()
  })

  const sommaire = () => screen.getByRole('navigation', { name: "Sommaire de l'aide" })

  Scenario('ouvrir une page depuis le sommaire', ({ Given, When, Then, And }) => {
    Given("l'aide est ouverte sur la page d'accueil", () => {
      renderInLocale(<HelpPanel />, 'fr')
      expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue dans Kleia' })).toBeVisible()
    })
    When('je choisis « Valider les actions » dans le sommaire', async () => {
      await user.click(within(sommaire()).getByRole('button', { name: 'Valider les actions' }))
    })
    Then('la page « Valider les actions » est affichée', () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Valider les actions' })).toBeVisible()
    })
    And('« Valider les actions » est la page courante du sommaire', () => {
      expect(within(sommaire()).getByRole('button', { name: 'Valider les actions' })).toHaveAttribute(
        'aria-current',
        'page',
      )
    })
  })

  Scenario("suivre un lien vers la section d'une autre page", ({ Given, When, Then, And }) => {
    // Vitest efface l'historique des mocks après chaque test, donc après
    // chaque étape : les éléments amenés à l'écran sont notés à part.
    const scrolled: Element[] = []

    Given("l'aide est ouverte sur la page d'accueil", () => {
      vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (this: Element) {
        scrolled.push(this)
      })
      renderInLocale(<HelpPanel />, 'fr')
      expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue dans Kleia' })).toBeVisible()
    })
    When('je clique sur le lien « Configuration »', async () => {
      await user.click(screen.getByRole('link', { name: 'Configuration' }))
    })
    Then('la page « Configuration » est affichée', () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Configuration' })).toBeVisible()
    })
    And("la section « Fournisseurs de modèles » est amenée à l'écran", () => {
      const section = screen.getByRole('heading', { level: 2, name: 'Fournisseurs de modèles' })
      expect(scrolled).toHaveLength(1)
      expect(scrolled[0]).toBe(section)
    })
  })
})
