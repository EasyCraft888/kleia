import { useEffect, useState } from 'react'
import { acceptFileDrops, clearNativeFileDrag, onNativeFileDrag } from '../api/fileDrop'

/** Whether a drag carries files: text and links dragged inside the app do not. */
function carriesFiles(event: DragEvent): boolean {
  return event.dataTransfer?.types.includes('Files') === true
}

/**
 * Makes the window a drop target for files while the chat is shown, and
 * tells whether files are being dragged over it (E17-5), from the page's drag
 * events or from the native drag. Entering and leaving child elements are
 * counted, so the state holds over them; it ends when the drag leaves the
 * window, on the drop, on Esc or at the end of the drag. The page's events,
 * when they come, also end the native state the runtime may leave behind.
 */
export function useFileDrag(): boolean {
  const [page, setPage] = useState(false)
  const [native, setNative] = useState(false)

  useEffect(() => acceptFileDrops(), [])
  useEffect(() => onNativeFileDrag(setNative), [])

  useEffect(() => {
    let depth = 0
    const end = () => {
      depth = 0
      setPage(false)
      clearNativeFileDrag()
      setNative(false)
    }
    const enter = (event: DragEvent) => {
      if (carriesFiles(event)) {
        event.preventDefault()
        depth++
        setPage(true)
      }
    }
    const over = (event: DragEvent) => {
      if (carriesFiles(event)) {
        // Without it, the page refuses the drop.
        event.preventDefault()
      }
    }
    const leave = (event: DragEvent) => {
      if (carriesFiles(event)) {
        depth = Math.max(0, depth - 1)
        if (depth === 0) {
          end()
        }
      }
    }
    const drop = (event: DragEvent) => {
      if (carriesFiles(event)) {
        // The runtime reports the files to Kleia; the page never opens them.
        event.preventDefault()
      }
      end()
    }
    const key = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        end()
      }
    }
    window.addEventListener('dragenter', enter)
    window.addEventListener('dragover', over)
    window.addEventListener('dragleave', leave)
    window.addEventListener('drop', drop)
    window.addEventListener('dragend', end)
    window.addEventListener('keydown', key)
    return () => {
      window.removeEventListener('dragenter', enter)
      window.removeEventListener('dragover', over)
      window.removeEventListener('dragleave', leave)
      window.removeEventListener('drop', drop)
      window.removeEventListener('dragend', end)
      window.removeEventListener('keydown', key)
    }
  }, [])

  return page || native
}
