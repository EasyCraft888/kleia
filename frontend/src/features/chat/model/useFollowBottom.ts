import { useCallback, useLayoutEffect, useRef, useState } from 'react'

/** How close to the bottom, in pixels, still counts as reading it. */
export const FOLLOW_THRESHOLD = 32

function atBottom(scroller: HTMLElement): boolean {
  return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= FOLLOW_THRESHOLD
}

function sameContent(previous: readonly unknown[] | undefined, content: readonly unknown[]): boolean {
  return previous?.length === content.length && previous.every((item, index) => Object.is(item, content[index]))
}

/** Sub-pixel scroll positions: a move smaller than this is no move. */
const SLACK = 1

/** The scroller sits at its lowest position: the browser clamps it there. */
function atMost(scroller: HTMLElement): boolean {
  return scroller.scrollTop >= scroller.scrollHeight - scroller.clientHeight - SLACK
}

/**
 * Keeps a scrolling thread at its bottom while the user reads there (F1-10).
 * Scrolling up stops following, even by a few pixels; new content then
 * shows the jump button, which goes back down and focuses the thread.
 * Reaching the bottom again by hand, or a new `resetKey` (another
 * conversation, a new submission), follows again. `content` is everything
 * the thread shows: any change to it is new content. The jump button shows
 * once the user is away from the bottom while an answer runs or new content
 * arrived.
 */
export function useFollowBottom(resetKey: string, content: readonly unknown[], running: boolean) {
  const scrollerRef = useRef<HTMLElement>(null)
  const following = useRef(true)
  // The last scroll position known: written here or seen in `onScroll`. A
  // position above it is the user scrolling up, even when the content
  // arrives before the scroll event does.
  const seenTop = useRef<number | undefined>(undefined)
  const shown = useRef<{ key: string; content: readonly unknown[] } | undefined>(undefined)
  const [away, setAway] = useState(false)
  const [unseen, setUnseen] = useState(false)

  const movedUp = useCallback((scroller: HTMLElement) => {
    const previous = seenTop.current
    // Not the browser clamping the position when the content shrinks.
    return previous !== undefined && scroller.scrollTop < previous - SLACK && !atMost(scroller)
  }, [])

  // `content` is a new array on each render: its items are compared by
  // hand, so the renders the scroll state itself causes are not new content.
  useLayoutEffect(() => {
    const previous = shown.current
    if (previous?.key === resetKey && sameContent(previous.content, content)) {
      return
    }
    shown.current = { key: resetKey, content }
    const reset = previous !== undefined && previous.key !== resetKey
    if (reset) {
      following.current = true
      setAway(false)
      setUnseen(false)
    }
    const scroller = scrollerRef.current
    if (scroller === null) {
      return
    }
    // A small scroll up whose event has not come yet: not followed back.
    if (following.current && !reset && movedUp(scroller)) {
      following.current = false
      setAway(true)
    }
    if (following.current) {
      scroller.scrollTop = scroller.scrollHeight
      seenTop.current = scroller.scrollTop
    } else {
      setUnseen(true)
    }
  }, [resetKey, content, movedUp])

  const onScroll = useCallback(() => {
    const scroller = scrollerRef.current
    if (scroller === null) {
      return
    }
    const bottom = atBottom(scroller) && !movedUp(scroller)
    seenTop.current = scroller.scrollTop
    following.current = bottom
    setAway(!bottom)
    if (bottom) {
      setUnseen(false)
    }
  }, [movedUp])

  const jump = useCallback(() => {
    const scroller = scrollerRef.current
    if (scroller !== null) {
      scroller.scrollTop = scroller.scrollHeight
      seenTop.current = scroller.scrollTop
      // The button goes away: the focus stays in the thread, not on the page.
      scroller.focus({ preventScroll: true })
    }
    following.current = true
    setAway(false)
    setUnseen(false)
  }, [])

  return { scrollerRef, onScroll, showJump: away && (running || unseen), jump }
}
