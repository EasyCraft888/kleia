import { ListTree } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'

export interface DetailsToggleProps {
  /** The thread shows the agent's steps. */
  showDetails: boolean
  onChange: (show: boolean) => void
}

/** Header toggle between the detailed thread and the answers only. */
export function DetailsToggle({ showDetails, onChange }: DetailsToggleProps) {
  const { t } = useTranslation()
  return (
    <Button
      variant="ghost"
      size="icon"
      aria-label={t('chat.details.toggle')}
      aria-pressed={showDetails}
      title={showDetails ? t('chat.details.hide') : t('chat.details.show')}
      onClick={() => {
        onChange(!showDetails)
      }}
    >
      <ListTree aria-hidden className="size-4" />
    </Button>
  )
}
