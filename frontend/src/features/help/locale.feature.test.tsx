import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen } from '@testing-library/react'
import { expect } from 'vitest'
import { isLocale } from '@/shared/i18n'
import { renderInLocale } from '@/shared/i18n/testing'
import { HelpPanel } from './components/HelpPanel'

const feature = await loadFeature('./locale.feature')

describeFeature(feature, ({ ScenarioOutline }) => {
  ScenarioOutline('the help panel is labelled in the active locale', ({ Given, Then }, variables) => {
    Given('the help panel is rendered in "<locale>"', () => {
      const locale = String(variables['locale'])
      if (!isLocale(locale)) {
        throw new Error(`unknown locale ${locale}`)
      }
      renderInLocale(<HelpPanel />, locale)
    })
    Then('its contents are labelled "<label>"', () => {
      expect(screen.getByRole('navigation', { name: String(variables['label']) })).toBeInTheDocument()
    })
  })
})
