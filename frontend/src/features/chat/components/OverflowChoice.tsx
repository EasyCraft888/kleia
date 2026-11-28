import { LoaderCircle, TriangleAlert } from 'lucide-react'
import type { ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatAmount, formatBytes } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import type { SummaryEstimate } from '../api/chat'
import type { Chip, SummaryStep } from '../model/attachments'
import type { Attachment, TextOverflow } from '../model/thread'

/** What the user can do on the chip of a text over the text budget (E17-9). */
export interface OverflowActions {
  onTruncate: (overflow: TextOverflow) => void
  onSummarize: (overflow: TextOverflow) => void
  onConfirmSummary: () => void
  onSummarizeWithSelected: () => void
  onCancelSummary: () => void
  onRemove: () => void
}

/**
 * The attribute of the control the focus moves to when a chip's step
 * changes (ChipFrame): the confirmation, then Cancel, then the chip's Remove
 * once the choice is made.
 */
export const FOCUS_TARGET = 'data-focus-target'

function formatNumber(n: number, locale: string): string {
  return new Intl.NumberFormat(locale).format(n)
}

interface ChoiceProps {
  label: string
  name: string
  focus?: boolean
  onClick: () => void
}

function Choice({ label, name, focus = false, onClick }: ChoiceProps) {
  // The accessible name starts with the visible label.
  return (
    <Button
      variant="secondary"
      size="sm"
      className="h-6 px-2 text-[12px]"
      aria-label={name}
      {...(focus ? { [FOCUS_TARGET]: '' } : {})}
      onClick={onClick}
    >
      {label}
    </Button>
  )
}

function Row({ children }: { children: ReactNode }) {
  return <span className="mt-1 flex flex-wrap gap-1">{children}</span>
}

function useEstimateText(): (estimate: SummaryEstimate) => string {
  const { t, i18n } = useTranslation()
  return (estimate) => {
    const params = {
      tokens: formatNumber(estimate.inputTokens, i18n.language),
      model: estimate.model,
      provider: estimate.provider,
    }
    if (estimate.local) {
      return t('chat.attachments.overflow.estimateFree', params)
    }
    if (estimate.priced) {
      return t('chat.attachments.overflow.estimateCost', {
        ...params,
        cost: formatAmount(estimate.cost, estimate.currency, i18n.language),
      })
    }
    return t('chat.attachments.overflow.estimateUnpriced', params)
  }
}

/** The text of a text sent truncated or summarized, on its chip and its card. */
function useDerivedText(): (attachment: Attachment) => string {
  const { t, i18n } = useTranslation()
  return ({ derived }) => {
    if (derived === undefined) {
      return ''
    }
    return derived.mode === 'truncated'
      ? t('chat.attachments.overflow.truncated', {
          count: derived.lines,
          lines: formatNumber(derived.lines, i18n.language),
        })
      : t('chat.attachments.overflow.summarized')
  }
}

/** The notice of a text sent truncated or summarized, on its chip and its card. */
export function DerivedNotice({ attachment }: { attachment: Attachment }) {
  return useDerivedText()(attachment)
}

/** The text of the step a text over the budget is at, shown and announced. */
function useStepText(): (attachment: Attachment, overflow: TextOverflow, summary: SummaryStep | undefined) => string {
  const { t, i18n } = useTranslation()
  const estimateText = useEstimateText()
  const derivedText = useDerivedText()
  return (attachment, overflow, summary) => {
    switch (summary?.step) {
      case 'estimating':
        return t('chat.attachments.overflow.estimating')
      case 'confirm':
        return estimateText(summary.estimate)
      case 'running':
        return t('chat.attachments.overflow.summarizing', { done: summary.done, total: summary.total })
      case 'failed':
        return ''
      case undefined:
    }
    if (attachment.derived !== undefined) {
      return derivedText(attachment)
    }
    return t('chat.attachments.overflow.notice', {
      limit: formatBytes(overflow.limit, i18n.language, { binary: true }),
    })
  }
}

/**
 * What the always-mounted live region of the chips announces for the texts
 * over the budget: the step each is at, after its name.
 */
