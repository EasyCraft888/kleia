import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'

export interface SidePanelProps {
  icon?: ReactNode
  title: string
  /** Filter tag shown next to the title (e.g. "#committee"). */
  filter?: ReactNode
  onClose: () => void
  children: ReactNode
}

/** Right panel: 52px header (icon, title, filter tag, close button). */
export function SidePanel({ icon, title, filter, onClose, children }: SidePanelProps) {
  const { t } = useTranslation()
  return (
    <aside aria-label={title} className="flex h-full min-w-0 flex-col bg-background">
      <div className="flex h-[52px] flex-none items-center gap-2.5 border-b pr-2 pl-4 [&_svg]:size-4">
        {icon}
        <h2 className="truncate text-[15px] font-semibold">{title}</h2>
        {filter}
        <Button variant="ghost" size="icon" aria-label={t('shell.closePanel')} className="ml-auto" onClick={onClose}>
          <X aria-hidden />
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto">{children}</div>
    </aside>
  )
}
