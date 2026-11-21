import type { ComponentProps } from 'react'
import { cn } from '@/shared/lib/cn'

export function Input({ className, type, ...props }: ComponentProps<'input'>) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        'h-8 w-full min-w-0 rounded-md border border-input bg-background px-2.5 text-[13px] text-foreground placeholder:text-muted-foreground disabled:opacity-45 aria-invalid:border-primary',
        className,
      )}
      {...props}
    />
  )
}
