import { act, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { FOLLOW_THRESHOLD, useFollowBottom } from './useFollowBottom'

const WINDOW = 400
const THREAD = 2000

/** A scroller with a faked geometry: jsdom does no layout. */
function scroller() {
  const element = document.createElement('section')
  const page = { scrollHeight: THREAD, scrollTop: 0 }
  Object.defineProperty(element, 'scrollHeight', { configurable: true, get: () => page.scrollHeight })
  Object.defineProperty(element, 'clientHeight', { configurable: true, value: WINDOW })
  Object.defineProperty(element, 'scrollTop', {
    configurable: true,
    get: () => page.scrollTop,
    set: (value: number) => {
      page.scrollTop = Math.min(Math.max(0, value), page.scrollHeight - WINDOW)
    },
  })
  return { element, page }
}

function setup(running = false) {
  const { element, page } = scroller()
  const hook = renderHook(
    ({ resetKey, content }: { resetKey: string; content: unknown[] }) => useFollowBottom(resetKey, content, running),
    { initialProps: { resetKey: 'c1:1', content: ['first'] } },
  )
  hook.result.current.scrollerRef.current = element
  const scrollTo = (position: number) => {
    element.scrollTop = position
    act(() => {
      hook.result.current.onScroll()
    })
  }
  const bottom = () => page.scrollHeight - WINDOW
  return { hook, page, element, scrollTo, bottom }
}

describe('useFollowBottom', () => {
  // Reached from above: scrolling up from the bottom, even by 31 px, leaves it.
  it('still follows 31 px above the bottom, reached scrolling down', () => {
    const { hook, element, scrollTo, bottom } = setup()
    scrollTo(500)
    scrollTo(bottom() - (FOLLOW_THRESHOLD - 1))
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    expect(element.scrollTop).toBe(bottom())
    expect(hook.result.current.showJump).toBe(false)
  })

  it('stops following 33 px above the bottom and offers the jump', () => {
    const { hook, element, scrollTo, bottom } = setup()
    const reading = bottom() - (FOLLOW_THRESHOLD + 1)
    scrollTo(reading)
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    expect(element.scrollTop).toBe(reading)
    expect(hook.result.current.showJump).toBe(true)
  })

  it('stops following on a small scroll up from the bottom', () => {
    const { hook, page, element, scrollTo, bottom } = setup()
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    expect(element.scrollTop).toBe(bottom())
    const reading = bottom() - 10
    scrollTo(reading)
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk', 'more'] })
    expect(element.scrollTop).toBe(reading)
    expect(hook.result.current.showJump).toBe(true)
  })

  it('stops following on a small scroll up whose event comes after the new content', () => {
    const { hook, page, element, bottom } = setup()
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    const reading = bottom() - 10
    element.scrollTop = reading
    page.scrollHeight += 5
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk', 'more'] })
    expect(element.scrollTop).toBe(reading)
    expect(hook.result.current.showJump).toBe(true)
    act(() => {
      hook.result.current.onScroll()
    })
    expect(hook.result.current.showJump).toBe(true)
  })

  it('follows again once back at the bottom after a small scroll up', () => {
    const { hook, page, element, scrollTo, bottom } = setup()
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    scrollTo(bottom() - 10)
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk', 'more'] })
    scrollTo(bottom())
    expect(hook.result.current.showJump).toBe(false)
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk', 'more', 'again'] })
    expect(element.scrollTop).toBe(bottom())
  })

  it('keeps following when shorter content clamps the position', () => {
    const { hook, page, element, bottom } = setup()
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    // The browser clamps the position to the new, lower bottom.
    page.scrollHeight -= 300
    page.scrollTop = bottom()
    hook.rerender({ resetKey: 'c1:1', content: ['first'] })
    act(() => {
      hook.result.current.onScroll()
    })
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'other'] })
    expect(element.scrollTop).toBe(bottom())
    expect(hook.result.current.showJump).toBe(false)
  })

  it('offers the jump while an answer runs, before any new content', () => {
    const { hook, scrollTo } = setup(true)
    scrollTo(500)
    expect(hook.result.current.showJump).toBe(true)
  })

  it('does not offer the jump away from the bottom with nothing new', () => {
    const { hook, scrollTo } = setup()
    scrollTo(500)
    expect(hook.result.current.showJump).toBe(false)
  })

  it('follows again once the user scrolls back down by hand', () => {
    const { hook, page, element, scrollTo, bottom } = setup()
    scrollTo(500)
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    expect(hook.result.current.showJump).toBe(true)
    scrollTo(bottom())
    expect(hook.result.current.showJump).toBe(false)
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk', 'more'] })
    expect(element.scrollTop).toBe(bottom())
  })

  it('follows again when another conversation opens', () => {
    const { hook, element, scrollTo, bottom } = setup()
    scrollTo(500)
    hook.rerender({ resetKey: 'c2:1', content: ['other'] })
    expect(element.scrollTop).toBe(bottom())
    expect(hook.result.current.showJump).toBe(false)
  })

  it('jumps to the bottom and follows again', () => {
    const { hook, page, element, scrollTo, bottom } = setup()
    element.tabIndex = -1
    document.body.append(element)
    scrollTo(500)
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk'] })
    act(() => {
      hook.result.current.jump()
    })
    expect(element.scrollTop).toBe(bottom())
    expect(hook.result.current.showJump).toBe(false)
    // The button goes away: the focus stays in the thread.
    expect(document.activeElement).toBe(element)
    page.scrollHeight += 200
    hook.rerender({ resetKey: 'c1:1', content: ['first', 'chunk', 'more'] })
    expect(element.scrollTop).toBe(bottom())
    element.remove()
  })
})
