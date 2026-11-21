import path from 'node:path'
import type { Rule } from 'eslint'

/**
 * Impose l'architecture par features du frontend :
 *
 * - dépendances autorisées : app → features → shared ;
 * - une feature n'importe jamais une autre feature ;
 * - depuis l'extérieur, une feature ne s'importe que par son index.ts ;
 * - shared n'importe ni features ni app ;
 * - les bindings Wails et le runtime ne s'utilisent que dans un dossier api/
 *   d'une feature.
 *
 * Les chemins sont résolus à partir de `root` (le dossier src). Les imports
 * relatifs et l'alias `@/` sont pris en compte.
 */

interface Options {
  root: string
}

type Location =
  | { layer: 'app' | 'shared' | 'bindings' | 'entry' | 'outside' }
  | { layer: 'feature'; feature: string; inner: readonly string[] }

const RUNTIME_PACKAGE = '@wailsio/runtime'
const ALIAS = '@/'
const INDEX_FILES = new Set(['index', 'index.ts', 'index.tsx'])

function locate(root: string, file: string): Location {
  const rel = path.relative(root, file)
  if (rel.startsWith('..') || path.isAbsolute(rel)) {
    return { layer: 'outside' }
  }
  const [head, ...rest] = rel.split(path.sep)
  switch (head) {
    case 'app':
    case 'shared':
    case 'bindings':
      return { layer: head }
    case 'features': {
      const [feature, ...inner] = rest
      if (feature === undefined) {
        return { layer: 'outside' }
      }
      return { layer: 'feature', feature, inner }
    }
    default:
      return { layer: 'entry' }
  }
}

function resolveTarget(root: string, file: string, specifier: string): string | undefined {
  if (specifier.startsWith('.')) {
    return path.resolve(path.dirname(file), specifier)
  }
  if (specifier.startsWith(ALIAS)) {
    return path.join(root, specifier.slice(ALIAS.length))
  }
  return undefined
}

function isApiFolder(location: Location): boolean {
  return location.layer === 'feature' && location.inner.includes('api')
}

function isPublicEntry(inner: readonly string[]): boolean {
  const [first] = inner
  return inner.length === 0 || (inner.length === 1 && first !== undefined && INDEX_FILES.has(first))
}

const rule: Rule.RuleModule = {
  meta: {
    type: 'problem',
    docs: { description: "Impose les frontières de l'architecture par features" },
    schema: [
      {
        type: 'object',
        properties: { root: { type: 'string' } },
        required: ['root'],
        additionalProperties: false,
      },
    ],
    messages: {
      crossFeature: "La feature « {{from}} » ne peut pas importer la feature « {{to}} » : composer dans app/.",
      deepImport: "Import profond dans la feature « {{to}} » : passer par son index.ts.",
      sharedUpward: 'shared ne peut importer ni features ni app.',
      featureToApp: 'Une feature ne peut pas importer app.',
      bindingsOutsideApi: "Les bindings Wails ne s'utilisent que dans le dossier api/ d'une feature.",
    },
  },
  create(context) {
    const [options] = context.options as [Options]
    const root = path.resolve(options.root)
    const file = context.filename
    const from = locate(root, file)
    if (from.layer === 'outside') {
      return {}
    }

    function check(node: Rule.Node, specifier: unknown): void {
      if (typeof specifier !== 'string') {
        return
      }
      if (specifier === RUNTIME_PACKAGE || specifier.startsWith(`${RUNTIME_PACKAGE}/`)) {
        if (!isApiFolder(from)) {
          context.report({ node, messageId: 'bindingsOutsideApi' })
        }
        return
      }
      const target = resolveTarget(root, file, specifier)
      if (target === undefined) {
        return
      }
      const to = locate(root, target)

      if (to.layer === 'bindings') {
        if (!isApiFolder(from)) {
          context.report({ node, messageId: 'bindingsOutsideApi' })
        }
        return
      }
      if (from.layer === 'shared' && (to.layer === 'feature' || to.layer === 'app')) {
        context.report({ node, messageId: 'sharedUpward' })
        return
      }
      if (from.layer === 'feature' && to.layer === 'app') {
        context.report({ node, messageId: 'featureToApp' })
        return
      }
      if (to.layer !== 'feature') {
        return
      }
      if (from.layer === 'feature') {
        if (from.feature !== to.feature) {
          context.report({ node, messageId: 'crossFeature', data: { from: from.feature, to: to.feature } })
        }
        return
      }
      if (!isPublicEntry(to.inner)) {
        context.report({ node, messageId: 'deepImport', data: { to: to.feature } })
      }
    }

    return {
      ImportDeclaration(node) {
        check(node, node.source.value)
      },
      ExportNamedDeclaration(node) {
        if (node.source) {
          check(node, node.source.value)
        }
      },
      ExportAllDeclaration(node) {
        check(node, node.source.value)
      },
      ImportExpression(node) {
        if (node.source.type === 'Literal') {
          check(node, node.source.value)
        }
      },
    }
  },
}

export default rule
