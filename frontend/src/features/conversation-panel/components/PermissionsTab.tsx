import { RotateCcw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { ConstraintsEditor, ConstraintsToggle, kindsOf, type Constraints } from '@/shared/permissions'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { ContaminatedGrants } from '@/shared/ui/contaminated-grants'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import {
  conversationSettings,
  conversationTools,
  emailAccounts,
  pickFolder,
  resetPermissions,
  setContaminatedGrants,
  setToolConstraints,
  setToolLevel,
  type GrantView,
} from '../api/conversationPanel'
import { actionKey, byModule } from '../model/permissions'
import { useLoaded } from '../model/useLoaded'
import { Failure } from './Failure'

const LEVELS = ['auto', 'confirm', 'forbidden'] as const

type Level = (typeof LEVELS)[number]

function asLevel(level: string): Level {
  return (LEVELS as readonly string[]).includes(level) ? (level as Level) : 'confirm'
}

/**
 * Every tool by module with its level in the conversation, built-in
 * defaults included. A level looser than the user's is not offered; what
 * differs from the user's current defaults is marked (ADR 0069). A tool
 * that declares what it touches may be given constraints, within the
 * user's (ADR 0079); a forbidden one takes none.
 */
export function PermissionsTab({ conversationId }: { conversationId: string }) {
  const { t, i18n } = useTranslation()
  const text = t as unknown as (key: string) => string
  const load = useCallback(() => conversationTools(conversationId), [conversationId])
  const { data, error, setError, reload } = useLoaded(load)
  // The tool whose constraints are shown.
  const [open, setOpen] = useState<string | undefined>(undefined)
  const [accounts, setAccounts] = useState<string[]>([])
  useEffect(() => {
    let active = true
    emailAccounts()
      .then((list) => {
        if (active) {
          setAccounts(list)
        }
      })
      .catch(() => undefined) // no account to offer
    return () => {
      active = false
    }
  }, [])
  // The dedicated "even when contaminated" permissions, apart (ADR 0079).
  const loadSettings = useCallback(() => conversationSettings(conversationId), [conversationId])
  const settings = useLoaded(loadSettings)
  if (data === undefined) {
    return error === undefined ? (
      <p className="text-muted-foreground">{t('conversationPanel.loading')}</p>
    ) : (
      <Failure error={error} />
    )
  }
  const moduleName = (module: string) => {
    if (module === '') {
      return t('conversationPanel.permissions.general')
    }
    for (const key of [`modules.${module}.name`, `shell.module.${module}`, `settings.permissions.group.${module}`]) {
      if (i18n.exists(key)) {
        return text(key)
      }
    }
    return module
  }
  const levelName = (level: string) => t(`settings.permissions.${asLevel(level)}`)
  const change = (tool: string, level: string) => {
    setToolLevel(conversationId, tool, level).then(reload).catch(setError)
  }
  const constrain = (tool: string, constraints: Constraints | null): Promise<boolean> =>
    setToolConstraints(conversationId, tool, constraints).then(
      () => {
        setError(undefined)
        reload()
        return true
      },
      (failure: unknown) => {
        setError(failure)
        return false
      },
    )
  const reset = () => {
    resetPermissions(conversationId).then(reload).catch(setError)
  }
  const saveGrants = (grants: GrantView[]) =>
    setContaminatedGrants(conversationId, grants)
      .then(settings.reload)
      .catch(setError)
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-start gap-2">
        <p className="flex-1 text-[13px] text-muted-foreground">{t('conversationPanel.permissions.description')}</p>
        <Button size="sm" onClick={reset}>
          <RotateCcw aria-hidden className="size-3.5" />
          {t('conversationPanel.permissions.reset')}
        </Button>
      </div>
      <Failure error={error} />
      {data.length === 0 && (
        <p className="text-[13px] text-muted-foreground">{t('conversationPanel.permissions.noTools')}</p>
      )}
      {byModule(data).map((group) => (
        <section key={group.module} aria-label={moduleName(group.module)} className="flex flex-col gap-1">
          <h3 className="pt-1 text-[13px] font-semibold">{moduleName(group.module)}</h3>
          <ul className="flex flex-col">
            {group.tools.map((tool) => (
              <li key={tool.tool} aria-label={tool.tool} className="flex flex-wrap items-center gap-x-2 gap-y-1 py-1.5">
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-mono text-[12px]">{tool.tool}</span>
                  {i18n.exists(actionKey(tool.tool)) && (
                    <span className="block truncate text-[12px] text-muted-foreground">
                      {text(actionKey(tool.tool))}
                    </span>
                  )}
                </span>
                {tool.differs && (
                  <Badge variant="accent">
                    {t('conversationPanel.permissions.differs', { level: levelName(tool.defaultLevel) })}
                  </Badge>
                )}
                {tool.level !== 'forbidden' && kindsOf(tool.kinds).length > 0 && (
                  <ConstraintsToggle
                    pattern={tool.tool}
                    kinds={tool.kinds}
                    value={tool.constraints}
                    open={open === tool.tool}
                    onToggle={() => {
                      setOpen(open === tool.tool ? undefined : tool.tool)
                    }}
                  />
                )}
                <ToggleGroup
                  type="single"
                  aria-label={t('conversationPanel.permissions.levelOf', { tool: tool.tool })}
                  value={tool.level}
                  onValueChange={(level) => {
                    if (level !== '' && level !== tool.level) {
                      change(tool.tool, level)
                    }
                  }}
                >
                  {LEVELS.map((level) => (
                    <ToggleGroupItem key={level} value={level} disabled={!(tool.allowed ?? []).includes(level)}>
                      {levelName(level)}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
                {tool.level !== 'forbidden' && open === tool.tool && kindsOf(tool.kinds).length > 0 && (
                  <div className="basis-full rounded-md border bg-muted/40 p-2">
                    <ConstraintsEditor
                      pattern={tool.tool}
                      level={tool.level}
                      kinds={tool.kinds}
                      value={tool.constraints}
                      ceiling={tool.ceilingConstraints}
                      accounts={accounts}
                      pickFolder={pickFolder}
                      onChange={(next) => constrain(tool.tool, next)}
                      onError={setError}
                    />
                  </div>
                )}
              </li>
            ))}
          </ul>
        </section>
      ))}
      {settings.data !== undefined && (
        <ContaminatedGrants
          grants={settings.data.contaminatedGrants ?? []}
          tools={data.filter((tool) => tool.grantable).map((tool) => tool.tool)}
          onChange={saveGrants}
          description={t('conversationPanel.permissions.contaminatedGrants')}
        />
      )}
    </div>
  )
}
