// Même règle que VitePress (@mdit-vue/shared) : une ancre `page#section`
// désigne la même section sur le site de documentation et dans l'application.

/* eslint-disable no-control-regex -- les caractères de contrôle sont retirés exprès */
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
 * Rend les identifiants uniques dans un document, comme markdown-it-anchor :
 * le deuxième « Budget » devient « budget-1 », le troisième « budget-2 ».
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
