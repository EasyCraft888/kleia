import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { formatAmount } from '@/shared/lib/format'
import type { CallUsage, ToolCall } from '../model/thread'

function useLine(currency: string) {
  const { t, i18n } = useTranslation()
  const n = (x: number) => new Intl.NumberFormat(i18n.language).format(x)
  return (calls: readonly CallUsage[]) => {
    const input = calls.reduce((s, c) => s + c.inputTokens, 0)
    const output = calls.reduce((s, c) => s + c.outputTokens, 0)
    // A remote model missing from the price grid: the cost is unknown.
    const unknown = calls.some((c) => !c.priced && !c.local)
    const cost = calls.reduce((s, c) => s + c.cost, 0)
    const skills = calls.reduce((s, c) => s + (c.skillTokens ?? 0), 0)
    const text = t('chat.usage.line', {
      input: n(input),
      output: n(output),
      cost: unknown ? t('models.costUnknown') : formatAmount(cost, currency, i18n.language),
    })
    // The share of the skills in the input, estimated (E18-9).
    return skills > 0 ? `${text} · ${t('chat.usage.skills', { tokens: n(skills) })}` : text
  }
}

/** The name of the sub-agent of a delegate call (its `name` argument), if any. */
function subagentName(call: ToolCall | undefined): string | undefined {
  const args = call?.args
  if (typeof args !== 'object' || args === null || !('name' in args)) {
    return undefined
  }
  return typeof args.name === 'string' ? args.name : undefined
}

export interface UsageLineProps {
  usage: readonly CallUsage[]
  /** The turn's tool calls: a sub-agent's model call is named after its delegation (E37-2). */
  toolCalls?: readonly ToolCall[]
  currency: string
}

/**
 * Tokens and cost of an answer, discreet under it (E7-14): the sum of its
 * model calls, the sub-agents' included (E37-2), with the detail of each
 * call on demand.
 */
export function UsageLine({ usage, toolCalls = [], currency }: UsageLineProps) {
  const { t } = useTranslation()
  const line = useLine(currency)
  const [open, setOpen] = useState(false)
  const label = (call: CallUsage, n: number) => {
    const name = call.callId === undefined ? undefined : subagentName(toolCalls.find((c) => c.id === call.callId))
    return name === undefined
      ? t('chat.usage.call', { n, line: line([call]) })
      : t('chat.usage.subagentCall', { n, name, model: call.model ?? '', line: line([call]) })
  }
  return (
    <div role="group" aria-label={t('chat.usage.usage')} className="font-mono text-[11px] text-muted-foreground">
      <div className="flex items-center gap-2">
        <span>{line(usage)}</span>
        {usage.length > 1 && (
          <button
            type="button"
            aria-expanded={open}
            className="cursor-pointer font-sans underline-offset-2 hover:underline"
            onClick={() => {
              setOpen((v) => !v)
            }}
          >
            {t('chat.usage.calls', { count: usage.length })}
          </button>
        )}
      </div>
      {open && (
        <ol className="mt-1 flex flex-col gap-0.5">
          {usage.map((call, i) => (
            <li key={i}>{label(call, i + 1)}</li>
          ))}
        </ol>
      )}
    </div>
  )
}
