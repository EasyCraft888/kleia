// Same rule as VitePress (@mdit-vue/shared): a `page#section` anchor
// points to the same section on the documentation site and in the application.

/* eslint-disable no-control-regex -- control characters are removed on purpose */
const rControl = /[\u0000-\u001f]/g
/* eslint-enable no-control-regex */
const rSpecial = /[\s~`!@#$%^&*()\-_+=[\]{}|\\;:"'“”‘’<>,.?/]+/g
const rCombining = /[̀-ͯ]/g

export function slugify(text: string): string {
  return text
    .normalize('NFKD')
    .replace(rCombining, '')
    .replace(rControl, '')
    .replace(rSpecial, '-')
    .replace(/-{2,}/g, '-')
    .replace(/^-+|-+$/g, '')
    .replace(/^(\d)/, '_$1')
    .toLowerCase()
}

/**
 * Makes identifiers unique within a document, like markdown-it-anchor: the
 * second "Budget" becomes "budget-1", the third "budget-2".
 */
export function createSlugger(): (text: string) => string {
  const seen = new Set<string>()
  return (text) => {
    const base = slugify(text)
    let slug = base
    for (let i = 1; seen.has(slug); i++) {
      slug = `${base}-${String(i)}`
    }
    seen.add(slug)
    return slug
  }
}
