import { Square } from 'lucide-react'
import { useState, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Textarea } from '@/shared/ui/textarea'

export interface ComposerProps {
  running: boolean
  /** Step indicator while the agent works, e.g. "Step 4 · drafting". */
  progress: string | undefined
  onSend: (text: string) => void
  onStop: () => void
}

/** Composer: textarea, hint bar, step indicator and Stop while working. */
export function Composer({ running, progress, onSend, onStop }: ComposerProps) {
  const { t } = useTranslation()
  const [text, setText] = useState('')

  const submit = () => {
    if (running || text.trim() === '') {
      return
    }
    onSend(text.trim())
    setText('')
  }
  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault()
      submit()
    }
  }

  return (
    <div className="max-w-[640px] rounded-md border bg-card">
      <Textarea
        aria-label={t('chat.label')}
        placeholder={t('chat.placeholder')}
        value={text}
        onChange={(event) => {
          setText(event.target.value)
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
