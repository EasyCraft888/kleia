import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import en from '@/shared/i18n/locales/en.json'
import { renderInLocale } from '@/shared/i18n/testing'
import { CommandView } from './CommandView'

describe('CommandView of an allowlisted program (F16-2)', () => {
  it('shows the command line, its folder and its effect in words', () => {
    renderInLocale(
      <CommandView
        details={{
          command: 'demo export --output /Users/me/work/report.txt',
          folder: '/Users/me/work',
          effect: 'write',
        }}
      />,
      'en',
    )
    expect(screen.getByText('demo export --output /Users/me/work/report.txt')).toBeInTheDocument()
    expect(screen.getByText(en.validation.command.folder).nextElementSibling).toHaveTextContent('/Users/me/work')
    expect(screen.getByText(en.validation.command.effect).nextElementSibling).toHaveTextContent(
      en.validation.command.effects.write,
    )
  })

  it('shows an unknown effect as it is, and no row for a missing detail', () => {
    renderInLocale(<CommandView details={{ command: 'ls', effect: 'other' }} />, 'en')
    expect(screen.getByText(en.validation.command.effect).nextElementSibling).toHaveTextContent('other')
    expect(screen.queryByText(en.validation.command.folder)).not.toBeInTheDocument()
  })
})
