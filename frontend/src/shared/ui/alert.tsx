import { cva, type VariantProps } from 'class-variance-authority'
import type { ComponentProps } from 'react'
import { cn } from '@/shared/lib/cn'

// shadcn/ui Alert, with a "taint" variant on the accent ramps: visible but
// not alarming (no solid red, no animation).
const alertVariants = cva('flex w-full items-center gap-2.5 text-[13px] [&_svg]:size-4 [&_svg]:shrink-0', {
  variants: {
    variant: {
      default: 'rounded-md border bg-card px-4 py-3 text-card-foreground',
      taint: 'border-b border-brand-300 bg-brand-100 px-5 py-2 text-brand-800',
    },
  },
  defaultVariants: { variant: 'default' },
})

export function Alert({ className, variant, ...props }: ComponentProps<'div'> & VariantProps<typeof alertVariants>) {
  return <div data-slot="alert" role="status" className={cn(alertVariants({ variant }), className)} {...props} />
}

export function AlertDescription({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="alert-description" className={cn('min-w-0 flex-1', className)} {...props} />
}
