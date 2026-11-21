import { RuleTester } from 'eslint'
import { describe, it } from 'vitest'
import rule from './no-literal-ui-text'

RuleTester.describe = describe
RuleTester.it = it
RuleTester.itOnly = it.only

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
    { name: 'JSX text', code: '<p>Hello</p>', errors: [{ messageId: 'text' }] },
    { name: 'accented JSX text', code: '<p>Réglages</p>', errors: [{ messageId: 'text' }] },
    { name: 'string child', code: "<p>{'Hello'}</p>", errors: [{ messageId: 'text' }] },
    { name: 'template child', code: '<p>{`Hello ${name}`}</p>', errors: [{ messageId: 'text' }] },
    { name: 'aria-label', code: '<button aria-label="Close" />', errors: [{ messageId: 'attribute' }] },
    { name: 'aria-label expression', code: "<button aria-label={'Close'} />", errors: [{ messageId: 'attribute' }] },
    { name: 'title', code: '<span title="Details" />', errors: [{ messageId: 'attribute' }] },
    { name: 'placeholder', code: '<input placeholder="Search" />', errors: [{ messageId: 'attribute' }] },
    { name: 'alt', code: '<img alt="Logo" />', errors: [{ messageId: 'attribute' }] },
    { name: 'fragment text', code: '<>Hello</>', errors: [{ messageId: 'text' }] },
  ],
})
