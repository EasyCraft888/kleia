import { describe, expect, it } from 'vitest'
import { createI18n } from '@/shared/i18n'
import { conversationMarkdown } from './export'
import type { Attachment, ToolCall, Turn } from './thread'

const english = createI18n('en')

const user = (text: string, attachments?: Attachment[]): Turn => ({
  role: 'user',
  text,
  toolCalls: [],
  parts: [],
  ...(attachments === undefined ? {} : { attachments }),
})

const answer = (extra: Partial<Turn>): Turn => ({ role: 'assistant', text: '', toolCalls: [], parts: [], ...extra })

const attachment = (name: string): Attachment => ({
  id: `blob-${name}`,
  name,
  mediaType: 'application/pdf',
  size: 1,
  kind: 'pdf',
  available: true,
})

const email = (id: string, object: string, extra: Partial<ToolCall> = {}): ToolCall => ({
  id,
  name: 'email.send',
  args: { subject: object },
  status: 'success',
  known: true,
  object,
  ...extra,
})

/** The lines of the file of a conversation titled "Trip" with these turns. */
const lines = (turns: Turn[], title = 'Trip') => conversationMarkdown(title, turns, english).split('\n')

describe('conversationMarkdown (F1-9)', () => {
  it('writes the title, a heading per turn and the blocks one blank line apart, ending with a line break', () => {
    const markdown = conversationMarkdown(
      'Trip',
      [
        user('Plan **three** days.'),
        answer({
          text: 'Here.',
          toolCalls: [email('1', 'Plan')],
          parts: [
            { kind: 'text', text: 'Here.' },
            { kind: 'tool', id: '1' },
          ],
        }),
      ],
      english,
    )
    expect(markdown).toBe('# Trip\n\n## User\n\nPlan **three** days.\n\n## Assistant\n\nHere.\n\n- Sent email · Plan\n')
  })

  it('names an untitled conversation as the list does', () => {
    expect(lines([], '')[0]).toBe('# New conversation')
  })

  it.each([
    ['<b>[x](http://a)</b>', '\\<b\\>\\[x\\]\\(http\\:\\/\\/a\\)\\<\\/b\\>'],
    ['# Heading', '\\# Heading'],
    ['<https://evil.example>', '\\<https\\:\\/\\/evil\\.example\\>'],
    ['a\\b', 'a\\\\b'],
    [
      '!"#$%&\'()*+,-./:;<=>?@[\\]^_`{|}~',
      '\\!\\"\\#\\$\\%\\&\\\'\\(\\)\\*\\+\\,\\-\\.\\/\\:\\;\\<\\=\\>\\?\\@\\[\\\\\\]\\^\\_\\`\\{\\|\\}\\~',
    ],
    ['one\ntwo\r\nthree\rfour', 'one two three four'],
    ['plain words', 'plain words'],
  ])('escapes %j as plain text on one line', (value, escaped) => {
    expect(lines([], value)[0]).toBe(`# ${escaped}`)
    const call = lines([answer({ toolCalls: [email('1', value)], parts: [{ kind: 'tool', id: '1' }] })])
    expect(call).toContain(`- Sent email · ${escaped}`)
  })

  it('keeps the texts of the messages as written', () => {
    const text = '# Not a title\n\n[a link](http://a)'
    expect(conversationMarkdown('', [user(text)], english)).toContain(`\n\n${text}\n`)
  })

  it('lists consecutive actions, and consecutive attachments, as one list', () => {
    const markdown = conversationMarkdown(
      'Trip',
      [
        user('See.', [attachment('a.pdf'), attachment('b.pdf')]),
        answer({
          toolCalls: [email('1', 'One'), email('2', 'Two', { status: 'refused' })],
          parts: [
            { kind: 'tool', id: '1' },
            { kind: 'tool', id: '2' },
            { kind: 'text', text: 'Done.' },
          ],
        }),
      ],
      english,
    )
    expect(markdown).toContain('See.\n\n- Attachment\\: a\\.pdf\n- Attachment\\: b\\.pdf\n\n## Assistant')
    expect(markdown).toContain('- Sent email · One\n- Sending email · Two — refused\n\nDone.\n')
  })

  it('writes only the calls of the answer itself', () => {
    const subAgent = email('sub', 'Inner')
    const turns = [answer({ toolCalls: [email('1', 'Outer'), subAgent], parts: [{ kind: 'tool', id: '1' }] })]
    expect(lines(turns)).toContain('- Sent email · Outer')
    expect(lines(turns).some((line) => line.includes('Inner'))).toBe(false)
  })

  it('writes a failed answer as a line, a stopped one as "Stopped."', () => {
    expect(lines([answer({ failure: { code: 'model.failed', params: {} } })])).toContain(
      '> The model provider returned an error\\.',
    )
    expect(lines([answer({ failure: { code: 'cancelled', params: {} } })])).toContain('> Stopped\\.')
  })

  it('writes the headings in the language of the interface', () => {
    const french = createI18n('fr')
    const markdown = conversationMarkdown('Voyage', [user('Bonjour', [attachment('a.pdf')]), answer({})], french)
    expect(markdown.split('\n')).toEqual(
      expect.arrayContaining(['## Utilisateur', '## Assistante', '- Pièce jointe \\: a\\.pdf']),
    )
  })
})
