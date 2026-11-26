import { useTranslation } from '@/shared/i18n'
import { waitedNames, type ToolCall } from '../model/thread'

/** A wait for sub-agents (E37-3): a plain line naming them, not a tool block. */
export function WaitLine({ call }: { call: ToolCall }) {
  const { t, i18n } = useTranslation()
  const names = waitedNames(call)
  const text =
    names.length === 0
      ? t('chat.subagents.waitingAll')
      : t('chat.subagents.waiting', {
          names: new Intl.ListFormat(i18n.language, { type: 'conjunction' }).format(names),
        })
  return <p className="text-[13px] text-muted-foreground">{text}</p>
}
