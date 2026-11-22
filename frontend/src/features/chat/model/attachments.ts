import { toAppError, type AppError } from '@/shared/errors'
import type { AttachResult } from '../api/chat'
import { toAttachment, type Attachment, type AttachmentKind } from './thread'

/**
 * Kinds Kleia can send a model today: the others fail at send with
 * attachment.kind_not_supported (E17-2). Text, PDF and office documents are
 * added by E17-9/10/11.
 */
export const SENDABLE_KINDS: ReadonlySet<AttachmentKind> = new Set<AttachmentKind>(['image'])

/** Kinds a model must read natively (ModelEntry.capabilities.reads), with their warning. */
export const NATIVE_ONLY = ['image'] as const
export type NativeKind = (typeof NATIVE_ONLY)[number]

function isNativeOnly(kind: AttachmentKind): kind is NativeKind {
  return (NATIVE_ONLY as readonly AttachmentKind[]).includes(kind)
}

/** An attachment of the composer: being registered, attached, or refused. */
export type Chip =
  | { key: string; state: 'loading'; name: string }
  | { key: string; state: 'ready'; attachment: Attachment }
  | { key: string; state: 'error'; name: string; error: AppError }

/** Why an attached file cannot be sent as things stand. */
export type ChipWarning = { reason: 'notSendable' } | { reason: 'modelCannotRead'; kind: NativeKind }

/**
 * The warning of an attachment: Kleia cannot send its kind yet, or the
 * selected model cannot read it (`reads`: the kinds it reads natively;
 * undefined: unknown, no warning).
 */
export function chipWarning(attachment: Attachment, reads: readonly string[] | undefined): ChipWarning | undefined {
  if (!SENDABLE_KINDS.has(attachment.kind)) {
    return { reason: 'notSendable' }
  }
  if (reads !== undefined && isNativeOnly(attachment.kind) && !reads.includes(attachment.kind)) {
    return { reason: 'modelCannotRead', kind: attachment.kind }
  }
  return undefined
}

/** The chip of one file's outcome. */
export function toChip(key: string, result: AttachResult): Chip {
  if (result.attachment !== undefined && result.attachment !== null) {
    return { key, state: 'ready', attachment: toAttachment(result.attachment) }
  }
  return { key, state: 'error', name: result.name, error: toAppError(result.error) }
}

/** The attachments a message would send, in order. */
export function attached(chips: readonly Chip[]): Attachment[] {
  return chips.flatMap((c) => (c.state === 'ready' ? [c.attachment] : []))
}

/** Some attached file has a warning: the message cannot be sent as it is. */
export function flagged(chips: readonly Chip[], reads: readonly string[] | undefined): boolean {
  return chips.some((c) => c.state === 'ready' && chipWarning(c.attachment, reads) !== undefined)
}

/** Sending waits for the files being registered, and is blocked by a warning. */
export function blocked(chips: readonly Chip[], reads: readonly string[] | undefined): boolean {
  return chips.some((c) => c.state === 'loading') || flagged(chips, reads)
}
