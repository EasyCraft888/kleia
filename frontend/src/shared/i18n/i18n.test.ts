import { describe, expect, it } from 'vitest'
import { createI18n, resources } from './i18n'
import { resolveLanguage } from './language'

interface Tree {
  [key: string]: string | Tree
}

function keys(tree: Tree, prefix = ''): string[] {
  return Object.entries(tree).flatMap(([key, value]) =>
    typeof value === 'string' ? [`${prefix}${key}`] : keys(value, `${prefix}${key}.`),
  )
}

describe('locales', () => {
  it('fr has no key that en does not have', () => {
    const en = new Set(keys(resources.en.translation))
    expect(keys(resources.fr.translation).filter((key) => !en.has(key))).toEqual([])
  })

  it('fr translates every en key', () => {
    const fr = new Set(keys(resources.fr.translation))
    expect(keys(resources.en.translation).filter((key) => !fr.has(key))).toEqual([])
  })

  it('a key missing from fr falls back to en', () => {
    const i18n = createI18n('fr')
    i18n.addResource('en', 'translation', 'only.en', 'English only')
    expect(i18n.t('only.en')).toBe('English only')
  })

  it('interpolates parameters', () => {
    expect(createI18n('fr').t('markdown.imageBlockedWithAlt', { alt: 'logo' })).toBe('[image : logo]')
  })
})

describe('resolveLanguage', () => {
  it('follows the system language', () => {
    expect(resolveLanguage('', ['fr-FR', 'en-US'])).toBe('fr')
    expect(resolveLanguage('', ['de-DE', 'en-GB'])).toBe('en')
  })

  it('falls back to the source locale', () => {
    expect(resolveLanguage('', ['de-DE'])).toBe('en')
    expect(resolveLanguage('', [])).toBe('en')
  })

  it('applies the override from the settings', () => {
    expect(resolveLanguage('en', ['fr-FR'])).toBe('en')
    expect(resolveLanguage('fr', ['en-US'])).toBe('fr')
  })
})
