import { MessageCircleQuestion, ShieldAlert } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toAppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { SchemaForm } from '@/shared/ui/form'
import { answerQuestion, type QuestionView } from '../api/questions'
import { toUiSchema } from '../model/uiHints'

/** The schema defaults, sections included, as the form's first value. */
function defaults(schema: unknown): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  const props = typeof schema === 'object' && schema !== null && 'properties' in schema ? schema.properties : undefined
  if (typeof props !== 'object' || props === null) {
    return out
  }
  for (const [name, field] of Object.entries(props)) {
    if (typeof field !== 'object' || field === null) {
      continue
    }
    if ('default' in field) {
      out[name] = (field as { default: unknown }).default
    } else if ((field as { type?: unknown }).type === 'object') {
      const nested = defaults(field)
      if (Object.keys(nested).length > 0) {
        out[name] = nested
      }
    }
  }
  return out
}

/**
 * A question of the agent, inline under its turn (E7-13): who asks, the
 * model's text as is, the generated form, Send or Decline. Stopping the
 * agent cancels it.
 */
export function QuestionCard({ question }: { question: QuestionView }) {
  const { t } = useTranslation()
  const [value, setValue] = useState<unknown>(() => defaults(question.schema))
  const [failure, setFailure] = useState<unknown>(undefined)
  const [sending, setSending] = useState(false)
  const ui = useMemo(() => toUiSchema(question.ui), [question.ui])
  const plugin = (question.chain ?? [])
    .filter((c) => c.startsWith('plugin:'))
    .at(-1)
    ?.slice('plugin:'.length)
  const fields = failure === undefined ? [] : (toAppError(failure).fields ?? [])

  const answer = (action: 'accept' | 'decline') => {
    setSending(true)
    setFailure(undefined)
    answerQuestion(question.id, action, action === 'accept' ? value : undefined)
      .catch(setFailure)
      .finally(() => {
        setSending(false)
      })
  }

  return (
    <section aria-label={t('chat.question.label')} className="flex max-w-[640px] flex-col rounded-md border">
      <div className="flex items-center gap-2 border-b px-3 py-2 text-[12px] font-medium">
        <MessageCircleQuestion aria-hidden className="size-4 text-primary" />
        {plugin === undefined ? t('chat.question.agent') : t('chat.question.plugin', { name: plugin })}
      </div>
      {question.tainted && (
        <p className="flex items-center gap-2 border-b bg-brand-100 px-3 py-2 text-[12px] text-brand-800">
          <ShieldAlert aria-hidden className="size-4 flex-none" />
          {t('chat.question.tainted')}
        </p>
      )}
      <p className="px-3 pt-3 whitespace-pre-wrap">{question.message}</p>
      <div className="px-3">
        <SchemaForm
          schema={question.schema as unknown}
          uiSchema={ui}
          value={value}
          onChange={setValue}
          errors={fields.map((f) => ({ instancePath: f.instancePath, keyword: f.keyword, params: f.params ?? {} }))}
          disabled={sending}
        />
      </div>
      <div className="flex justify-end gap-2 border-t px-3 py-2">
        <Button
          disabled={sending}
          onClick={() => {
            answer('decline')
          }}
        >
          {t('chat.question.decline')}
        </Button>
        <Button
          variant="primary"
          disabled={sending}
          onClick={() => {
            answer('accept')
          }}
        >
          {t('chat.question.send')}
        </Button>
      </div>
    </section>
  )
}
