import { Sparkle } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from '@/shared/i18n'

/** The words the indicator cycles through, in order. */
export const WORKING_VERBS = [
  'thinking',
  'analysing',
  'pondering',
  'schlepping',
  'mulling',
  'untangling',
  'brewing',
  'tinkering',
  'sifting',
  'weaving',
  'polishing',
  'conjuring',
] as const

/** Time each word stays on screen. */
export const WORKING_VERB_MS = 2400

/**
 * While the agent works without writing yet: a pulsing star and a word that
 * changes every few seconds. The status keeps one name, so a screen reader
 * does not announce each word.
 */
export function WorkingIndicator() {
  const { t } = useTranslation()
  const [index, setIndex] = useState(0)
  useEffect(() => {
    const timer = window.setInterval(() => {
      setIndex((i) => (i + 1) % WORKING_VERBS.length)
    }, WORKING_VERB_MS)
    return () => {
      window.clearInterval(timer)
    }
  }, [])
  const verb = WORKING_VERBS[index] ?? 'thinking'
  return (
    <div role="status" aria-label={t('chat.working.label')} className="flex items-center gap-2 text-[13px]">
      <Sparkle aria-hidden className="size-4 fill-primary text-primary motion-safe:animate-sparkle" />
      <span
        key={verb}
        aria-hidden
        className="bg-[linear-gradient(90deg,var(--color-muted-foreground)_40%,var(--color-foreground)_50%,var(--color-muted-foreground)_60%)] bg-[length:200%_100%] bg-clip-text text-transparent motion-safe:animate-shimmer"
      >
        {t(`chat.working.verbs.${verb}`)}
      </span>
    </div>
  )
}
