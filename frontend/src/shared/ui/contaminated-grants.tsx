import { Plus, ShieldAlert, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'

/**
 * A dedicated permission of contaminated conversations (ADR 0079): the tool
 * runs without asking, even in a contaminated conversation. Its bounds, when
 * it has any, are kept as they are.
 */
export interface DedicatedGrant {
  tool: string
  folders?: string[] | null
  accounts?: string[] | null
  recipients?: string[] | null
  domains?: string[] | null
}

export interface ContaminatedGrantsProps {
  grants: readonly DedicatedGrant[]
  /** The tools a grant may name. */
  tools: readonly string[]
  /** Saves the whole list; resolves false when the save was refused. */
  onChange: (grants: DedicatedGrant[]) => Promise<boolean> | Promise<void>
  /** The sentence that says where these grants apply. */
  description: string
}

/** The bounds of a grant, in one line; empty for an unbounded one. */
function boundsOf(g: DedicatedGrant): string {
  return [...(g.folders ?? []), ...(g.accounts ?? []), ...(g.recipients ?? []), ...(g.domains ?? [])].join(', ')
}

/**
 * The dedicated "even when contaminated" permissions, apart from the rules:
 * listed, added by picking a tool, revoked one by one (Settings ›
 * Permissions and the conversation panel).
 */
export function ContaminatedGrants({ grants, tools, onChange, description }: ContaminatedGrantsProps) {
  const { t } = useTranslation()
  const free = tools.filter((tool) => !grants.some((g) => g.tool === tool))
  const [tool, setTool] = useState('')
  const picked = free.includes(tool) ? tool : ''
  const add = () => {
    if (picked === '') {
      return
    }
    void onChange([...grants, { tool: picked }]).then(() => {
      setTool('')
    })
  }
  const revoke = (target: string) => {
    void onChange(grants.filter((g) => g.tool !== target))
  }
  return (
    <section aria-label={t('contaminatedGrants.title')} className="flex flex-col gap-2">
      <h3 className="flex items-center gap-1.5 pt-1 text-[13px] font-semibold">
        <ShieldAlert aria-hidden className="size-4 text-brand-800" />
        {t('contaminatedGrants.title')}
      </h3>
      <p className="text-[13px] text-muted-foreground">{description}</p>
      {grants.length === 0 ? (
        <p className="text-[13px] text-muted-foreground">{t('contaminatedGrants.none')}</p>
      ) : (
        <ul className="flex flex-col">
          {grants.map((g) => (
            <li key={g.tool} className="flex items-center gap-2 py-1">
              <span className="min-w-0 flex-1">
                <span className="block truncate font-mono text-[12px]">{g.tool}</span>
                {boundsOf(g) !== '' && (
                  <span className="block truncate text-[12px] text-muted-foreground">
                    {t('contaminatedGrants.bounds', { bounds: boundsOf(g) })}
                  </span>
                )}
              </span>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t('contaminatedGrants.revoke', { tool: g.tool })}
                onClick={() => {
                  revoke(g.tool)
                }}
              >
                <Trash2 aria-hidden className="size-3.5" />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="flex items-center gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          add()
        }}
      >
        <select
          aria-label={t('contaminatedGrants.pick')}
          className="h-8 max-w-xs min-w-0 flex-1 rounded-md border border-input bg-background px-2 font-mono text-[12px] text-foreground"
          value={picked}
          onChange={(e) => {
            setTool(e.target.value)
          }}
        >
          <option value="">{t('contaminatedGrants.pick')}</option>
          {free.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
        <Button type="submit" disabled={picked === ''}>
          <Plus aria-hidden className="size-4" />
          {t('contaminatedGrants.add')}
        </Button>
      </form>
    </section>
  )
}
