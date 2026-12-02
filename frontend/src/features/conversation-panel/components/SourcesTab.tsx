import { TriangleAlert } from 'lucide-react'
import { useCallback, useId } from 'react'
import { useTranslation } from '@/shared/i18n'
import { conversationSettings, searchScopes, setScope } from '../api/conversationPanel'
import { useLoaded } from '../model/useLoaded'
import { Failure } from './Failure'

/**
 * The search scope of the conversation (E26-8): one of the named scopes,
 * or the user's default one.
 */
export function SourcesTab({ conversationId }: { conversationId: string }) {
  const { t } = useTranslation()
  const id = useId()
  const load = useCallback(() => Promise.all([conversationSettings(conversationId), searchScopes()]), [conversationId])
  const { data, error, setError, reload } = useLoaded(load)
  if (data === undefined) {
    return error === undefined ? (
      <p className="text-muted-foreground">{t('conversationPanel.loading')}</p>
    ) : (
      <Failure error={error} />
    )
  }
  const [settings, scopes] = data
  const fallback = scopes.find((s) => s.default)
  const chosen = settings.scopeMissing ? '' : settings.scope
  const choose = (scope: string) => {
    setScope(conversationId, scope).then(reload).catch(setError)
  }
  return (
    <div className="flex flex-col gap-3">
      <p className="text-[13px] text-muted-foreground">{t('conversationPanel.sources.description')}</p>
      {settings.scopeMissing && (
        <p
          role="status"
          className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-[13px] text-brand-800"
        >
          <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
          {t('conversationPanel.sources.missing')}
        </p>
      )}
      {scopes.length === 0 ? (
        <p className="text-[13px] text-muted-foreground">{t('conversationPanel.sources.noScopes')}</p>
      ) : (
        <div className="flex flex-col gap-1.5">
          <label htmlFor={id} className="text-[13px] font-medium">
            {t('conversationPanel.sources.scope')}
          </label>
          <select
            id={id}
            className="h-8 rounded-md border bg-background px-2 text-[13px]"
            value={chosen}
            onChange={(e) => {
              choose(e.target.value)
            }}
          >
            <option value="">
              {fallback === undefined
                ? t('conversationPanel.sources.useDefaultUnnamed')
                : t('conversationPanel.sources.useDefault', { name: fallback.name })}
            </option>
            {scopes.map((scope) => (
              <option key={scope.id} value={scope.id}>
                {scope.name}
              </option>
            ))}
          </select>
        </div>
      )}
      <Failure error={error} />
    </div>
  )
}
