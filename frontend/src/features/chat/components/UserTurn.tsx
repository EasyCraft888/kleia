import { useTranslation } from '@/shared/i18n'
import { formatTime } from '@/shared/lib/format'
import type { Turn } from '../model/thread'

export function UserTurn({ turn }: { turn: Turn }) {
  const { t, i18n } = useTranslation()
  return (
    <div className="flex max-w-[640px] flex-col gap-1">
      <div className="text-[12px] font-medium text-muted-foreground">
        {turn.at === undefined ? t('chat.you') : t('chat.youAt', { time: formatTime(turn.at, i18n.language) })}
      </div>
      <div className="rounded-[12px] bg-card px-3.5 py-2.5 whitespace-pre-wrap [text-wrap:pretty]">{turn.text}</div>
    </div>
  )
}
