import { toAppError, type AppError } from '@/shared/errors'
import type { AttachmentRef, AttachResult, SummaryEstimate } from '../api/chat'
import { toAttachment, type Attachment, type AttachmentKind } from './thread'

/**
 * Kinds Kleia can send a model today: the others fail at send with
 * attachment.kind_not_supported (E17-2). PDF and office documents are added
 * by E17-10/11.
 */
export const SENDABLE_KINDS: ReadonlySet<AttachmentKind> = new Set<AttachmentKind>(['image', 'text'])

/** Kinds a model must read natively (ModelEntry.capabilities.reads), with their warning. */
export const NATIVE_ONLY = ['image'] as const
export type NativeKind = (typeof NATIVE_ONLY)[number]

function isNativeOnly(kind: AttachmentKind): kind is NativeKind {
  return (NATIVE_ONLY as readonly AttachmentKind[]).includes(kind)
}

/**
 * The summary of a text over the budget, on its chip (E17-9): estimated,
 * shown for the user to confirm (`selected`: by the conversation's model),
 * being made (`local`: by the local model), or failed (`fallback`: the
 * estimate of a retry with the conversation's model, after the local one
 * failed).
 */
export type SummaryStep =
  | { step: 'estimating' }
  | { step: 'confirm'; estimate: SummaryEstimate; selected: boolean }
  | { step: 'running'; done: number; total: number; local: boolean }
  | { step: 'failed'; error: AppError; fallback?: SummaryEstimate }

/**
 * An attachment of the composer: being registered, attached, or refused. A
 * text over the text budget gets the user's choice as its `derived` (the
 * head, or the summary once made), and `summary` while it is summarized.
 * A pasted text keeps its text in `pasted`, to paste it back as text (E17-6).
 */
export type Chip =
  | { key: string; state: 'loading'; name: string }
  | { key: string; state: 'ready'; attachment: Attachment; summary?: SummaryStep; pasted?: string }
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

/** A text over the text budget the user has not chosen for yet, or being summarized. */
export function undecided(chip: Chip): boolean {
  return chip.state === 'ready' && chip.attachment.overflow !== undefined && (chip.attachment.derived === undefined || chip.summary !== undefined)
}

/** Sending waits for the files being registered and the choices on texts over the budget, and is blocked by a warning. */
export function blocked(chips: readonly Chip[], reads: readonly string[] | undefined): boolean {
  return chips.some((c) => c.state === 'loading' || undecided(c)) || flagged(chips, reads)
}

/** The ref of an attachment to send: its choice for a text over the budget. */
export function toRef(attachment: Attachment): AttachmentRef {
  const ref: AttachmentRef = { id: attachment.id, name: attachment.name }
  if (attachment.derived?.mode === 'truncated') {
    ref.overflow = 'truncate'
  } else if (attachment.derived?.mode === 'summary') {
    ref.overflow = 'summary'
  }
  return ref
}

/**
 * The chips with the overflow a refused send reported (attachment.over_budget:
 * the model's context window is smaller than the budget the file was checked
 * against when it was attached): the user chooses on its chip.
 */
export function withRefusal(chips: readonly Chip[], refusal: AppError | undefined): readonly Chip[] {
  if (refusal?.code !== 'attachment.over_budget') {
    return chips
  }
  const { name, size, limit, lines, keptLines } = refusal.params
  return chips.map((c) =>
    c.state === 'ready' && c.attachment.name === name && c.attachment.derived === undefined
      ? {
          ...c,
          attachment: {
            ...c.attachment,
            overflow: { size: Number(size), limit: Number(limit), lines: Number(lines), keptLines: Number(keptLines) },
          },
        }
      : c,
  )
}
