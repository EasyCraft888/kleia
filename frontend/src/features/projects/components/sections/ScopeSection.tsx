import { Plus, TriangleAlert } from 'lucide-react'
import { useCallback, useEffect, useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { createProjectScope, searchScopes, setProjectScope, type SearchScope } from '../../api/projects_scope'
import type { ProjectSectionProps } from '../sections'

/**
 * The search scope of the project's conversations (E30-4): one of the
 * user's scopes, or the default one; or a new scope named after the
 * project, whose sources are edited in Settings.
 */
export function ScopeSection({ project, onChanged }: ProjectSectionProps) {
  const { t } = useTranslation()
  const id = useId()
  const titleId = useId()
  const [scopes, setScopes] = useState<SearchScope[] | undefined>(undefined)
  const [error, setError] = useState<unknown>(undefined)
  const [seq, setSeq] = useState(0)
  useEffect(() => {
    let active = true
    searchScopes()
      .then((list) => {
        if (active) {
          setScopes(list)
        }
      })
      .catch((failure: unknown) => {
        if (active) {
          setError(failure)
        }
      })
    return () => {
      active = false
    }
  }, [seq, project.scope])
  const saved = useCallback(() => {
    setError(undefined)
    setSeq((n) => n + 1)
    onChanged()
  }, [onChanged])
  const choose = (scope: string) => {
    setProjectScope(project.id, scope).then(saved).catch(setError)
  }
  const create = () => {
    createProjectScope(project.id, project.name).then(saved).catch(setError)
  }
  const fallback = scopes?.find((s) => s.default)
  const missing = scopes !== undefined && project.scope !== '' && !scopes.some((s) => s.id === project.scope)
  return (
    <section aria-labelledby={titleId} className="flex flex-col gap-3">
      <h2 id={titleId} className="text-sm font-semibold">
        {t('projects.scope.title')}
      </h2>
      <p className="text-[13px] text-muted-foreground">{t('projects.scope.description')}</p>
      {missing && (
        <p
          role="status"
          className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-[13px] text-brand-800"
        >
          <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
          {t('projects.scope.missing')}
        </p>
      )}
      {scopes !== undefined && (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={id} className="text-[13px] font-medium">
            {t('projects.scope.label')}
          </label>
          <select
            id={id}
            className="h-8 max-w-sm rounded-md border bg-background px-2 text-[13px]"
            value={missing ? '' : project.scope}
            onChange={(e) => {
              choose(e.target.value)
            }}
          >
            <option value="">
              {fallback === undefined
                ? t('projects.scope.useDefaultUnnamed')
                : t('projects.scope.useDefault', { name: fallback.name })}
            </option>
            {scopes.map((scope) => (
              <option key={scope.id} value={scope.id}>
                {scope.name}
              </option>
            ))}
          </select>
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" size="sm" onClick={create}>
          <Plus aria-hidden />
          {t('projects.scope.create')}
        </Button>
        <p className="text-[13px] text-muted-foreground">{t('projects.scope.sources')}</p>
      </div>
      {error !== undefined && (
        <p className="text-[13px] text-destructive">
          <ErrorMessage error={error} />
        </p>
      )}
    </section>
  )
}
