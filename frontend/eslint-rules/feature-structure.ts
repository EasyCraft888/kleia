import path from 'node:path'
import type { Rule } from 'eslint'

/**
 * Enforces the layout of a feature folder, so that every feature reads the
 * same way:
 *
 * - the feature folder is named in kebab-case;
 * - its root holds only index.ts (the public surface) and tests;
 * - code lives in api/ (backend calls), components/ (React) or model/
 *   (state and logic), at most one subfolder deep.
 *
 * Paths are resolved from `root` (the src folder).
 */

interface Options {
  root: string
}

const FOLDERS = new Set(['api', 'components', 'model'])
const KEBAB_CASE = /^[a-z0-9]+(?:-[a-z0-9]+)*$/
const INDEX_FILES = new Set(['index.ts', 'index.tsx'])
const TEST_FILE = /\.test\.tsx?$/
// folder/file or folder/subfolder/file
const MAX_DEPTH = 3

const rule: Rule.RuleModule = {
  meta: {
    type: 'suggestion',
    docs: { description: 'Enforces the folder layout of a feature' },
    schema: [
      {
        type: 'object',
        properties: { root: { type: 'string' } },
        required: ['root'],
        additionalProperties: false,
      },
    ],
    messages: {
      featureName: "Feature folder '{{feature}}' must be kebab-case, like the other features.",
      rootFile:
        "'{{file}}' sits at the root of feature '{{feature}}', which holds only index.ts and tests: move it to api/, components/ or model/.",
      unknownFolder:
        "Folder '{{folder}}' in feature '{{feature}}': code lives in api/ (backend calls), components/ (React) or model/ (state and logic).",
      tooDeep:
        "'{{file}}' is nested too deep in feature '{{feature}}': keep at most one subfolder under api/, components/ or model/.",
    },
  },
  create(context) {
    const [options] = context.options as [Options]
    const rel = path.relative(path.resolve(options.root), context.filename)
    const [head, feature, ...inner] = rel.split(path.sep)
    if (head !== 'features' || feature === undefined || inner.length === 0) {
      return {}
    }
    const file = inner.join('/')
    return {
      Program(node) {
        if (!KEBAB_CASE.test(feature)) {
          context.report({ node, messageId: 'featureName', data: { feature } })
        }
        const [first] = inner
        if (inner.length === 1) {
          if (first !== undefined && !INDEX_FILES.has(first) && !TEST_FILE.test(first)) {
            context.report({ node, messageId: 'rootFile', data: { feature, file } })
          }
          return
        }
        if (first !== undefined && !FOLDERS.has(first)) {
          context.report({ node, messageId: 'unknownFolder', data: { feature, folder: first } })
        } else if (inner.length > MAX_DEPTH) {
          context.report({ node, messageId: 'tooDeep', data: { feature, file } })
        }
      },
    }
  },
}

export default rule
