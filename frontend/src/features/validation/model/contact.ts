/** What a contact write applies to, from the approval details (E28-5, ADR 0081). */
export interface ContactChange {
  /** The tool's action: contacts.create or contacts.update. */
  action: 'create' | 'update'
  /** The contact's name, as Prepare read it (or as the creation names it); empty when it has none. */
  name: string
  /** The contacts account the write goes to. */
  account: string
  /** The fields the write sets, by their argument name, in the order of the schema. */
  fields: readonly ContactField[]
  /** A list given (emails, phones, addresses, urls) replaces the contact's whole list. */
  replacesList: boolean
}

/** The fields of a contact a write takes, in the order of the schema (internal/modules/contacts/write.go). */
export const CONTACT_FIELDS = [
  'displayName',
  'givenName',
  'familyName',
  'nickname',
  'organization',
  'jobTitle',
  'emails',
  'phones',
  'addresses',
  'birthday',
  'urls',
  'notes',
] as const

export type ContactField = (typeof CONTACT_FIELDS)[number]

const LISTS: readonly ContactField[] = ['emails', 'phones', 'addresses', 'urls']

/** The arguments the write was prepared with, and the current ones (possibly edited in the form). */
export interface ContactArgs {
  prepared: Readonly<Record<string, unknown>>
  current: unknown
}

const ACTIONS = { 'contacts.create': 'create', 'contacts.update': 'update' } as const

function isAction(tool: string): tool is keyof typeof ACTIONS {
  return tool in ACTIONS
}

function isField(name: string): name is ContactField {
  return (CONTACT_FIELDS as readonly string[]).includes(name)
}

function record(value: unknown): Readonly<Record<string, unknown>> {
  return typeof value === 'object' && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : {}
}

function text(value: unknown): string {
  return typeof value === 'string' ? value.trim() : ''
}

/** The name a new contact is shown with, as the backend names it (contacts.Name). */
function nameOf(args: Readonly<Record<string, unknown>>): string {
  const display = text(args['displayName'])
  if (display !== '') {
    return display
  }
  const full = `${text(args['givenName'])} ${text(args['familyName'])}`.trim()
  if (full !== '') {
    return full
  }
  const organization = text(args['organization'])
  if (organization !== '') {
    return organization
  }
  const emails = args['emails']
  return Array.isArray(emails) && emails.length > 0 ? text(record(emails[0])['address']) : ''
}

/**
 * The contact a write applies to, from the details Prepare set
 * (contactName, contactAccount, contactFields), or undefined for another
 * tool. The fields, and a creation's name, follow the form when it was
 * edited since Prepare; an update's name stays the one read before asking.
 */
export function contactChangeOf(
  tool: string,
  details: Readonly<Record<string, string | undefined>> | null | undefined,
  args?: ContactArgs,
): ContactChange | undefined {
  if (!isAction(tool)) {
    return undefined
  }
  const d = details ?? {}
  const action = ACTIONS[tool]
  let name = d['contactName'] ?? ''
  let fields = (d['contactFields'] ?? '')
    .split(',')
    .map((f) => f.trim())
    .filter(isField)
  if (args !== undefined && JSON.stringify(args.current) !== JSON.stringify(args.prepared)) {
    const current = record(args.current)
    fields = CONTACT_FIELDS.filter((f) => current[f] !== undefined)
    if (action === 'create') {
      name = nameOf(current)
    }
  }
  return {
    action,
    name,
    account: d['contactAccount'] ?? '',
    fields,
    replacesList: action === 'update' && fields.some((f) => LISTS.includes(f)),
  }
}
