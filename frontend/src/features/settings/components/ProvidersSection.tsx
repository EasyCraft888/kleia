import { KeyRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { providerName } from '@/shared/lib/providers'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import { Textarea } from '@/shared/ui/textarea'
import type { ModelEntry, ProviderView } from '../api/settings'

export interface ProvidersSectionProps {
  providers: readonly ProviderView[]
  models: readonly ModelEntry[]
  defaultModel: string
  onDefaultModel: (name: string) => void
  onSaveKey: (id: string, key: string) => Promise<boolean>
  onSaveModels: (id: string, models: string[]) => Promise<boolean>
  onSaveAddress: (id: string, url: string) => Promise<boolean>
  onSaveSandboxed: (id: string, executablePath: string, modelPath: string) => Promise<boolean>
}

/** The sandboxed model: two files, no address, no key, no download. */
function SandboxedCard({
  provider,
  onSave,
}: {
  provider: ProviderView
  onSave: ProvidersSectionProps['onSaveSandboxed']
}) {
  const { t } = useTranslation()
  const [executable, setExecutable] = useState(provider.executablePath)
  const [model, setModel] = useState(provider.modelPath)
  return (
    <Card aria-label={t('settings.providers.sandboxed.title')}>
      <CardHeader>
        <CardTitle>{t('settings.providers.sandboxed.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <p className="text-muted-foreground">{t('settings.providers.sandboxed.description')}</p>
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            void onSave(provider.id, executable.trim(), model.trim())
          }}
        >
          <Label htmlFor={`executable-${provider.id}`}>{t('settings.providers.sandboxed.executable')}</Label>
          <Input
            id={`executable-${provider.id}`}
            className="font-mono text-[12px]"
            value={executable}
            spellCheck={false}
            onChange={(e) => {
              setExecutable(e.target.value)
            }}
          />
          <Label htmlFor={`model-${provider.id}`}>{t('settings.providers.sandboxed.model')}</Label>
          <Input
            id={`model-${provider.id}`}
            className="font-mono text-[12px]"
            value={model}
            spellCheck={false}
            onChange={(e) => {
              setModel(e.target.value)
            }}
          />
          <Button type="submit" size="sm" className="self-start" disabled={executable.trim() === '' || model.trim() === ''}>
            {t('settings.providers.sandboxed.save')}
          </Button>
        </form>
      </CardContent>
    </Card>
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
  const [models, setModels] = useState((provider.models ?? []).join('\n'))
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
        <CardTitle>{name}</CardTitle>
        {provider.local && <Badge variant="outline">{t('settings.providers.notSandboxed')}</Badge>}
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
        <Label htmlFor={`models-${provider.id}`}>{t('settings.providers.models')}</Label>
        <Textarea
          id={`models-${provider.id}`}
          className="min-h-16 rounded-md border bg-background font-mono text-[12px]"
          placeholder={t('settings.providers.modelsHint')}
          value={models}
          onChange={(e) => {
            setModels(e.target.value)
          }}
        />
        <Button
          size="sm"
          className="self-start"
          onClick={() => {
            void onSaveModels(provider.id, models.split('\n'))
          }}
        >
          {t('settings.providers.saveModels')}
        </Button>
      </CardContent>
    </Card>
  )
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
  onSaveSandboxed,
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
              {current.sandboxed
                ? t('models.sandboxed')
                : current.local
                  ? t('models.local', { provider: providerName(current.provider) })
                  : t('models.remote')}
            </Badge>
          )}
        </div>
      </div>
      <div className="grid gap-3">
        {providers.map((p) =>
          p.kind === 'sandboxed' ? (
            <SandboxedCard key={p.id} provider={p} onSave={onSaveSandboxed} />
          ) : (
            <ProviderCard
            key={p.id}
            provider={p}
            onSaveKey={onSaveKey}
            onSaveModels={onSaveModels}
            onSaveAddress={onSaveAddress}
          />
          ),
        )}
      </div>
    </div>
  )
}
