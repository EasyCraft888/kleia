import type { ComponentProps, ReactNode } from 'react'
import { cn } from '@/shared/lib/cn'

export interface NavItemProps extends Omit<ComponentProps<'button'>, 'children'> {
  icon?: ReactNode
  label: ReactNode
  trailing?: ReactNode
  active?: boolean
}

/** 30px sidebar row: icon, label, trailing counter or tag. */
export function NavItem({ icon, label, trailing, active = false, className, ...props }: NavItemProps) {
  return (
    <button
      type="button"
      aria-current={active ? 'page' : undefined}
      className={cn(
        'flex h-[30px] w-full cursor-pointer items-center gap-2.5 rounded-sm px-2 text-left hover:bg-accent [&_svg]:size-4 [&_svg]:shrink-0',
        active && 'bg-selected font-semibold hover:bg-selected',
        className,
      )}
      {...props}
    >
      {icon}
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {trailing}
    </button>
  )
}

/** Sidebar section label: 12px, weight 500, sentence case, text at 62 %. */
export function SectionLabel({ children, id }: { children: ReactNode; id?: string }) {
  return (
    <div id={id} className="px-2 pt-2.5 pb-1 text-[12px] font-medium text-muted-foreground">
      {children}
    </div>
  )
}
