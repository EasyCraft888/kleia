import { toAppError, type AppError } from '@/shared/errors'
import type { AttachmentRef, AttachResult, SummaryEstimate } from '../api/chat'
import { toAttachment, type Attachment, type AttachmentKind } from './thread'

/** Kinds the model reads as their transcript, made once the file is attached (E17-13). */
export function isTranscribed(kind: AttachmentKind): boolean {
  return kind === 'audio' || kind === 'video'
}

/**
 * The transcription of an audio or a video, on its chip (E17-13): running
 * (its percent), done, cancelled, failed (its error), or waiting for the
 * speech model, of `size` bytes still to download.
 */
export type TranscriptionStep =
  | { step: 'running'; percent: number }
  | { step: 'done' }
  | { step: 'cancelled' }
  | { step: 'failed'; error: AppError }
  | { step: 'modelMissing'; size: number }

/** The download of the speech model, shared by every chip waiting for it. */
export type SpeechDownload = { state: 'idle' } | { state: 'running'; percent: number } | { state: 'failed'; error: AppError }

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
 * An audio or a video has its `transcription` (E17-13).
 */
export type Chip =
  | { key: string; state: 'loading'; name: string }
  | { key: string; state: 'ready'; attachment: Attachment; summary?: SummaryStep; pasted?: string; transcription?: TranscriptionStep }
  | { key: string; state: 'error'; name: string; error: AppError }

/** Why an attached file cannot be sent as things stand. */
export type ChipWarning = { reason: 'modelCannotRead'; kind: NativeKind } | { reason: 'noText' }

/**
 * The warning of an attachment: the selected model cannot read it (`reads`: the kinds it reads natively;
 * undefined: unknown, no warning): an image for a model without vision, a
 * PDF with no selectable text for a model that only reads the text of PDFs
 * (E17-10).
 */
export function chipWarning(attachment: Attachment, reads: readonly string[] | undefined): ChipWarning | undefined {
  if (reads !== undefined && isNativeOnly(attachment.kind) && !reads.includes(attachment.kind)) {
    return { reason: 'modelCannotRead', kind: attachment.kind }
  }
  if (reads !== undefined && attachment.kind === 'pdf' && attachment.noText === true && !reads.includes('pdf')) {
    return { reason: 'noText' }
  }
  return undefined
}

/**
 * The chips as the selected model reads them: a PDF it reads natively is
 * sent whole, so the text budget does not apply to it (E17-10); a refused
 * send can still report it over the budget (withRefusal), when it is over
 * what the model reads natively in one request.
 */
export function readNatively(chips: readonly Chip[], reads: readonly string[] | undefined): readonly Chip[] {
  if (reads?.includes('pdf') !== true) {
    return chips
  }
  return chips.map((c) => {
    if (c.state !== 'ready' || c.attachment.kind !== 'pdf' || (c.attachment.overflow === undefined && c.attachment.derived === undefined)) {
      return c
    }
    const attachment = { ...c.attachment }
    delete attachment.overflow
    delete attachment.derived
    return { ...c, attachment }
  })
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

/** An audio or a video whose transcript is not made yet: sending waits for it, or for its removal. */
export function untranscribed(chip: Chip): boolean {
  return chip.state === 'ready' && isTranscribed(chip.attachment.kind) && chip.transcription?.step !== 'done'
}

/**
 * Sending waits for the files being registered, the choices on texts over
 * the budget and the transcripts of audio and video, and is blocked by a
 * warning.
 */
export function blocked(chips: readonly Chip[], reads: readonly string[] | undefined): boolean {
  return chips.some((c) => c.state === 'loading' || undecided(c) || untranscribed(c)) || flagged(chips, reads)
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
