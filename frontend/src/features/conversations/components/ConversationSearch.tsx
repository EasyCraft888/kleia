import { Search, ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { CommandDialog, CommandEmpty, CommandInput, CommandItem, CommandList } from '@/shared/ui/command'
import { searchConversations, type Conversation } from '../api/conversations'

export interface ConversationSearchProps {
  onOpen: (id: string) => void
}

/** "Search ⌘K" field: opens a command palette searching the conversations. */
export function ConversationSearch({ onOpen }: ConversationSearchProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [results, setResults] = useState<readonly Conversation[]>([])

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() === 'k' && (event.metaKey || event.ctrlKey)) {
        event.preventDefault()
        setOpen((value) => !value)
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [])

  useEffect(() => {
    if (!open) {
      return
    }
    let active = true
    const timer = setTimeout(() => {
      searchConversations(query)
        .then((list) => {
          if (active) {
            setResults(list)
          }
        })
        .catch(() => {
          if (active) {
            setResults([])
          }
        })
    }, 120)
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [open, query])

  return (
    <>
      <button
        type="button"
        aria-keyshortcuts="Meta+K Control+K"
        className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-md border bg-background px-2.5 text-muted-foreground hover:bg-accent"
        onClick={() => {
          setOpen(true)
        }}
      >
        <Search aria-hidden className="size-4" />
        <span>{t('shell.search')}</span>
        <span className="ml-auto font-mono text-[11px]">{t('shell.searchShortcut')}</span>
      </button>
      <CommandDialog
        open={open}
        onOpenChange={(value) => {
          setOpen(value)
          if (!value) {
            setQuery('')
          }
        }}
        title={t('conversations.searchTitle')}
        description={t('conversations.searchDescription')}
        shouldFilter={false}
      >
        <CommandInput placeholder={t('conversations.searchPlaceholder')} value={query} onValueChange={setQuery} />
        <CommandList>
          <CommandEmpty>{t('conversations.noResults')}</CommandEmpty>
          {results.map((c) => (
            <CommandItem
              key={c.id}
              value={c.id}
              onSelect={() => {
                setOpen(false)
                setQuery('')
                onOpen(c.id)
              }}
            >
              <span className="min-w-0 flex-1 truncate">{c.title === '' ? t('conversations.untitled') : c.title}</span>
              {c.tainted && (
                <ShieldAlert role="img" aria-label={t('conversations.tainted')} className="size-3.5 text-primary" />
              )}
            </CommandItem>
          ))}
        </CommandList>
      </CommandDialog>
    </>
  )
}
