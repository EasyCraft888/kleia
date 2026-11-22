// The native file drop of Wails v3 (E17-5). The platform hands the dropped
// files to the runtime, which reports them to Kleia's Go side only when they
// land on an element marked `data-file-drop-target`; while a file drag hovers
// such an element, the runtime gives it the `file-drop-target-active` class.

const TARGET_ATTRIBUTE = 'data-file-drop-target'
const ACTIVE_CLASS = 'file-drop-target-active'
/** The target whose files the Go side attaches (wails.DropTargetChat). */
const CHAT_TARGET = 'chat'

/**
 * Marks the whole window as the chat's drop target, while the chat is shown:
 * a file dropped anywhere in it is attached. Returns the unmarking; another
 * screen marks nothing, so its drops are ignored.
 */
export function acceptFileDrops(): () => void {
  const root = document.documentElement
  root.setAttribute(TARGET_ATTRIBUTE, CHAT_TARGET)
  return () => {
    root.removeAttribute(TARGET_ATTRIBUTE)
  }
}

/**
 * Calls `listener` when a native file drag starts or stops hovering the
 * window (macOS and Linux hand file drags to the native view, not to the
 * page's drag events). Returns the unsubscription.
 */
export function onNativeFileDrag(listener: (active: boolean) => void): () => void {
  const root = document.documentElement
  let active = root.classList.contains(ACTIVE_CLASS)
  const observer = new MutationObserver(() => {
    const now = root.classList.contains(ACTIVE_CLASS)
    if (now !== active) {
      active = now
      listener(now)
    }
  })
  observer.observe(root, { attributes: true, attributeFilter: ['class'] })
  return () => {
    observer.disconnect()
  }
}

/**
 * Ends the native drag state the runtime left on the window. On Windows the
 * runtime ignores a dragleave out of the window (no related target) and keeps
 * the class: the page's own drag events are authoritative when they come.
 */
export function clearNativeFileDrag(): void {
  document.documentElement.classList.remove(ACTIVE_CLASS)
}
