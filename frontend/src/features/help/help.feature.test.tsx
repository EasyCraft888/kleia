import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen, within } from '@testing-library/react'
import userEvent, { type UserEvent } from '@testing-library/user-event'
import { expect, vi } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { HelpPanel } from './components/HelpPanel'
import { buildPages, pages } from './model/pages'

const feature = await loadFeature('./help.feature')

describeFeature(feature, ({ BeforeEachScenario, AfterEachScenario, Scenario }) => {
  let user: UserEvent

  BeforeEachScenario(() => {
    user = userEvent.setup()
  })
  AfterEachScenario(() => {
    vi.restoreAllMocks()
  })

  const contents = () => screen.getByRole('navigation', { name: 'Help contents' })

  Scenario('open a page from the table of contents', ({ Given, When, Then, And }) => {
    Given('the help is open on the home page', () => {
      renderInLocale(<HelpPanel />, 'en')
      expect(screen.getByRole('heading', { level: 1, name: 'Welcome to Kleia' })).toBeVisible()
    })
    When('I choose "Validating actions" in the table of contents', async () => {
      await user.click(within(contents()).getByRole('button', { name: 'Validating actions' }))
    })
    Then('the page "Validating actions" is displayed', () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Validating actions' })).toBeVisible()
    })
    And('"Validating actions" is the current page of the table of contents', () => {
      expect(within(contents()).getByRole('button', { name: 'Validating actions' })).toHaveAttribute(
        'aria-current',
        'page',
      )
    })
  })

  Scenario('follow a link to a section of another page', ({ Given, When, Then, And }) => {
    // Vitest clears mock history after each test, hence after each step:
    // the elements scrolled into view are recorded separately.
    const scrolled: Element[] = []

    Given('the help is open on the home page', () => {
      vi.spyOn(Element.prototype, 'scrollIntoView').mockImplementation(function (this: Element) {
        scrolled.push(this)
      })
      renderInLocale(<HelpPanel />, 'en')
      expect(screen.getByRole('heading', { level: 1, name: 'Welcome to Kleia' })).toBeVisible()
    })
    When('I click the link "Configuration"', async () => {
      await user.click(screen.getByRole('link', { name: 'Configuration' }))
    })
    Then('the page "Configuration" is displayed', () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Configuration' })).toBeVisible()
    })
    And('the section "Model providers" is scrolled into view', () => {
      const section = screen.getByRole('heading', { level: 2, name: 'Model providers' })
      expect(scrolled).toHaveLength(1)
      expect(scrolled[0]).toBe(section)
    })
  })

  Scenario('the guide follows the interface language', ({ Given, Then }) => {
    Given('the help is rendered in French', () => {
      renderInLocale(<HelpPanel />, 'fr')
    })
    Then('the home page is displayed in French', () => {
      expect(screen.getByRole('heading', { level: 1, name: 'Bienvenue dans Kleia' })).toBeVisible()
    })
  })

  Scenario('a page without translation is shown in English', ({ Given, Then }) => {
    let french: ReturnType<typeof buildPages>

    Given('the French guide has no translation of the "validation" page', () => {
      const source = new Map(pages.map((page) => [page.slug, page.content]))
      const translation = new Map(source)
      translation.delete('validation')
      french = buildPages(['index', 'validation'], 'fr', { en: source, fr: translation })
    })
    Then('the "validation" page of the French guide is the English one', () => {
      const page = french.find((entry) => entry.slug === 'validation')
      expect(page?.locale).toBe('en')
      expect(page?.title).toBe('Validating actions')
    })
  })
})
