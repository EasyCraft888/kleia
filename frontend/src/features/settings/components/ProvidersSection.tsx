import { KeyRound, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ErrorLinksProvider, ErrorMessage, useErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatTime } from '@/shared/lib/format'
import { providerName } from '@/shared/lib/providers'
import { ProviderName } from '@/shared/ui/brand-icon'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import { Checkbox } from '@/shared/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import {
  saveSettings,
  testProvider,
  type ModelEntry,
  type ProviderTestView,
  type ProviderView,
  type SettingsView,
} from '../api/settings'
import { useConnectionTest } from '../model/useConnectionTest'
import type { SettingsState } from '../model/useSettings'

export interface ProvidersSectionProps {
  providers: readonly ProviderView[]
  models: readonly ModelEntry[]
  defaultModel: string
  onDefaultModel: (name: string) => void
  /** Saves a key then tests it: the test's result, undefined when the save failed. */
  onSaveKey: (id: string, key: string) => Promise<ProviderTestView | undefined>
  /** Deletes a key from the keychain (F1-4). */
  onRemoveKey: (id: string) => Promise<boolean>
  /** Tests the connection to a provider (F1-4); the settings then hold the result. */
  onTest: (id: string) => Promise<boolean>
  onSaveModels: (id: string, models: string[]) => Promise<boolean>
  onSaveAddress: (id: string, url: string) => Promise<boolean>
}

/** Above this many models, a filter is shown (OpenRouter lists hundreds). */
const FILTER_FROM = 15

/**
 * The models of a provider, as its last connection test listed them: the
 * user ticks the ones offered in the selector. A saved model the server no
 * longer offers stays listed, flagged, so it can be unticked. Never a free
 * entry.
 */
