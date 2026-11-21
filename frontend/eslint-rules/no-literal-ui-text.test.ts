import { RuleTester } from 'eslint'
import { describe, it } from 'vitest'
import rule from './no-literal-ui-text'

RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

const text = { message: 'Literal UI text: move it to the locales (en + fr) and render it with t().' }
const attribute = (name: string) => ({
  message: `Literal text in "${name}": move it to the locales (en + fr) and use t().`,
})

const tester = new RuleTester({
  languageOptions: {
    ecmaVersion: 2022,
    sourceType: 'module',
    parserOptions: { ecmaFeatures: { jsx: true } },
  },
})

tester.run('no-literal-ui-text', rule, {
  valid: [
    { name: 'text through t()', code: "<p>{t('chat.title')}</p>" },
    { name: 'punctuation only', code: '<span> · </span>' },
    { name: 'numbers and symbols', code: '<span>12 · ⌘ 3</span>' },
    { name: 'whitespace', code: '<div>\n  <p />\n</div>' },
    { name: 'translated aria-label', code: "<button aria-label={t('a.b')} />" },
    { name: 'id reference in aria', code: '<div aria-labelledby="title-id" />' },
    { name: 'token aria value', code: '<a aria-current="page" />' },
    { name: 'keyboard shortcut', code: '<button aria-keyshortcuts="Meta+K" />' },
    { name: 'non-text attribute', code: '<div className="help-nav" data-state="open" />' },
    { name: 'variable child', code: '<p>{title}</p>' },
    { name: 'string outside JSX', code: "const x = 'Hello'" },
    { name: 'string as a prop value of a non-text attribute', code: '<Button variant="ghost" />' },
  ],
  invalid: [
    { name: 'JSX text', code: '<p>Hello</p>', errors: [text] },
    { name: 'non-ASCII JSX text', code: '<p>R\u00e9glages</p>', errors: [text] },
    { name: 'string child', code: "<p>{'Hello'}</p>", errors: [text] },
    { name: 'template child', code: '<p>{`Hello ${name}`}</p>', errors: [text] },
    { name: 'aria-label', code: '<button aria-label="Close" />', errors: [attribute('aria-label')] },
    { name: 'aria-label expression', code: "<button aria-label={'Close'} />", errors: [attribute('aria-label')] },
    { name: 'title', code: '<span title="Details" />', errors: [attribute('title')] },
    { name: 'placeholder', code: '<input placeholder="Search" />', errors: [attribute('placeholder')] },
    { name: 'alt', code: '<img alt="Logo" />', errors: [attribute('alt')] },
    { name: 'fragment text', code: '<>Hello</>', errors: [text] },
  ],
})
