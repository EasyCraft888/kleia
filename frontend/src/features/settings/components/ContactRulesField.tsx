import { Users, User, X } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import {
  contactLabels,
  lookupContacts,
  type KnowledgeContactLabelView,
  type KnowledgeContactPickView,
  type Rule,
} from '../api/knowledge'

/** The rule a pick stands for: a contact, or a group of contacts (ADR 0081). */
function ruleOf(pick: KnowledgeContactPickView): Rule {
  return { dimension: pick.kind === 'group' ? 'contact_group' : 'contact', value: pick.ref }
}

/** How long the lookup waits after the last key before it asks again. */
const LOOKUP_DELAY_MS = 250

/** The fewest characters a lookup asks for. */
const LOOKUP_MIN_LENGTH = 2

/**
 * The labels of the rules' contacts and groups, by reference, as the backend
 * reads them; a reference not yet answered (or whose read failed) is absent.
 */
function useLabels(rules: Rule[]): Record<string, KnowledgeContactLabelView> {
  const [labels, setLabels] = useState<Record<string, KnowledgeContactLabelView>>({})
  const key = JSON.stringify(rules)
  useEffect(() => {
    const asked = JSON.parse(key) as Rule[]
    if (asked.length === 0) {
      return
    }
    let current = true
    contactLabels(asked)
      .then((answered) => {
        if (current) {
          setLabels((old) => ({
            ...old,
            ...Object.fromEntries(asked.flatMap((r, i) => (answered[i] ? [[r.value, answered[i]]] : []))),
          }))
        }
      })
      .catch(() => undefined)
    return () => {
      current = false
    }
  }, [key])
  return labels
}

/** The contacts and groups that match what is typed, asked after a pause. */
function usePicks(typed: string): KnowledgeContactPickView[] {
  const [text, setText] = useState('')
  const [answer, setAnswer] = useState<{ text: string; picks: KnowledgeContactPickView[] }>({ text: '', picks: [] })
  useEffect(() => {
    const timer = setTimeout(() => {
      setText(typed.trim())
    }, LOOKUP_DELAY_MS)
    return () => {
      clearTimeout(timer)
    }
  }, [typed])
  useEffect(() => {
    if (text.length < LOOKUP_MIN_LENGTH) {
      return
    }
    let current = true
    lookupContacts(text)
      .then((picks) => {
        if (current) {
          setAnswer({ text, picks })
        }
      })
      .catch(() => {
        if (current) {
          setAnswer({ text, picks: [] })
        }
      })
    return () => {
      current = false
    }
  }, [text])
  return typed.trim().length < LOOKUP_MIN_LENGTH || answer.text !== text ? [] : answer.picks
}

/**
 * The contacts and groups an email rule names, to include or to exclude
 * (ADR 0081): each stands for all of its addresses, read again at every
 * indexing pass. The user finds one by its name, an address or a group.
 */
export function ContactRulesField({
  label,
  rules,
  onChange,
}: {
  label: string
  rules: Rule[]
  onChange: (rules: Rule[]) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const [text, setText] = useState('')
  const labels = useLabels(rules)
  const [picked, setPicked] = useState<Record<string, string>>({})
  const picks = usePicks(text).filter((p) => !rules.some((r) => r.value === p.ref))
  // A rule shows its name; "not found" only once its reference is known
  // gone, a neutral text while it is read or when its source cannot be.
  const shown = (r: Rule) => {
    const label = labels[r.value]
    if (picked[r.value] !== undefined) {
      return picked[r.value]
    }
    if (label === undefined) {
      return t('settings.knowledge.emails.contactLoading')
    }
    if (label.status === 'found') {
      return label.name
    }
    return label.status === 'gone'
      ? t('settings.knowledge.emails.contactGone')
      : t('settings.knowledge.emails.contactUnreadable')
  }
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id} className="font-medium">
        {label}
      </label>
      {rules.length > 0 && (
        <ul className="flex flex-wrap gap-1">
          {rules.map((r) => {
            const ruleText = shown(r)
            const Icon = r.dimension === 'contact_group' ? Users : User
            return (
              <li
                key={`${r.dimension}:${r.value}`}
                className="flex items-center gap-1 rounded-md border bg-card px-2 py-0.5 text-[12px]"
              >
                <Icon aria-hidden className="size-3.5 text-muted-foreground" />
                <span>{ruleText}</span>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('settings.knowledge.emails.contactRemove', { name: ruleText })}
                  onClick={() => {
                    onChange(rules.filter((o) => o !== r))
                  }}
                >
                  <X aria-hidden className="size-3" />
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      <Input
        id={id}
        value={text}
        placeholder={t('settings.knowledge.emails.contactSearch')}
        onChange={(e) => {
          setText(e.target.value)
        }}
      />
      {picks.length > 0 && (
        <ul className="flex max-h-40 flex-col gap-0.5 overflow-y-auto">
          {picks.map((p) => (
            <li key={`${p.kind}:${p.ref}`}>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-auto w-full justify-start py-1 text-left"
                onClick={() => {
                  setPicked({ ...picked, [p.ref]: p.name })
                  onChange([...rules, ruleOf(p)])
                  setText('')
                }}
              >
                {p.kind === 'group' ? (
                  <Users aria-hidden className="size-3.5" />
                ) : (
                  <User aria-hidden className="size-3.5" />
                )}
                {p.kind === 'group'
                  ? t('settings.knowledge.emails.contactGroupPick', { name: p.name, account: p.account })
                  : t('settings.knowledge.emails.contactPick', {
                      name: p.name,
                      addresses: (p.addresses ?? []).join(', ') || t('settings.knowledge.emails.contactNoAddress'),
                    })}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
