import { cva, type VariantProps } from 'class-variance-authority'
import type { ComponentProps } from 'react'
import { cn } from '@/shared/lib/cn'

// shadcn/ui Badge, with the mockup tags (.tag, .tag-outline, accent tag).
const badgeVariants = cva(
  'inline-flex items-center gap-1 whitespace-nowrap rounded-[5px] px-1.5 text-[11px] font-medium leading-[18px]',
  {
    variants: {
      variant: {
        default: 'bg-selected text-foreground',
        outline: 'border border-border text-foreground',
        accent: 'bg-brand-100 text-brand-800',
        'accent-outline': 'border border-primary text-primary',
        count:
          'min-w-[15px] justify-center rounded-full bg-primary px-[3px] text-[10px] font-semibold leading-[15px] text-primary-foreground',
      },
    },
    defaultVariants: { variant: 'default' },
  },
)

export type BadgeProps = ComponentProps<'span'> & VariantProps<typeof badgeVariants>

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span data-slot="badge" className={cn(badgeVariants({ variant }), className)} {...props} />
}

export { badgeVariants }
