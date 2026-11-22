import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { screen } from '@testing-library/react'
import { expect } from 'vitest'
import { renderInLocale } from '@/shared/i18n/testing'
import { UsageLine } from './components/UsageLine'
import type { CallUsage } from './model/thread'

const feature = await loadFeature('./skill-usage.feature')

describeFeature(feature, ({ Scenario }) => {
  let usage: CallUsage[] = []
  const answer = (skills: number) => () => {
    usage = [{ inputTokens: 1240, outputTokens: 380, cost: 0.02, priced: true, local: false, skillTokens: skills }]
  }
  const show = (_ctx: unknown, locale: string) => {
    renderInLocale(<UsageLine usage={usage} currency="EUR" />, locale === 'fr' ? 'fr' : 'en')
  }
  const reads = (_ctx: unknown, line: string) => {
    expect(screen.getByRole('group').textContent.replaceAll(' ', ' ').replaceAll(' ', ' ')).toBe(line)
  }

  Scenario('an answer that used skills shows their share', ({ Given, When, Then }) => {
    Given('an answer of 1240 → 380 tokens for 0.02 EUR with 310 skill tokens', answer(310))
    When('the usage line is shown in {string}', show)
    Then('it reads {string}', reads)
  })
  Scenario('the share is translated', ({ Given, When, Then }) => {
    Given('an answer of 1240 → 380 tokens for 0.02 EUR with 310 skill tokens', answer(310))
    When('the usage line is shown in {string}', show)
    Then('it reads {string}', reads)
  })
  Scenario('an answer without skills shows no share', ({ Given, When, Then }) => {
    Given('an answer of 1240 → 380 tokens for 0.02 EUR without skill tokens', answer(0))
    When('the usage line is shown in {string}', show)
    Then('it reads {string}', reads)
  })
})
