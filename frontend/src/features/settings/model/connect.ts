/**
 * The connect step of an account kind (ADR 0021): the fields its uiSchema
 * gives the "connect" widget (where the step is shown, filled in by the
 * sign-in) or the "hidden" one (filled in, never shown).
 */
export interface ConnectFields {
  /** Every field the sign-in fills in. */
  filled: string[]
  /** The secret fields among them (JSON pointers): stored once signed in. */
  secrets: string[]
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** The connect step of a kind, or undefined for a kind without one. */
export function connectFieldsOf(schema: unknown, uiSchema: unknown): ConnectFields | undefined {
  if (!isRecord(uiSchema)) {
    return undefined
  }
  const props = isRecord(schema) && isRecord(schema['properties']) ? schema['properties'] : {}
  const filled: string[] = []
  const secrets: string[] = []
  let connectable = false
  for (const [name, hint] of Object.entries(uiSchema)) {
    const widget = isRecord(hint) ? hint['ui:widget'] : undefined
    if (widget !== 'connect' && widget !== 'hidden') {
      continue
    }
    connectable = connectable || widget === 'connect'
    filled.push(name)
    const field = props[name]
    if (isRecord(field) && field['format'] === 'password') {
      secrets.push(`/${name}`)
    }
  }
  return connectable ? { filled, secrets } : undefined
}

/**
 * What a sign-in was made with: the configuration's fields that are neither
 * filled in by the sign-in nor secret, in a stable form. Changing one (the
 * client ID) makes the sign-in another client's.
 */
export function fingerprint(config: unknown, fields: ConnectFields, secrets: readonly string[]): string {
  if (!isRecord(config)) {
    return '{}'
  }
  const kept = Object.keys(config)
    .filter((k) => !fields.filled.includes(k) && !secrets.includes(`/${k}`) && config[k] !== undefined)
    .sort()
    .map((k) => [k, config[k]])
  return JSON.stringify(kept)
}

/** The configuration without the fields the sign-in fills in. */
export function withoutFilled(config: unknown, fields: ConnectFields): Record<string, unknown> {
  if (!isRecord(config)) {
    return {}
  }
  return Object.fromEntries(Object.entries(config).filter(([k]) => !fields.filled.includes(k)))
}
