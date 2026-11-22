import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage, toAppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { useInbox, type InboxState } from '../model/useInbox'
import { AccountFailures } from './AccountFailures'
import { EmptyState } from './EmptyState'
import { InboxList } from './InboxList'
import { MessageView } from './MessageView'

interface InboxProps {
  inbox: InboxState
  onOpen: (id: string) => void
  onOpenSettings: (() => void) | undefined
}

function Inbox({ inbox, onOpen, onOpenSettings }: InboxProps) {
  const { t } = useTranslation()
  const { page, failure, loading, refresh } = inbox
  const messages = page?.messages ?? []
  const failures = page?.errors ?? []
  let content
  if (failure !== undefined) {
    content =
      toAppError(failure).code === 'email.no_account' ? (
        <EmptyState onOpenSettings={onOpenSettings} />
      ) : (
        <div className="p-4">
          <ErrorMessage error={failure} />
        </div>
      )
  } else if (page !== undefined) {
    content = (
      <>
        {failures.length > 0 && (
          <div className="p-4 pb-2">
            <AccountFailures failures={failures} all={messages.length === 0} />
          </div>
        )}
        {messages.length > 0 ? (
          <InboxList messages={messages} onOpen={onOpen} />
        ) : (
          failures.length === 0 && <p className="p-4 text-muted-foreground">{t('email.empty')}</p>
        )}
      </>
    )
  }
  return (
    <div className="flex flex-col">
      <div className="flex justify-end px-4 pt-2">
        <Button variant="ghost" size="sm" onClick={refresh}>
          <RefreshCw aria-hidden className={loading ? 'animate-spin' : undefined} />
          {t('email.refresh')}
        </Button>
      </div>
      {content}
    </div>
  )
}

/**
 * The Emails panel: the merged inbox of every enabled account, and the
 * reading view of a message. Reading here never brings the email into a
 * conversation, and never marks it read.
 */
export interface InboxPanelProps {
  /** Opens Settings › Modules › Emails, where accounts are added. */
  onOpenSettings?: () => void
}

export function InboxPanel({ onOpenSettings }: InboxPanelProps = {}) {
  // The inbox is kept while a message is open: going back shows it again.
  const inbox = useInbox()
  const [opened, setOpened] = useState<string | undefined>(undefined)
  if (opened !== undefined) {
    return (
      <MessageView
        id={opened}
        onBack={() => {
          setOpened(undefined)
        }}
      />
    )
  }
  return <Inbox inbox={inbox} onOpen={setOpened} onOpenSettings={onOpenSettings} />
}