export function OverflowAnnouncement({ chips }: { chips: readonly Chip[] }) {
  const { t } = useTranslation()
  const stepText = useStepText()
  const lines: string[] = []
  for (const c of chips) {
    if (c.state === 'ready' && c.attachment.overflow !== undefined) {
      const text = stepText(c.attachment, c.attachment.overflow, c.summary)
      if (text !== '') {
        lines.push(t('chat.attachments.overflow.announce', { name: c.attachment.name, state: text }))
      }
    }
  }
  return lines.join(' ')
}

export interface OverflowChoiceProps {
  attachment: Attachment
  overflow: TextOverflow
  summary: SummaryStep | undefined
  actions: OverflowActions
}

/**
 * The state of a text over the text budget on its chip: the three choices
 * (send truncated, summarize, remove) until the user picks one, the
 * estimate of the summary to confirm, its progress with Cancel, then the
 * choice made; after the local model failed, the retry with the
 * conversation's model. Every button is named after its label, then the
 * file. The step is announced by the chips' live region.
 */
export function OverflowChoice({ attachment, overflow, summary, actions }: OverflowChoiceProps) {
  const { t } = useTranslation()
  const stepText = useStepText()(attachment, overflow, summary)
  const { name } = attachment
  const choices = (focus: boolean) => (
    <Row>
      <Choice
        label={t('chat.attachments.overflow.truncate')}
        name={t('chat.attachments.overflow.truncateFile', { name })}
        focus={focus}
        onClick={() => {
          actions.onTruncate(overflow)
        }}
      />
      <Choice
        label={t('chat.attachments.overflow.summarize')}
        name={t('chat.attachments.overflow.summarizeFile', { name })}
        onClick={() => {
          actions.onSummarize(overflow)
        }}
      />
      <Choice
        label={t('chat.attachments.overflow.removeChoice')}
        name={t('chat.attachments.remove', { name })}
        onClick={actions.onRemove}
      />
    </Row>
  )
  switch (summary?.step) {
    case 'estimating':
      return (
        <span className="flex items-center gap-1 text-muted-foreground">
          <LoaderCircle aria-hidden className="size-3 flex-none animate-spin" />
          {stepText}
        </span>
      )
    case 'confirm':
      return (
        <span className="flex flex-col">
          <span className="text-muted-foreground">{stepText}</span>
          <Row>
            <Choice
              label={t('chat.attachments.overflow.confirm')}
              name={t('chat.attachments.overflow.confirmFile', { name })}
              focus
              onClick={actions.onConfirmSummary}
            />
            <Choice
              label={t('chat.attachments.overflow.back')}
              name={t('chat.attachments.overflow.backFile', { name })}
              onClick={actions.onCancelSummary}
            />
          </Row>
        </span>
      )
    case 'running':
      return (
        <span className="flex flex-col">
          <span className="flex items-center gap-1 text-muted-foreground">
            <LoaderCircle aria-hidden className="size-3 flex-none animate-spin" />
            {stepText}
          </span>
          <Row>
            <Choice
              label={t('chat.attachments.overflow.cancel')}
              name={t('chat.attachments.overflow.cancelFile', { name })}
              focus
              onClick={actions.onCancelSummary}
            />
          </Row>
        </span>
      )
    case 'failed': {
      const { fallback } = summary
      return (
        <span className="flex flex-col">
          <span className="text-primary">
            <ErrorMessage error={summary.error} />
          </span>
          {fallback !== undefined && (
            <Row>
              <Choice
                label={t('chat.attachments.overflow.summarizeWith', { model: fallback.model })}
                name={t('chat.attachments.overflow.summarizeWithFile', { model: fallback.model, name })}
                focus
                onClick={actions.onSummarizeWithSelected}
              />
            </Row>
          )}
          {choices(fallback === undefined)}
        </span>
      )
    }
    case undefined:
  }
  if (attachment.derived !== undefined) {
    return <span className="text-muted-foreground">{stepText}</span>
  }
  return (
    <span className="flex flex-col">
      <span className="flex items-center gap-1 text-primary">
        <TriangleAlert aria-hidden className="size-3 flex-none" />
        {stepText}
      </span>
      {choices(true)}
    </span>
  )
}
