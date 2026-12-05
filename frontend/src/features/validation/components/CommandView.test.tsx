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

  it('shows the method and the path of an API call', () => {
    renderInLocale(
      <CommandView
        details={{
          command: 'gh api repos/acme/site -X PATCH',
          effect: 'write',
          method: 'PATCH',
          path: 'repos/acme/site',
        }}
      />,
      'en',
    )
    expect(screen.getByText(en.validation.command.method).nextElementSibling).toHaveTextContent('PATCH')
    expect(screen.getByText(en.validation.command.path).nextElementSibling).toHaveTextContent('repos/acme/site')
  })

  it('writes a bidi control of a Trojan Source script, or of a detail, as its code point', () => {
    const { container } = renderInLocale(
      <CommandView details={{ command: 'ls # \u202E ; rm -rf ~ \u2066', path: 'repos/a\u200B/b' }} />,
      'en',
    )
    const command = container.querySelector('pre')
    expect(command).toHaveTextContent('ls # \\u{202E} ; rm -rf ~ \\u{2066}')
    expect(command?.textContent).not.toMatch(/[\u202E\u2066]/u)
    expect(Array.from(container.querySelectorAll('mark'), (mark) => mark.textContent)).toEqual([
      '\\u{202E}',
      '\\u{2066}',
      '\\u{200B}',
    ])
  })
})
