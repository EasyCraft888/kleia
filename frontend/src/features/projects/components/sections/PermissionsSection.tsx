import { useCallback, useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { ConstraintsEditor, ConstraintsToggle, kindsOf, type Constraints } from '@/shared/permissions'
import { Badge } from '@/shared/ui/badge'
import { ContaminatedGrants } from '@/shared/ui/contaminated-grants'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import {
  emailAccounts,
  pickFolder,
  projectContaminatedGrants,
  projectTools,
  setProjectContaminatedGrants,
  setProjectToolConstraints,
  setProjectToolLevel,
  type GrantView,
  type ProjectTool,
} from '../../api/projects_permissions'
import type { ProjectSectionProps } from '../sections'

const LEVELS = ['auto', 'confirm', 'forbidden'] as const

/** The project's tools and its dedicated grants, as last loaded. */
interface Loaded {
  tools: ProjectTool[]
  grants: GrantView[]
}

/** The tools grouped by module, modules sorted, the general ones ("") last. */
function byModule(tools: readonly ProjectTool[]): [string, ProjectTool[]][] {
  const groups = new Map<string, ProjectTool[]>()
  for (const tool of tools) {
    groups.set(tool.module, [...(groups.get(tool.module) ?? []), tool])
  }
  return [...groups.entries()].sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : a.localeCompare(b)))
}

/**
 * The Permissions section of the project page (E30-3, ADR 0082): every
 * tool with its level in the project, a ceiling under the user's rules over
 * its conversations; a level looser than the user's is not offered, and a
 * level the project sets apart from the user's default is marked. Then the
 * project's own "even when contaminated" permissions.
 */
export function PermissionsSection({ project, onChanged }: ProjectSectionProps) {
  const { t, i18n } = useTranslation()
  const text = t as unknown as (key: string) => string
  const [data, setData] = useState<Loaded | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [open, setOpen] = useState<string | undefined>(undefined)
  const [accounts, setAccounts] = useState<string[]>([])
  const load = useCallback(() => {
    Promise.all([projectTools(project.id), projectContaminatedGrants(project.id)])
      .then(([tools, grants]) => {
        setData({ tools, grants })
      })
      .catch(setError)
  }, [project.id])
  useEffect(load, [load, project])
  useEffect(() => {
    emailAccounts()
      .then(setAccounts)
      .catch(() => undefined) // no account to offer
  }, [])
  const saved = () => {
    setError(undefined)
    load()
    onChanged()
  }
  const moduleName = (module: string) => {
    if (module === '') {
      return t('projects.permissions.general')
    }
    for (const key of [`modules.${module}.name`, `shell.module.${module}`, `settings.permissions.group.${module}`]) {
      if (i18n.exists(key)) {
        return text(key)
      }
    }
    return module
  }
  const levelName = (level: string) => text(`settings.permissions.${level}`)
  const constrain = (tool: string, constraints: Constraints | null): Promise<boolean> =>
    setProjectToolConstraints(project.id, tool, constraints).then(
      () => {
        saved()
        return true
      },
      (failure: unknown) => {
        setError(failure)
        return false
      },
    )
  return (
    <section aria-label={t('projects.permissions.title')} className="flex flex-col gap-3">
      <h2 className="text-[15px] font-semibold">{t('projects.permissions.title')}</h2>
      <p className="text-[13px] text-muted-foreground">{t('projects.permissions.description')}</p>
      {error !== undefined && (
        <p role="alert" className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
      {data?.tools.length === 0 && (
        <p className="text-[13px] text-muted-foreground">{t('projects.permissions.noTools')}</p>
      )}
      {byModule(data?.tools ?? []).map(([module, tools]) => (
        <section key={module} aria-label={moduleName(module)} className="flex flex-col gap-1">
          <h3 className="pt-1 text-[13px] font-semibold">{moduleName(module)}</h3>
          <ul className="flex flex-col">
            {tools.map((tool) => (
              <li key={tool.tool} aria-label={tool.tool} className="flex flex-wrap items-center gap-x-2 gap-y-1 py-1.5">
                <span className="min-w-0 flex-1 truncate font-mono text-[12px]">{tool.tool}</span>
                {tool.differs && (
                  <Badge variant="accent">
                    {t('projects.permissions.differs', { level: levelName(tool.defaultLevel) })}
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
                  aria-label={t('projects.permissions.levelOf', { tool: tool.tool })}
                  value={tool.level}
                  onValueChange={(level) => {
                    if (level !== '' && level !== tool.level) {
                      setProjectToolLevel(project.id, tool.tool, level).then(saved).catch(setError)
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
      {data !== undefined && (
        <ContaminatedGrants
          grants={data.grants}
          tools={data.tools.filter((tool) => tool.grantable).map((tool) => tool.tool)}
          onChange={(grants) => setProjectContaminatedGrants(project.id, grants).then(saved).catch(setError)}
          description={t('projects.permissions.contaminatedGrants')}
        />
      )}
    </section>
  )
}
