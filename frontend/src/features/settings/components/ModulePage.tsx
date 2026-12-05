import { ShieldAlert } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toAppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'
import { Button } from '@/shared/ui/button'
import { SchemaForm } from '@/shared/ui/form'
import { Label } from '@/shared/ui/label'
import { Switch } from '@/shared/ui/switch'
import type { ModuleView } from '../api/settings'
import { AccountsSection } from './AccountsSection'

export interface ModulePageProps {
  module: ModuleView
  /** Saves; resolves to the error (with per-field errors), if any. */
  onSave: (config: unknown, enabled: boolean) => Promise<unknown>
  /** Called once an account of the module was added, edited or removed. */
  onAccountsChanged: () => void
  /** Shown below the generated form: what the module adds to its page. */
  children?: ReactNode
  /** The account whose edit dialog is open first. */
  editAccount?: string
}

/** Settings page of a module, generated from its schema (screen 2d). */
export function ModulePage({ module, onSave, onAccountsChanged, children, editAccount }: ModulePageProps) {
  const { t } = useTranslation()
  const [config, setConfig] = useState<unknown>(module.config as unknown)
  const [enabled, setEnabled] = useState(module.enabled)
  const [failure, setFailure] = useState<unknown>(undefined)
  const fields = failure === undefined ? (module.error?.fields ?? []) : (toAppError(failure).fields ?? [])

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        {module.version !== undefined && module.version !== '' && (
          <span className="text-[12px] text-muted-foreground">
            {t('settings.modules.version', { version: module.version })}
          </span>
        )}
        <div className="ml-auto flex items-center gap-2">
          <Label htmlFor={`module-enabled-${module.id}`}>{t('settings.modules.enabled')}</Label>
          <Switch id={`module-enabled-${module.id}`} checked={enabled} onCheckedChange={setEnabled} />
        </div>
      </div>
      {module.description !== undefined && module.description !== '' && <p>{module.description}</p>}
      {module.privileged === true && (
        <Alert className="rounded-md border">
          <ShieldAlert aria-hidden />
          <AlertDescription>{t('settings.modules.privileged')}</AlertDescription>
        </Alert>
      )}
      {(module.programs ?? []).length > 0 && (
        <ul className="flex flex-col gap-1 text-[13px]" aria-label={t('settings.modules.programs')}>
          {(module.programs ?? []).map((program) => (
            <li key={program.name} className={program.installed ? 'text-muted-foreground' : 'text-primary'}>
              {t(program.installed ? 'settings.modules.programInstalled' : 'settings.modules.programMissing', {
                program: program.name,
              })}
            </li>
          ))}
        </ul>
      )}
      <p className="text-[12px] text-muted-foreground">{t('settings.modules.generated')}</p>
      <SchemaForm
        schema={module.schema as unknown}
        uiSchema={module.uiSchema as unknown}
        value={config}
        onChange={setConfig}
        errors={fields.map((f) => ({ instancePath: f.instancePath, keyword: f.keyword, params: f.params ?? {} }))}
        secrets={Object.fromEntries(Object.entries(module.secrets ?? {}).map(([k, v]) => [k, v === true]))}
        labelKey={`modules.${module.id}.fields`}
      />
      <div className="flex items-center gap-2 border-t pt-3">
        <Button
          variant="primary"
          onClick={() => {
            void onSave(config, enabled).then(setFailure)
          }}
        >
          {t('settings.modules.save')}
        </Button>
        <Button
          onClick={() => {
            setConfig(module.config as unknown)
            setEnabled(module.enabled)
            setFailure(undefined)
          }}
        >
          {t('settings.modules.cancel')}
        </Button>
      </div>
      {Object.keys(module.accountKinds ?? {}).length > 0 && (
        <AccountsSection
          module={module}
          onChanged={onAccountsChanged}
          {...(editAccount === undefined ? {} : { editAccount })}
        />
      )}
      {children}
    </div>
  )
}
