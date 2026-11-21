import type { Rule } from 'eslint'

/**
 * Forbids literal UI text in components: every label goes through the
 * locale files (ADR 0008, E7-0). Reported:
 *
 * - JSX text containing a letter (`<p>Hello</p>`);
 * - a string literal or template with a letter rendered as a JSX child
 *   (`<p>{'Hello'}</p>`);
 * - a string literal or template with a letter in a text attribute:
 *   `aria-*` (except ids and roles referencing other elements), `title`,
 *   `placeholder`, `alt`, `label`.
 *
 * Text without letters (punctuation, symbols, numbers) is allowed.
 */

const LETTER = /\p{L}/u

// aria-* attributes that hold ids or tokens, not human text.
const NON_TEXT_ARIA = new Set([
  'aria-controls',
  'aria-describedby',
  'aria-labelledby',
  'aria-owns',
  'aria-activedescendant',
  'aria-details',
  'aria-errormessage',
  'aria-flowto',
  'aria-current',
  'aria-live',
  'aria-relevant',
  'aria-autocomplete',
  'aria-haspopup',
  'aria-orientation',
  'aria-sort',
  'aria-invalid',
  'aria-pressed',
  'aria-checked',
  'aria-expanded',
  'aria-hidden',
  'aria-selected',
  'aria-disabled',
  'aria-busy',
  'aria-modal',
  'aria-multiline',
  'aria-multiselectable',
  'aria-readonly',
  'aria-required',
  'aria-atomic',
  'aria-keyshortcuts',
])

const TEXT_ATTRIBUTES = new Set(['title', 'placeholder', 'alt', 'label'])

function isTextAttribute(name: string): boolean {
  if (name.startsWith('aria-')) {
    return !NON_TEXT_ARIA.has(name)
  }
  return TEXT_ATTRIBUTES.has(name)
}

interface Node {
  type: string
  value?: unknown
  quasis?: { value: { cooked: string | null } }[]
  expression?: Node
  name?: { type: string; name?: unknown }
  parent?: Node
}

function hasLetters(node: Node | undefined | null): boolean {
  if (node === undefined || node === null) {
    return false
  }
  if (node.type === 'Literal') {
    return typeof node.value === 'string' && LETTER.test(node.value)
  }
  if (node.type === 'TemplateLiteral') {
    return (node.quasis ?? []).some((q) => LETTER.test(q.value.cooked ?? ''))
  }
  return false
}

const rule: Rule.RuleModule = {
  meta: {
    type: 'problem',
    docs: { description: 'Forbids literal UI text outside the locale files' },
    schema: [],
    messages: {
      text: 'Literal UI text: move it to the locales (en + fr) and render it with t().',
      attribute: 'Literal text in "{{name}}": move it to the locales (en + fr) and use t().',
    },
  },
  create(context) {
    return {
      JSXText(node: Rule.Node) {
        const raw = (node as unknown as Node).value
        if (typeof raw === 'string' && LETTER.test(raw)) {
          context.report({ node, messageId: 'text' })
        }
      },
      JSXExpressionContainer(node: Rule.Node) {
        const container = node as unknown as Node
        const parent = container.parent
        if (parent?.type !== 'JSXElement' && parent?.type !== 'JSXFragment') {
          return
        }
        if (hasLetters(container.expression)) {
          context.report({ node, messageId: 'text' })
        }
      },
      JSXAttribute(node: Rule.Node) {
        const attr = node as unknown as Node
        if (attr.name?.type !== 'JSXIdentifier' || typeof attr.name.name !== 'string') {
          return
        }
        const name = attr.name.name
        if (!isTextAttribute(name)) {
          return
        }
        const value = attr.value as Node | null | undefined
        const literal = value?.type === 'JSXExpressionContainer' ? value.expression : value
        if (hasLetters(literal)) {
          context.report({ node, messageId: 'attribute', data: { name } })
        }
      },
    }
  },
}

export default rule
