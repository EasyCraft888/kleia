import { useEffect, useRef, useState } from 'react'

/**
 * Puts text on the clipboard. The asynchronous Clipboard API needs a secure
 * context, which a WebView's custom scheme may not be: the selection-based
 * copy is the fallback.
 */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    const area = document.createElement('textarea')
    area.value = text
    area.setAttribute('readonly', '')
    area.style.position = 'fixed'
    area.style.opacity = '0'
    document.body.append(area)
    area.select()
    try {
      // Deprecated, yet the only copy left without the Clipboard API.
      // eslint-disable-next-line @typescript-eslint/no-deprecated
      return document.execCommand('copy')
    } finally {
      area.remove()
    }
  }
}

/** How long a copy button reads "Copied". */
const CONFIRM_MS = 1600

/** A copy action and whether it just succeeded, for the button's feedback. */
export function useCopy(): { copied: boolean; copy: (text: string) => void } {
  const [copied, setCopied] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(
    () => () => {
      clearTimeout(timer.current)
    },
    [],
  )
  const copy = (text: string) => {
    void copyText(text).then((ok) => {
      if (!ok) {
        return
      }
      setCopied(true)
      clearTimeout(timer.current)
      timer.current = setTimeout(() => {
        setCopied(false)
      }, CONFIRM_MS)
    })
  }
  return { copied, copy }
}

/** Tab-separated rows of a rendered table, as a spreadsheet pastes them. */
export function tableToTsv(table: HTMLTableElement): string {
  const clean = (cell: Element) => cell.textContent.replace(/\s+/g, ' ').trim()
  return Array.from(table.rows)
    .map((row) => Array.from(row.cells).map(clean).join('\t'))
    .join('\n')
}

/**
 * Marks the reader's own controls (code header, collapse toggle, diagram
 * toolbar…): they are not part of the text, so copy and find skip them.
 */
export const CHROME = 'data-md-chrome'

/** Text of rendered Markdown, with its line breaks, without the reader's controls. */
export function plainText(element: HTMLElement): string {
  // innerText follows the layout (line breaks): the controls are hidden
  // for the time of the read, by the stylesheet rule on this attribute.
  element.setAttribute('data-md-copying', '')
  try {
    const text = (element as { innerText?: string }).innerText
    if (text !== undefined) {
      return text.trim()
    }
    // jsdom has no innerText (no layout): the text of a copy without the
    // controls is the fallback.
    const copy = element.cloneNode(true) as HTMLElement
    for (const chrome of copy.querySelectorAll(`[${CHROME}]`)) {
      chrome.remove()
    }
    return copy.textContent.trim()
  } finally {
    element.removeAttribute('data-md-copying')
  }
}
