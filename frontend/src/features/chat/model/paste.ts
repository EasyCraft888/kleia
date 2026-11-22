/**
 * What a paste into the composer holds (E17-6), read from the paste event's
 * clipboard data: the gesture itself grants it, Kleia never reads the
 * clipboard on its own. Its files are the images of the clipboard (a
 * screenshot) and the files copied in the file manager, which WebKit hands
 * as File objects, with their name and bytes; its text is the plain text.
 */
export interface Clipboard {
  files: File[]
  text: string
}

/** A name, and that name without its extension (Finder may hide it). */
function namesOf(file: File): string[] {
  const dot = file.name.lastIndexOf('.')
  return dot > 0 ? [file.name, file.name.slice(0, dot)] : [file.name]
}

/**
 * The clipboard data of a paste event. A copy from a spreadsheet or a
 * document (Numbers, Excel, Word…) comes as text, HTML and a picture of
 * it: it is pasted as its text, without the picture.
 */
export function readClipboard(data: DataTransfer | null): Clipboard {
  if (data === null) {
    return { files: [], text: '' }
  }
  const files = Array.from(data.items)
    .filter((item) => item.kind === 'file')
    .flatMap((item) => {
      const file = item.getAsFile()
      return file === null ? [] : [file]
    })
  let all = files.length > 0 ? files : Array.from(data.files)
  let text = data.getData('text/plain')
  if (all.length > 0 && all.every(isUnnamedImage) && text.trim() !== '' && data.getData('text/html').trim() !== '') {
    all = []
  }
  // A file copied in the file manager may come with its name as text, its
  // extension hidden or not: the file is what the user pastes.
  const names = new Set(all.flatMap(namesOf))
  const lines = text.split(/\r?\n|\r/).filter((l) => l.trim() !== '')
  if (all.length > 0 && lines.length > 0 && lines.every((l) => names.has(l.trim()))) {
    text = ''
  }
  return { files: all, text }
}

/** A text longer than `threshold` characters is attached as a file, not typed in. */
export function isLongText(text: string, threshold: number): boolean {
  // A character is a code point: its UTF-16 length is never less.
  return text.length > threshold && Array.from(text).length > threshold
}

/**
 * The name a browser gives an image of the clipboard that is no file of
 * the disk (a screenshot): it is named after the time of the paste instead.
 */
const UNNAMED_IMAGE = /^image\.[a-z0-9]+$/i

/** The image has no name of its own: it is no file copied in the file manager. */
export function isUnnamedImage(file: File): boolean {
  return file.type.startsWith('image/') && (file.name === '' || UNNAMED_IMAGE.test(file.name))
}

const SIGNATURES: readonly { ext: string; magic: readonly number[]; at?: number }[] = [
  { ext: '.png', magic: [0x89, 0x50, 0x4e, 0x47] },
  { ext: '.jpg', magic: [0xff, 0xd8, 0xff] },
  { ext: '.gif', magic: [0x47, 0x49, 0x46, 0x38] },
  { ext: '.webp', magic: [0x57, 0x45, 0x42, 0x50], at: 8 },
]

const TYPE_EXTENSIONS: Readonly<Record<string, string>> = {
  'image/png': '.png',
  'image/jpeg': '.jpg',
  'image/gif': '.gif',
  'image/webp': '.webp',
}

/**
 * The extension of an image from its bytes, as Kleia detects it (the
 * declared type only when the bytes say nothing): a PNG is a .png.
 */
export function imageExtension(data: Uint8Array, declared: string): string {
  const found = SIGNATURES.find(({ magic, at = 0 }) => magic.every((b, i) => data[at + i] === b))
  return found?.ext ?? TYPE_EXTENSIONS[declared.split(';')[0]?.trim() ?? ''] ?? ''
}

/** The time of a paste in a name, "14:05", in the locale's digits. */
export function pasteTime(at: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(at)
}

function splitExtension(name: string): [string, string] {
  const dot = name.lastIndexOf('.')
  return dot > 0 ? [name.slice(0, dot), name.slice(dot)] : [name, '']
}

/**
 * `name`, or "<stem> (2)<ext>", "<stem> (3)<ext>"… when it is taken: the
 * files of the composer keep distinct names. The name is added to `taken`.
 */
export function distinctName(name: string, taken: Set<string>): string {
  const [stem, ext] = splitExtension(name)
  let out = name
  for (let n = 2; taken.has(out); n++) {
    out = `${stem} (${String(n)})${ext}`
  }
  taken.add(out)
  return out
}
