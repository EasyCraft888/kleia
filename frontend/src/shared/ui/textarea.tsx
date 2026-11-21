import type { ComponentProps } from 'react'
import { cn } from '@/shared/lib/cn'

export function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'field-sizing-content min-h-11 w-full resize-none bg-transparent px-3 py-2.5 text-[14px] leading-normal text-foreground outline-none placeholder:text-muted-foreground disabled:opacity-45',
        className,
      )}
      {...props}
    />
  )
}