function ModelPicker({
  provider,
  keyMissing,
  testing,
  onSaveModels,
}: {
  provider: ProviderView
  keyMissing: boolean
  testing: boolean
  onSaveModels: ProvidersSectionProps['onSaveModels']
}) {
  const { t } = useTranslation()
  const saved = provider.models ?? []
  const [filter, setFilter] = useState('')
  const listed = provider.lastTest?.models
  const offered = listed ?? []
  const all = [...offered, ...saved.filter((m) => !offered.includes(m))]
  const shown = all.filter((m) => m.toLowerCase().includes(filter.trim().toLowerCase()))
  const toggle = (model: string, on: boolean) => {
    void onSaveModels(provider.id, on ? [...saved, model] : saved.filter((m) => m !== model))
  }

  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1.5 text-[13px] font-medium">{t('settings.providers.models')}</legend>
      {keyMissing && <p className="text-[12px] text-muted-foreground">{t('settings.providers.keyFirst')}</p>}
      {testing && <p className="text-[12px] text-muted-foreground">{t('settings.providers.loadingModels')}</p>}
      {!testing && provider.lastTest?.ok === true && offered.length === 0 && (
        <p className="text-[12px] text-muted-foreground">{t('settings.providers.noServerModel')}</p>
      )}
      {all.length > FILTER_FROM && (
        <Input
          type="search"
          aria-label={t('settings.providers.filterModels')}
          placeholder={t('settings.providers.filterModels')}
          value={filter}
          onChange={(e) => {
            setFilter(e.target.value)
          }}
        />
      )}
      {shown.length > 0 && (
        <ul className="flex max-h-64 flex-col gap-1 overflow-y-auto">
          {shown.map((model) => {
            const checkboxId = `model-${provider.id}-${model}`
            return (
              <li key={model} className="flex items-center gap-2">
                <Checkbox
                  id={checkboxId}
                  checked={saved.includes(model)}
                  onCheckedChange={(on) => {
                    toggle(model, on === true)
                  }}
                />
                <Label htmlFor={checkboxId} className="font-mono text-[12px] font-normal">
                  {model}
                </Label>
                {listed !== undefined && listed !== null && !offered.includes(model) && (
                  <Badge variant="outline">{t('settings.providers.notOnServer')}</Badge>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </fieldset>
  )
}

type Status = 'notConfigured' | 'noKey' | 'testing' | 'notTested' | 'works' | 'failed'

/** The status of a provider's card: its last test, never an assumed "Connected". */
function statusOf(provider: ProviderView, keyMissing: boolean, testing: boolean): Status {
  if (!provider.configured) return 'notConfigured'
  if (keyMissing) return 'noKey'
  if (testing) return 'testing'
  if (provider.lastTest === undefined || provider.lastTest === null) return 'notTested'
  return provider.lastTest.ok ? 'works' : 'failed'
}

/** The result of the last test and when it ran. */
function TestResult({ test }: { test: ProviderTestView }) {
  const { t, i18n } = useTranslation()
  const time = formatTime(new Date(test.testedAt), i18n.language)
  if (test.ok) {
    return (
      <p className="text-[12px] text-muted-foreground">
        {t('settings.providers.testedModels', { time, count: (test.models ?? []).length })}
      </p>
    )
  }
  return (
    <p className="text-[12px] text-destructive">
      <span>{t('settings.providers.testedFailed', { time })}</span> <ErrorMessage error={test.error} />
    </p>
  )
}

function ProviderCard({
  provider,
  onSaveKey,
  onRemoveKey,
  onTest,
  onSaveModels,
  onSaveAddress,
}: {
  provider: ProviderView
  onSaveKey: ProvidersSectionProps['onSaveKey']
  onRemoveKey: ProvidersSectionProps['onRemoveKey']
  onTest: ProvidersSectionProps['onTest']
  onSaveModels: ProvidersSectionProps['onSaveModels']
  onSaveAddress: ProvidersSectionProps['onSaveAddress']
}) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  const name = providerName(provider.id)
  const hasKey = provider.keyMasked !== undefined && provider.keyMasked !== ''
  const keyMissing = provider.keyRequired && !hasKey
  const { testing, test } = useConnectionTest(provider, !keyMissing, onTest)
  const [replacing, setReplacing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [key, setKey] = useState('')
  // Saving a key tests it: the listing may take its whole timeout.
  const [saving, setSaving] = useState(false)
  const [address, setAddress] = useState(provider.baseUrl ?? '')
  const status = saving ? 'testing' : statusOf(provider, keyMissing, testing)
  const lastTest = provider.lastTest ?? undefined

  return (
    <Card aria-label={name}>
      <CardHeader>
        <CardTitle>
          <ProviderName id={provider.id} />
        </CardTitle>
        <Badge variant={status === 'works' ? 'default' : 'outline'} className="ml-auto">
          {t(`settings.providers.${status}`)}
        </Badge>
      </CardHeader>
      <CardContent>
        {provider.keyRequired &&
          (hasKey && !replacing ? (
            <div className="flex items-center gap-2">
              <KeyRound aria-hidden className="size-4 text-muted-foreground" />
              <code className="font-mono text-[12px]">{provider.keyMasked}</code>
              <span className="text-[12px] text-muted-foreground">{t('settings.providers.keychainName')}</span>
              <Button
                size="sm"
                className="ml-auto"
                onClick={() => {
                  setReplacing(true)
                }}
              >
                {t('settings.providers.replace')}
              </Button>
              <Button
                size="sm"
                onClick={() => {
                  setRemoving(true)
                }}
              >
                {t('settings.providers.removeKey')}
              </Button>
            </div>
          ) : (
            <form
              className="flex items-center gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                setSaving(true)
                void onSaveKey(provider.id, key)
                  .then((saved) => {
                    if (saved === undefined) {
                      return
                    }
                    setKey('')
                    setReplacing(false)
                    if (saved.ok) {
                      toast.success(t('settings.providers.keySaved.ok', { provider: name }))
                    } else {
                      toast.error(
                        t('settings.providers.keySaved.failed', { provider: name, reason: message(saved.error) }),
                      )
                    }
                  })
                  .finally(() => {
                    setSaving(false)
                  })
              }}
            >
              <Input
                type="password"
                autoComplete="off"
                aria-label={t('settings.providers.apiKey', { provider: name })}
                value={key}
                onChange={(e) => {
                  setKey(e.target.value)
                }}
              />
              <Button type="submit" variant="primary" disabled={saving || key.trim() === ''}>
                {t('settings.providers.saveKey')}
              </Button>
              {replacing && (
                <Button
                  onClick={() => {
                    setReplacing(false)
                  }}
                >
                  {t('settings.providers.cancel')}
                </Button>
              )}
            </form>
          ))}
        {provider.baseUrl !== undefined && provider.baseUrl !== '' && (
          <form
            className="flex items-center gap-2"
            onSubmit={(event) => {
              event.preventDefault()
              const next = address.trim().replace(/\/+$/, '')
              void onSaveAddress(provider.id, next).then((ok) => {
                if (ok) {
                  setAddress(next)
                }
              })
            }}
          >
            <Label htmlFor={`address-${provider.id}`} className="shrink-0">
              {t('settings.providers.address')}
            </Label>
            <Input
              id={`address-${provider.id}`}
              className="min-w-0 flex-1 font-mono text-[12px]"
              value={address}
              spellCheck={false}
              onChange={(e) => {
                setAddress(e.target.value)
              }}
            />
            <Button type="submit" size="sm" disabled={address.trim().replace(/\/+$/, '') === ''}>
              {t('settings.providers.saveAddress')}
            </Button>
          </form>
        )}
        <div className="flex items-center gap-2">
          <div className="min-w-0 flex-1">{lastTest !== undefined && <TestResult test={lastTest} />}</div>
          <Button size="sm" disabled={testing || saving || keyMissing} onClick={test}>
            <RefreshCw aria-hidden className="size-3.5" />
            {t('settings.providers.test')}
          </Button>
        </div>
        <ModelPicker provider={provider} keyMissing={keyMissing} testing={testing} onSaveModels={onSaveModels} />
      </CardContent>
      <Dialog open={removing} onOpenChange={setRemoving}>
        <DialogContent role="alertdialog" className="gap-3 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.providers.confirmRemove.title', { provider: name })}</DialogTitle>
            <DialogDescription>
              {t('settings.providers.confirmRemove.description', { provider: name })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              onClick={() => {
                setRemoving(false)
              }}
            >
              {t('settings.providers.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                setRemoving(false)
                setReplacing(false)
                void onRemoveKey(provider.id)
              }}
            >
              {t('settings.providers.confirmRemove.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  )
}

/**
 * The section's props over the loaded settings: every change is saved by
 * the settings service then reloaded; a connection test reloads the
 * settings only, and leaves the page's error as is. Shared by the settings screen and the
 * setup wizard (E38-15), which edit the providers the same way.
 */
export function providersSectionProps(
  settings: SettingsView,
  models: readonly ModelEntry[],
  run: SettingsState['run'],
  check: SettingsState['check'],
): ProvidersSectionProps {
  return {
    providers: settings.providers ?? [],
    models,
    defaultModel: settings.defaultModel,
    onDefaultModel: (name) => void run(() => saveSettings.defaultModel(name)),
    onSaveKey: async (id, key) => {
      let test: ProviderTestView | undefined
      const ok = await run(async () => {
        test = await saveSettings.providerKey(id, key)
      })
      return ok ? test : undefined
    },
    onRemoveKey: (id) => run(() => saveSettings.removeProviderKey(id)),
    onTest: (id) => check(() => testProvider(id)),
    onSaveModels: (id, list) => run(() => saveSettings.providerModels(id, list)),
    onSaveAddress: (id, url) => run(() => saveSettings.providerURL(id, url)),
  }
}

/** Providers and models (screen 2c). */
export function ProvidersSection({
  providers,
  models,
  defaultModel,
  onDefaultModel,
  onSaveKey,
  onRemoveKey,
  onTest,
  onSaveModels,
  onSaveAddress,
}: ProvidersSectionProps) {
  const { t } = useTranslation()
  const value = (m: ModelEntry) => `${m.provider}/${m.model}`
  const current = models.find((m) => value(m) === defaultModel || m.model === defaultModel)
  // The user is already in the providers' settings: an error offers no
  // link back to them.
  return (
    <ErrorLinksProvider value={{}}>
      <div className="flex flex-col gap-4">
        <p className="text-muted-foreground">{t('settings.providers.keychain')}</p>
        <div className="flex max-w-md flex-col gap-1.5">
          <Label htmlFor="settings-default-model">{t('settings.providers.defaultModel')}</Label>
          <div className="flex items-center gap-2">
            <Select value={current === undefined ? '' : value(current)} onValueChange={onDefaultModel}>
              <SelectTrigger id="settings-default-model">
                <SelectValue placeholder={t('settings.providers.noModel')} />
              </SelectTrigger>
              <SelectContent>
                {models.map((m) => (
                  <SelectItem key={value(m)} value={value(m)}>
                    {m.model}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {current !== undefined && (
              <Badge>
                {current.local ? t('models.local', { provider: providerName(current.provider) }) : t('models.remote')}
              </Badge>
            )}
          </div>
        </div>
        <div className="grid gap-3">
          {providers.map((p) => (
            <ProviderCard
              key={p.id}
              provider={p}
              onSaveKey={onSaveKey}
              onRemoveKey={onRemoveKey}
              onTest={onTest}
              onSaveModels={onSaveModels}
              onSaveAddress={onSaveAddress}
            />
          ))}
        </div>
      </div>
    </ErrorLinksProvider>
  )
}
