import { Sparkles, Square, X } from 'lucide-react'
import { useId, useState, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { cn } from '@/shared/lib/cn'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'

/** A skill the user can invoke from the composer (an enabled one). */
export interface SkillOption {
  name: string
  description: string
}

export interface ComposerProps {
  running: boolean
  /** Step indicator while the agent works, e.g. "Step 4 · drafting". */
  progress: string | undefined
  /** The enabled skills, offered when the message starts with "/". */
  skills?: readonly SkillOption[]
  /** skill is the skill chosen for this message, if any. */
  onSend: (text: string, skill?: string) => void
  onStop: () => void
}

/** A "/" at the start, then the beginning of a name: the skill menu. */
const SLASH = /^\/([a-z0-9-]*)$/

/**
 * Composer: textarea, hint bar, step indicator and Stop while working.
 * Typing "/" lists the enabled skills, filtered as the user types; the one
 * chosen shows as a chip and is loaded for the message. Anything else,
 * "/unknown" included, is sent as plain text.
 */
export function Composer({ running, progress, skills = [], onSend, onStop }: ComposerProps) {
  const { t } = useTranslation()
  const ids = useId()
  const [text, setText] = useState('')
  const [skill, setSkill] = useState<string | undefined>(undefined)
  const [active, setActive] = useState(0)
  const [dismissed, setDismissed] = useState<string | undefined>(undefined)

  const query = skill === undefined && text !== dismissed ? SLASH.exec(text)?.[1] : undefined
  const matches = query === undefined ? [] : skills.filter((s) => s.name.startsWith(query))
  const open = matches.length > 0
  const highlighted = Math.min(active, matches.length - 1)

  const choose = (name: string) => {
    setSkill(name)
    setText('')
    setActive(0)
  }
  const submit = () => {
    if (running || text.trim() === '') {
      return
    }
    onSend(text.trim(), skill)
    setText('')
    setSkill(undefined)
  }
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (open) {
      const choice = matches[highlighted]
      switch (event.key) {
        case 'ArrowDown':
          event.preventDefault()
          setActive((highlighted + 1) % matches.length)
          return
        case 'ArrowUp':
          event.preventDefault()
          setActive((highlighted - 1 + matches.length) % matches.length)
          return
        case 'Enter':
        case 'Tab':
          if (choice !== undefined && !event.nativeEvent.isComposing) {
            event.preventDefault()
            choose(choice.name)
          }
          return
        case 'Escape':
          event.preventDefault()
          event.stopPropagation()
          setDismissed(text)
          return
      }
    }
    if (event.key === 'Backspace' && text === '' && skill !== undefined) {
      setSkill(undefined)
      return
    }
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      submit()
    }
  }

  return (
    <div className="relative max-w-[640px] rounded-md border bg-card">
      {open && (
        <ul
          id={`${ids}-skills`}
          role="listbox"
          aria-label={t('chat.skills.menu')}
          className="absolute bottom-full left-0 mb-1 max-h-60 w-full overflow-y-auto rounded-md border bg-card p-1 shadow-md"
        >
          {matches.map((s, i) => (
            <li
              key={s.name}
              id={`${ids}-skill-${s.name}`}
              role="option"
              aria-selected={i === highlighted}
              className={cn(
                'flex cursor-pointer flex-col rounded-sm px-2 py-1.5',
                i === highlighted && 'bg-selected',
              )}
              onMouseDown={(event) => {
                event.preventDefault()
                choose(s.name)
              }}
            >
              <span className="font-mono text-[13px]">/{s.name}</span>
              <span className="truncate text-[12px] text-muted-foreground">{s.description}</span>
            </li>
          ))}
        </ul>
      )}
      {skill !== undefined && (
        <div className="flex px-3 pt-2">
          <span className="inline-flex items-center gap-1 rounded-[5px] bg-brand-100 px-1.5 text-[12px] font-medium leading-[20px] text-brand-800">
            <Sparkles aria-hidden className="size-3" />
            {t('chat.skills.chip', { name: skill })}
            <button
              type="button"
              className="cursor-pointer"
              aria-label={t('chat.skills.remove', { name: skill })}
              onClick={() => {
                setSkill(undefined)
              }}
            >
              <X aria-hidden className="size-3" />
            </button>
          </span>
        </div>
      )}
      <Textarea
        aria-label={t('chat.label')}
        placeholder={t('chat.placeholder')}
        value={text}
        role={open ? 'combobox' : undefined}
        aria-expanded={open ? true : undefined}
        aria-controls={open ? `${ids}-skills` : undefined}
        aria-activedescendant={open ? `${ids}-skill-${matches[highlighted]?.name ?? ''}` : undefined}
        onChange={(event) => {
          setText(event.target.value)
          setActive(0)
        }}
        onKeyDown={onKeyDown}
      />
      <div className="flex items-center gap-2.5 border-t py-1.5 pr-1.5 pl-3 text-[12px]">
        <span className="text-muted-foreground">{t('chat.hint')}</span>
        {running ? (
          <>
            {progress !== undefined && (
              <span role="status" className="ml-auto flex items-center gap-1.5 text-foreground/70">
                <span aria-hidden className="size-1.5 rounded-full bg-primary" />
                {progress}
              </span>
            )}
            <Button
              size="sm"
              aria-keyshortcuts="Escape"
              className={progress === undefined ? 'ml-auto' : ''}
              onClick={onStop}
            >
              <Square aria-hidden className="size-3" />
              {t('chat.stop')}
              <span aria-hidden className="font-mono font-normal opacity-70">
                {t('chat.escape')}
              </span>
            </Button>
          </>
        ) : (
          <Button size="sm" variant="primary" className="ml-auto" disabled={text.trim() === ''} onClick={submit}>
            {t('chat.send')}
          </Button>
        )}
      </div>
    </div>
  )
}
