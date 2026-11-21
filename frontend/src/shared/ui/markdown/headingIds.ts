import type { ElementContent, Root } from 'hast'
import { createSlugger } from './slugify'

const HEADINGS = new Set(['h1', 'h2', 'h3', 'h4', 'h5', 'h6'])

function textOf(nodes: readonly ElementContent[]): string {
  return nodes
    .map((node) => {
      switch (node.type) {
        case 'text':
          return node.value
        case 'element':
          return textOf(node.children)
        default:
          return ''
      }
    })
    .join('')
}

/** Plugin rehype : donne à chaque titre un identifiant au format VitePress. */
export function rehypeHeadingIds() {
  return (tree: Root): void => {
    const slug = createSlugger()
    const visit = (nodes: Root['children'] | ElementContent[]): void => {
      for (const node of nodes) {
        if (node.type !== 'element') {
          continue
        }
        if (HEADINGS.has(node.tagName)) {
          node.properties.id = slug(textOf(node.children))
        } else {
          visit(node.children)
        }
      }
    }
    visit(tree.children)
  }
}
