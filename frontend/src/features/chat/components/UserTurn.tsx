import { Pencil } from 'lucide-react'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { formatTime } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'
import type { Turn } from '../model/thread'
import { IconButton } from './IconButton'
import { TurnAttachments } from './TurnAttachments'

export interface UserTurnProps {
  turn: Turn
  conversationId: string
  /** Sends the message again with a new text (ADR 0090); absent: no Edit (a turn running, or not saved yet). */
  onEdit?: ((text: string) => void) | undefined
  /** Tool calls follow the message: the editor says they are not undone. */
  toolsAfter?: boolean
  /** No model is configured: the edit cannot be sent (F1-5). */
  noModel?: boolean
}

/**
 * A message of the user, with its attachments. "Edit" puts the editor in the
 * place of the text; the attachments stay as they are, only the text changes.
 */
export function UserTurn({ turn, conversationId, onEdit, toolsAfter = false, noModel = false }: UserTurnProps) {
  const { t, i18n } = useTranslation()
  const [editing, setEditing] = useState(false)
  const editButton = useRef<HTMLButtonElement>(null)
  // A cancelled edit gives the focus back to Edit: the editor it was in is gone.
  const refocus = useRef(false)
  useEffect(() => {
    if (!editing && refocus.current) {
      refocus.current = false
      editButton.current?.focus()
    }
  }, [editing])
  // A run started: the editor closes, and does not come back once it ends.
  if (editing && onEdit === undefined) {
    setEditing(false)
  }
  const hasAttachments = turn.attachments !== undefined && turn.attachments.length > 0
  return (
    <div className="flex max-w-[640px] flex-col gap-1">
      <div className="text-[12px] font-medium text-muted-foreground">
        {turn.at === undefined ? t('chat.you') : t('chat.youAt', { time: formatTime(turn.at, i18n.language) })}
      </div>
      {hasAttachments && <TurnAttachments conversationId={conversationId} attachments={turn.attachments ?? []} />}
      {editing && onEdit !== undefined ? (
        <MessageEditor
          text={turn.text}
          sendable={(text) => !noModel && (text.trim() !== '' || hasAttachments)}
          toolsAfter={toolsAfter}
          onSend={(text) => {
            setEditing(false)
            onEdit(text)
          }}
          onCancel={() => {
            refocus.current = true
            setEditing(false)
          }}
        />
      ) : (
        <>
          {turn.text !== '' && (
            <div className="rounded-[12px] bg-card px-3.5 py-2.5 whitespace-pre-wrap [text-wrap:pretty]">
              {turn.text}
            </div>
          )}
          {onEdit !== undefined && (
            <div className="-ml-1.5 flex">
              <IconButton
                ref={editButton}
                aria-label={t('chat.edit.action')}
                title={t('chat.edit.action')}
                onClick={() => {
                  setEditing(true)
                }}
              >
                <Pencil aria-hidden className="size-3.5" />
              </IconButton>
            </div>
          )}
        </>
      )}
    </div>
  )
}

interface MessageEditorProps {
  text: string
  /** Whether a text can be sent. */
  sendable: (text: string) => boolean
  toolsAfter: boolean
  onSend: (text: string) => void
  onCancel: () => void
}

/** The editor of a sent message: Enter sends, Shift+Enter starts a new line, Escape cancels. */
function MessageEditor({ text: original, sendable, toolsAfter, onSend, onCancel }: MessageEditorProps) {
  const { t } = useTranslation()
  const [text, setText] = useState(original)
  const enabled = sendable(text)
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault()
      onCancel()
      return
    }
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      if (enabled) {
        onSend(text)
      }
    }
  }
  return (
    <div className="flex flex-col gap-1.5 rounded-md border bg-card">
      <Textarea
        aria-label={t('chat.edit.label')}
        value={text}
        // Opened by the user's click on Edit: the focus goes to the text.
        autoFocus
        onChange={(event) => {
          setText(event.target.value)
        }}
        onKeyDown={onKeyDown}
      />
      {toolsAfter && (
        <p role="note" className="px-3 text-[12px] text-muted-foreground">
          {t('chat.edit.toolsNotUndone')}
        </p>
      )}
      <div className="flex justify-end gap-1.5 border-t p-1.5">
        <Button variant="ghost" size="sm" onClick={onCancel}>
          {t('chat.edit.cancel')}
        </Button>
        <Button
          variant="primary"
          size="sm"
          disabled={!enabled}
          onClick={() => {
            onSend(text)
          }}
        >
          {t('chat.edit.send')}
        </Button>
      </div>
    </div>
  )
}
