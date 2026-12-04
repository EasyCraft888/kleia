import type { ComponentProps } from 'react'

/** A small icon-only button of a message's actions (copy, edit): its aria-label names it. */
export function IconButton(props: Omit<ComponentProps<'button'>, 'className' | 'type'>) {
  return (
    <button
      type="button"
      className="inline-flex size-7 cursor-pointer items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      {...props}
    />
  )
}
