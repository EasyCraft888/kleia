import { useTranslation } from '@/shared/i18n'
import type { Conversation } from '../api/conversations'
import { ConversationRow } from './ConversationRow'

export interface ConversationListProps {
  conversations: readonly Conversation[]
  activeId: string | undefined
  onOpen: (id: string) => void
  onPin: (id: string, pinned: boolean) => void
  onRename: (id: string, title: string) => void
  onExport: (id: string, title: string) => void
  onDelete: (id: string) => void
  /** Reference date for relative days (tests). */
  now?: Date
}

function Section({
  id,
  label,
  items,
  props,
}: {
  id: string
  label: string
  items: readonly Conversation[]
  props: ConversationListProps
}) {
  if (items.length === 0) {
    return null
  }
  const now = props.now ?? new Date()
  return (
    <section aria-labelledby={id}>
      <h2 id={id} className="px-2 pt-2 pb-1 text-[12px] font-medium text-muted-foreground">
        {label}
      </h2>
      <ul className="flex flex-col gap-px">
        {items.map((c) => (
          <li key={c.id}>
            <ConversationRow
              conversation={c}
              active={c.id === props.activeId}
              now={now}
              onOpen={props.onOpen}
              onPin={props.onPin}
              onRename={props.onRename}
              onExport={props.onExport}
              onDelete={props.onDelete}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}

/** Sections "Pinned" then "Recent" (Sidebar v2). */
export function ConversationList(props: ConversationListProps) {
  const { t } = useTranslation()
  const pinned = props.conversations.filter((c) => c.pinned)
  const recent = props.conversations.filter((c) => !c.pinned)
  return (
    <div aria-label={t('conversations.list')} role="group" className="flex flex-col gap-px">
      <Section id="conversations-pinned" label={t('conversations.pinned')} items={pinned} props={props} />
      <Section id="conversations-recent" label={t('conversations.recent')} items={recent} props={props} />
      {props.conversations.length === 0 && (
        <p className="px-2 py-1 text-[12px] text-muted-foreground">{t('conversations.empty')}</p>
      )}
    </div>
  )
}
