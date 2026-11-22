import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen } from '@testing-library/react'
import { expect } from 'vitest'
import { App } from './App'

const feature = await loadFeature('./app.feature')

describeFeature(feature, ({ Scenario }) => {
  Scenario('the application starts on the help', ({ Given, Then, And }) => {
    Given('the application has just started', () => {
      render(<App />)
    })
    Then('the main area is displayed', () => {
      expect(screen.getByRole('main')).toBeInTheDocument()
    })
    And('the help contents are displayed', () => {
      expect(screen.getByRole('navigation', { name: 'Help contents' })).toBeVisible()
    })
    And('the home page of the guide is open', () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Welcome to Kleia' })).toBeVisible()
    })
  })
})
