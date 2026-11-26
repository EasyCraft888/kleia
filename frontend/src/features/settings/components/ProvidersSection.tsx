import { KeyRound, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { providerName } from '@/shared/lib/providers'
import { ProviderName } from '@/shared/ui/brand-icon'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import { Checkbox } from '@/shared/ui/checkbox'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import { saveSettings, type ModelEntry, type ProviderView, type SettingsView } from '../api/settings'
import { useProviderModels } from '../model/useProviderModels'
import type { SettingsState } from '../model/useSettings'

export interface ProvidersSectionProps {
  providers: readonly ProviderView[]
  models: readonly ModelEntry[]
  defaultModel: string
  onDefaultModel: (name: string) => void
  onSaveKey: (id: string, key: string) => Promise<boolean>
  onSaveModels: (id: string, models: string[]) => Promise<boolean>
  onSaveAddress: (id: string, url: string) => Promise<boolean>
}

/** Above this many models, a filter is shown (OpenRouter lists hundreds). */
const FILTER_FROM = 15

/**
 * The models of a provider, read from its server: the user ticks the ones
 * offered in the selector. A saved model the server no longer offers stays
 * listed, flagged, so it can be unticked. Never a free entry.
 */
function ModelPicker({
  provider,
  keyMissing,
  onSaveModels,
}: {
  provider: ProviderView
  keyMissing: boolean
  onSaveModels: ProvidersSectionProps['onSaveModels']
}) {
  const { t } = useTranslation()
  const saved = provider.models ?? []
  const server = useProviderModels(provider.id, !keyMissing, `${provider.baseUrl ?? ''}|${provider.keyMasked ?? ''}`)
  const [filter, setFilter] = useState('')
  const offered = server.status === 'ready' ? server.models : []
  const all = [...offered, ...saved.filter((m) => !offered.includes(m))]
  const shown = all.filter((m) => m.toLowerCase().includes(filter.trim().toLowerCase()))
  const toggle = (model: string, on: boolean) => {
    void onSaveModels(provider.id, on ? [...saved, model] : saved.filter((m) => m !== model))
  }

  return (
    <fieldset className="flex flex-col gap-1.5">
      <legend className="mb-1.5 text-[13px] font-medium">{t('settings.providers.models')}</legend>
      {keyMissing && <p className="text-[12px] text-muted-foreground">{t('settings.providers.keyFirst')}</p>}
      {server.status === 'loading' && (
        <p className="text-[12px] text-muted-foreground">{t('settings.providers.loadingModels')}</p>
      )}
      {server.status === 'error' && (
        <div className="flex items-center gap-2 text-[12px] text-destructive">
          <ErrorMessage error={server.error} />
          <Button size="sm" className="ml-auto" onClick={server.retry}>
            <RefreshCw aria-hidden className="size-3.5" />
            {t('settings.providers.retry')}
          </Button>
        </div>
      )}
      {server.status === 'ready' && offered.length === 0 && (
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
                {server.status === 'ready' && !offered.includes(model) && (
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

function ProviderCard({
  provider,
  onSaveKey,
  onSaveModels,
  onSaveAddress,
}: {
  provider: ProviderView
  onSaveKey: ProvidersSectionProps['onSaveKey']
  onSaveModels: ProvidersSectionProps['onSaveModels']
  onSaveAddress: ProvidersSectionProps['onSaveAddress']
}) {
  const { t } = useTranslation()
  const name = providerName(provider.id)
  const hasKey = provider.keyMasked !== undefined && provider.keyMasked !== ''
  const connected = provider.configured && (hasKey || !provider.keyRequired)
  const [replacing, setReplacing] = useState(false)
  const [key, setKey] = useState('')
  const [address, setAddress] = useState(provider.baseUrl ?? '')
  const count = (provider.models ?? []).length
  const state = !connected
    ? t('settings.providers.notConfigured')
    : count > 0
      ? t('settings.providers.connectedModels', { count })
      : t('settings.providers.connected')

  return (
    <Card aria-label={name}>
      <CardHeader>
        <CardTitle>
          <ProviderName id={provider.id} />
        </CardTitle>
        <Badge variant={connected ? 'default' : 'outline'} className="ml-auto">
          {state}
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
            </div>
          ) : (
            <form
              className="flex items-center gap-2"
              onSubmit={(event) => {
                event.preventDefault()
                void onSaveKey(provider.id, key).then((ok) => {
                  if (ok) {
                    setKey('')
                    setReplacing(false)
                  }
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
              <Button type="submit" variant="primary" disabled={key.trim() === ''}>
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
        <ModelPicker provider={provider} keyMissing={provider.keyRequired && !hasKey} onSaveModels={onSaveModels} />
      </CardContent>
    </Card>
  )
}

/**
 * The section's props over the loaded settings: every change is saved by
 * the settings service then reloaded. Shared by the settings screen and the
 * setup wizard (E38-15), which edit the providers the same way.
 */
export function providersSectionProps(
  settings: SettingsView,
  models: readonly ModelEntry[],
  run: SettingsState['run'],
): ProvidersSectionProps {
  return {
    providers: settings.providers ?? [],
    models,
    defaultModel: settings.defaultModel,
    onDefaultModel: (name) => void run(() => saveSettings.defaultModel(name)),
    onSaveKey: (id, key) => run(() => saveSettings.providerKey(id, key)),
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
  onSaveModels,
  onSaveAddress,
}: ProvidersSectionProps) {
  const { t } = useTranslation()
  const value = (m: ModelEntry) => `${m.provider}/${m.model}`
  const current = models.find((m) => value(m) === defaultModel || m.model === defaultModel)
  return (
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
            onSaveModels={onSaveModels}
            onSaveAddress={onSaveAddress}
          />
        ))}
      </div>
    </div>
  )
}
