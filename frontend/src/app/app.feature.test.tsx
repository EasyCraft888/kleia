import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import { expect } from 'vitest'
import { App } from './App'

const feature = await loadFeature('./app.feature')

describeFeature(feature, ({ Scenario }) => {
  Scenario("l'application démarre sur l'aide", ({ Given, Then, And }) => {
    Given("l'application vient de démarrer", () => {
      render(<App />)
    })
    Then('la zone principale est affichée', () => {
      expect(screen.getByRole('main')).toBeInTheDocument()
    })
    And("le sommaire de l'aide est affiché", () => {
      expect(screen.getByRole('navigation', { name: "Sommaire de l'aide" })).toBeVisible()
    })
    And("la page d'accueil du guide est ouverte", () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue dans Kleia' })).toBeVisible()
    })
  })
})
