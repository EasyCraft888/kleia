import { Ellipsis, FileDown, Pencil, Pin, PinOff, ShieldAlert, Trash2 } from 'lucide-react'
import { useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { formatListDate } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/shared/ui/dropdown-menu'
import { Input } from '@/shared/ui/input'
import type { Conversation } from '../api/conversations'

export interface ConversationRowProps {
  conversation: Conversation
  active: boolean
  now: Date
  onOpen: (id: string) => void
  onPin: (id: string, pinned: boolean) => void
  onRename: (id: string, title: string) => void
  /** Exports the conversation as Markdown (F1-9), with the title it shows. */
  onExport: (id: string, title: string) => void
  onDelete: (id: string) => void
}

/** 30px row: truncated title, tainted icon, time or relative day, actions. */
export function ConversationRow({
  conversation,
  active,
  now,
  onOpen,
  onPin,
  onRename,
  onExport,
  onDelete,
}: ConversationRowProps) {
  const { t, i18n } = useTranslation()
  const [editing, setEditing] = useState(false)
  const [confirming, setConfirming] = useState(false)
  // The title field, or the confirmation, opens once the menu has closed:
  // otherwise the menu gives the focus back to its trigger and takes it from
  // them.
  const next = useRef<'rename' | 'delete' | undefined>(undefined)
  const title = conversation.title === '' ? t('conversations.untitled') : conversation.title

  if (editing) {
    const finish = (value: string | undefined) => {
      setEditing(false)
      if (value !== undefined && value.trim() !== '' && value.trim() !== conversation.title) {
        onRename(conversation.id, value)
      }
    }
    const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
      if (event.key === 'Enter') {
        finish(event.currentTarget.value)
      } else if (event.key === 'Escape') {
        finish(undefined)
      }
    }
    return (
      <Input
        autoFocus
        aria-label={t('conversations.titleLabel')}
        defaultValue={conversation.title}
        className="h-[30px]"
        onKeyDown={onKeyDown}
        onBlur={(event) => {
          finish(event.currentTarget.value)
        }}
      />
    )
  }

  return (
    <div
      className={cn(
        'group flex h-[30px] items-center rounded-sm hover:bg-accent',
        active && 'bg-selected font-semibold hover:bg-selected',
      )}
    >
      <button
        type="button"
        aria-current={active ? 'page' : undefined}
        className="flex h-full min-w-0 flex-1 cursor-pointer items-center gap-1.5 pl-2 text-left"
        onClick={() => {
          onOpen(conversation.id)
        }}
      >
        <span className="min-w-0 flex-1 truncate">{title}</span>
        {conversation.tainted && (
          <ShieldAlert role="img" aria-label={t('conversations.tainted')} className="size-3.5 flex-none text-primary" />
        )}
        <span className="text-[11px] font-normal text-muted-foreground">
          {formatListDate(conversation.updatedAt, now, i18n.language)}
        </span>
      </button>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t('conversations.actions', { title })}
          className="ml-0.5 inline-flex size-6 flex-none cursor-pointer items-center justify-center rounded-sm text-muted-foreground opacity-0 group-hover:opacity-100 hover:bg-accent focus-visible:opacity-100 data-[state=open]:opacity-100"
        >
          <Ellipsis aria-hidden className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          onCloseAutoFocus={(event) => {
            const action = next.current
            next.current = undefined
            if (action !== undefined) {
              event.preventDefault()
              if (action === 'rename') {
                setEditing(true)
              } else {
                setConfirming(true)
              }
            }
          }}
        >
          <DropdownMenuItem
            onSelect={() => {
              onPin(conversation.id, !conversation.pinned)
            }}
          >
            {conversation.pinned ? <PinOff aria-hidden /> : <Pin aria-hidden />}
            {conversation.pinned ? t('conversations.unpin') : t('conversations.pin')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => {
              next.current = 'rename'
            }}
          >
            <Pencil aria-hidden />
            {t('conversations.rename')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => {
              onExport(conversation.id, title)
            }}
          >
            <FileDown aria-hidden />
            {t('conversations.export')}
          </DropdownMenuItem>
          <DropdownMenuItem
            className="text-destructive focus:text-destructive [&_svg]:text-destructive"
            onSelect={() => {
              next.current = 'delete'
            }}
          >
            <Trash2 aria-hidden />
            {t('conversations.delete')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent role="alertdialog" className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('conversations.confirmDelete.title', { title })}</DialogTitle>
            <DialogDescription>{t('conversations.confirmDelete.description')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              onClick={() => {
                setConfirming(false)
              }}
            >
              {t('conversations.confirmDelete.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                setConfirming(false)
                onDelete(conversation.id)
              }}
            >
              {t('conversations.confirmDelete.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
