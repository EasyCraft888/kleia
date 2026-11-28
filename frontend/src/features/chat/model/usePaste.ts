import { useCallback, useEffect, useRef, type ClipboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { attachmentLimits, type ComposerLimits } from '../api/chat'
import type { Chip } from './attachments'
import { distinctName, imageExtension, isLongText, isUnnamedImage, pasteTime, readClipboard } from './paste'
import type { PastedFile } from './useAttachments'

/** The threshold of pasted text until Kleia tells its setting (attachments.paste_text_chars). */
export const DEFAULT_PASTE_TEXT_CHARS = 5000

/** The limits until Kleia tells its settings: the sizes are checked by Kleia when it is not known here. */
const DEFAULT_LIMITS: ComposerLimits = {
  pasteTextChars: DEFAULT_PASTE_TEXT_CHARS,
  maxFileBytes: 0,
  maxMessageBytes: 0,
  maxAudioSeconds: 0,
}

const TEXT_TYPE = 'text/plain; charset=utf-8'

async function read(file: File): Promise<Uint8Array | undefined> {
  try {
    return new Uint8Array(await file.arrayBuffer())
  } catch {
    // A folder copied in the file manager, a file gone since.
    return undefined
  }
}

function chipName(chip: Chip): string {
  return chip.state === 'ready' ? chip.attachment.name : chip.name
}

export interface PasteTarget {
  /** The chips of the composer: a pasted file gets a name none of them has. */
  chips: readonly Chip[]
  /** Attaches the files of a paste. */
  paste: (files: readonly PastedFile[], limits: Promise<ComposerLimits>) => void
  /** Types a text in at the cursor, as a paste would. */
  insert: (text: string) => void
}

/**
 * The paste handler of the composer's field (E17-6). The clipboard is read
 * from the paste event only, the user's gesture: an image or a file copied
 * in the file manager is attached (an image without a name of its own as
 * "Pasted image 14:05"), and a text longer than the setting is attached as
 * "Pasted text.txt" instead of filling the field. A shorter text alone is
 * left to the field, as before; beside files, it is typed in. The files
 * show loading as soon as they are pasted, before they are read.
 */
export interface PasteHandlers {
  onPaste: (event: ClipboardEvent<HTMLTextAreaElement>) => void
  /** The field got the focus: the settings are read again before a paste. */
  onFocus: () => void
}

export function usePaste({ chips, paste, insert }: PasteTarget): PasteHandlers {
  const { t, i18n } = useTranslation()
  const limits = useRef(DEFAULT_LIMITS)
  const names = useRef(chips)
  useEffect(() => {
    names.current = chips
  }, [chips])

  // The settings may change while the composer is shown (the file edited
  // by hand; no event tells it): they are read again when the field gets
  // the focus, and at each paste, for the next one and its file sizes.
  const refresh = useCallback(
    (): Promise<ComposerLimits> =>
      attachmentLimits()
        .then((fresh) => {
          limits.current = fresh
          return fresh
        })
        .catch(() => limits.current),
    [],
  )
  useEffect(() => {
    void refresh()
  }, [refresh])

  const onFocus = useCallback(() => {
    void refresh()
  }, [refresh])

  const onPaste = useCallback(
    (event: ClipboardEvent<HTMLTextAreaElement>) => {
      const { files, text } = readClipboard(event.clipboardData)
      const long =
        text !== '' &&
        isLongText(text, limits.current.pasteTextChars > 0 ? limits.current.pasteTextChars : DEFAULT_PASTE_TEXT_CHARS)
      const fresh = refresh()
      if (files.length === 0 && !long) {
        // A short text: the field pastes it, as before.
        return
      }
      event.preventDefault()
      if (text !== '' && !long) {
        insert(text)
      }
      const time = pasteTime(new Date(), i18n.language)
      const taken = new Set(names.current.map(chipName))
      const named = (name: string) => (name === '' ? name : distinctName(name, taken))
      const pasted: PastedFile[] = files.map((file) => ({
        // Named before it is read: an image after its declared type.
        name: named(
          isUnnamedImage(file)
            ? t('chat.attachments.pastedImage', { time }) + imageExtension(new Uint8Array(), file.type)
            : file.name,
        ),
        mediaType: file.type,
        size: file.size,
        read: () => read(file),
      }))
      if (long) {
        const data = new TextEncoder().encode(text)
        pasted.push({
          name: named(`${t('chat.attachments.pastedText')}.txt`),
          mediaType: TEXT_TYPE,
          size: data.length,
          read: () => Promise.resolve(data),
          text,
        })
      }
      paste(pasted, fresh)
    },
    [i18n.language, insert, paste, refresh, t],
  )
  return { onPaste, onFocus }
}
