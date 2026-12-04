import type { i18n as I18n } from 'i18next'
import { errorMessage, translatorOf } from '@/shared/errors'
import { activityLine } from './activity'
import type { ThreadError, Turn } from './thread'

/**
 * The ASCII punctuation CommonMark lets a backslash escape: escaped, a line
 * Kleia writes reads as the plain text it is, never as a heading, a link,
 * an autolink or markup.
 */
const ESCAPABLE = /[!"#$%&'()*+,\-./:;<=>?@[\\\]^_`{|}~]/g

/** A value written on one line of the file, as plain text: escaped, its line breaks made spaces. */
function escapeMarkdown(value: string): string {
  return value.replace(ESCAPABLE, '\\$&').replace(/\r\n|\r|\n/g, ' ')
}

/** The line of an answer that failed: "Stopped." for a cancelled one, else its error message. */
function failureLine(failure: ThreadError, i18n: I18n): string {
  const message = failure.code === 'cancelled' ? i18n.t('chat.stopped') : errorMessage(translatorOf(i18n), failure)
  return `> ${escapeMarkdown(message)}`
}

/** The blocks of a turn: its heading, then its texts and its lines, consecutive lines as one list. */
function turnBlocks(turn: Turn, i18n: I18n): string[] {
  const { t } = i18n
  const blocks: string[] = [turn.role === 'user' ? `## ${t('chat.export.user')}` : `## ${t('chat.export.assistant')}`]
  let list: string[] = []
  const flush = () => {
    if (list.length > 0) {
      blocks.push(list.join('\n'))
      list = []
    }
  }
  const text = (value: string) => {
    flush()
    if (value.trim() !== '') {
      blocks.push(value)
    }
  }
  if (turn.role === 'user') {
    text(turn.text)
    for (const attachment of turn.attachments ?? []) {
      list.push(`- ${escapeMarkdown(t('chat.export.attachment', { name: attachment.name }))}`)
    }
  } else {
    // Only the calls of the answer itself: those its parts name.
    for (const part of turn.parts) {
      if (part.kind === 'text') {
        text(part.text)
        continue
      }
      const call = turn.toolCalls.find((candidate) => candidate.id === part.id)
      if (call !== undefined) {
        list.push(`- ${escapeMarkdown(activityLine(call, t))}`)
      }
    }
  }
  flush()
  if (turn.failure !== undefined) {
    blocks.push(failureLine(turn.failure, i18n))
  }
  return blocks
}

/**
 * A conversation as one Markdown file (F1-9): its title, then each turn
 * under a "User" or "Assistant" heading, with, in the order they happened,
 * the texts as written, one line per action of the assistant, one line per
 * attachment by its name, and a line for an answer that failed. The blocks
 * are one blank line apart; the file ends with a line break. What the
 * model or a file named (the title, an action's object, an attachment's
 * name) is escaped; the texts of the messages are Markdown already.
 */
export function conversationMarkdown(title: string, turns: readonly Turn[], i18n: I18n): string {
  const heading = `# ${escapeMarkdown(title === '' ? i18n.t('conversations.untitled') : title)}`
  return `${[heading, ...turns.flatMap((turn) => turnBlocks(turn, i18n))].join('\n\n')}\n`
}
