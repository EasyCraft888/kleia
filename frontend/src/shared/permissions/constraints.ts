/**
 * The constraints of a permission rule (ADR 0079): the folders a files
 * tool may touch, the email accounts an email tool may use, the recipients
 * email.send may write to, the domains a page may read from
 * (artifact.fetch), and the level of a call outside them.
 */
export interface Constraints {
  folders?: string[] | null
  accounts?: string[] | null
  recipients?: string[] | null
  domains?: string[] | null
  /** confirm (the default) or forbidden. */
  outside?: string
}

export type ConstraintKind = 'folders' | 'accounts' | 'recipients' | 'domains'

/** The level of a call outside the constraints. */
export type OutsideLevel = 'confirm' | 'forbidden'

const KINDS: readonly ConstraintKind[] = ['folders', 'accounts', 'recipients', 'domains']

/**
 * The kinds of constraint among those the backend declares for a rule's
 * tools (Targeter.TargetKinds), in the order they are shown.
 */
export function kindsOf(declared: readonly string[] | null | undefined): ConstraintKind[] {
  return KINDS.filter((k) => declared?.includes(k) === true)
}

/** How many entries the constraints hold, of the given kinds. */
export function countOf(c: Constraints | null | undefined, kinds: readonly ConstraintKind[]): number {
  return kinds.reduce((n, k) => n + entries(c, k).length, 0)
}

/** The entries of one kind. */
export function entries(c: Constraints | null | undefined, kind: ConstraintKind): string[] {
  return c?.[kind] ?? []
}

/** Whether the constraints bound anything. */
export function hasEntries(c: Constraints | null | undefined): boolean {
  return countOf(c, KINDS) > 0
}

/** The level of a call outside the constraints. */
export function outsideOf(c: Constraints | null | undefined): OutsideLevel {
  return c?.outside === 'forbidden' ? 'forbidden' : 'confirm'
}

/**
 * The constraints with the entries of one kind replaced, as they are saved:
 * null when nothing is left to bound.
 */
export function withEntries(
  c: Constraints | null | undefined,
  kind: ConstraintKind,
  list: string[],
): Constraints | null {
  const merged: Constraints = { ...c, [kind]: list }
  const next: Constraints = { outside: outsideOf(c) }
  for (const k of KINDS) {
    const values = entries(merged, k)
    if (values.length > 0) {
      next[k] = values
    }
  }
  return hasEntries(next) ? next : null
}

/**
 * Whether path is root or lies inside it, path element by path element.
 * Case is folded: a looser answer than the backend's on a case-sensitive
 * system, never a stricter one, and the user's constraints bound the call
 * at runtime whatever was saved.
 */
function inside(path: string, root: string): boolean {
  const p = path.toLowerCase()
  const trimmed = root.toLowerCase().replace(/[/\\]+$/, '')
  return p === trimmed || p.startsWith(`${trimmed}/`) || p.startsWith(`${trimmed}\\`)
}

/** Whether a folder is inside the ceiling's folders (none: any folder). */
export function folderWithin(folder: string, ceiling: Constraints | null | undefined): boolean {
  const roots = entries(ceiling, 'folders')
  return roots.length === 0 || roots.some((root) => inside(folder, root))
}

/** An address (local@domain) or "@domain", as the backend accepts it. */
export function isRecipient(value: string): boolean {
  if (value.split('@').length !== 2 || /[\s,;<>]/.test(value)) {
    return false
  }
  const domain = value.slice(value.indexOf('@') + 1)
  return domain !== '' && !domain.startsWith('.') && !domain.endsWith('.')
}

/**
 * Whether a recipient is inside the ceiling's recipients (none: any): the
 * same address, or one of a domain the ceiling allows; "@domain" only when
 * the ceiling allows that domain.
 */
export function recipientWithin(recipient: string, ceiling: Constraints | null | undefined): boolean {
  const allowed = entries(ceiling, 'recipients').map((r) => r.toLowerCase())
  if (allowed.length === 0) {
    return true
  }
  const value = recipient.toLowerCase()
  return allowed.includes(value) || allowed.includes(value.slice(value.indexOf('@')))
}

/**
 * A domain as a rule may name it: a host name or an IP address, no scheme,
 * path nor space. Whether it is a public suffix is the backend's to say.
 */
export function isDomain(value: string): boolean {
  return (
    /^[\p{L}\p{N}_.:[\]-]+$/u.test(value) && !value.startsWith('.') && !value.endsWith('.') && !value.includes('..')
  )
}

/** Whether a domain is inside the ceiling's domains (none: any): one of them, or a subdomain of one. */
export function domainWithin(domain: string, ceiling: Constraints | null | undefined): boolean {
  const allowed = entries(ceiling, 'domains').map((d) => d.toLowerCase())
  const value = domain.toLowerCase()
  return allowed.length === 0 || allowed.some((d) => value === d || value.endsWith(`.${d}`))
}

/** The accounts to choose from: the ceiling's, when it names some. */
export function offeredAccounts(accounts: readonly string[], ceiling: Constraints | null | undefined): string[] {
  const allowed = entries(ceiling, 'accounts')
  return allowed.length === 0 ? [...accounts] : accounts.filter((a) => allowed.includes(a))
}
