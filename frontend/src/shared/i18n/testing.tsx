import { render, type RenderOptions, type RenderResult } from '@testing-library/react'
import type { ReactElement, ReactNode } from 'react'
import { I18nextProvider } from 'react-i18next'
import { createI18n } from './i18n'
import type { Locale } from './language'

/** Wraps children in an i18n provider for the given locale. */
export function LocaleProvider({ locale, children }: { locale: Locale; children: ReactNode }) {
  return <I18nextProvider i18n={createI18n(locale)}>{children}</I18nextProvider>
}

/** Renders a component in a given locale (tests and Gherkin steps). */
export function renderInLocale(
  ui: ReactElement,
  locale: Locale,
  options?: Omit<RenderOptions, 'wrapper'>,
): RenderResult {
  const instance = createI18n(locale)
  return render(ui, {
    ...options,
    wrapper: ({ children }) => <I18nextProvider i18n={instance}>{children}</I18nextProvider>,
  })
}
