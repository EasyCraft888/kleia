import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import type { CredentialsControls } from '../model/useCredentials'
import { CodeField } from './CodeField'
import { PassphraseField } from './PassphraseField'

export interface CredentialFieldsProps {
  controls: CredentialsControls
  /** The label of the passphrase entry. */
  label: string
  autoFocus?: boolean
}

/** The name of this machine's platform authenticator, for a label. */
export function usePlatformName(platform: string): string {
  const { t } = useTranslation()
  return platform === 'windows_hello' ? t('lock.factor.method.windows_hello') : t('lock.factor.method.touch_id')
}

/**
 * The passphrase, then the enrolled factor: a code from the authenticator
 * app, the platform prompt (shown on submit), or a recovery code instead.
 */
export function CredentialFields({ controls, label, autoFocus = false }: CredentialFieldsProps) {
  const { input, update } = controls
  return (
    <>
      <PassphraseField
        label={label}
        value={input.passphrase}
        onChange={(passphrase) => {
          update({ passphrase })
        }}
        autoComplete="current-password"
        autoFocus={autoFocus}
      />
      <FactorFields controls={controls} />
    </>
  )
}

function FactorFields({ controls }: { controls: CredentialsControls }) {
  const { t } = useTranslation()
  const { input, factor, platform, update, toggleRecovery } = controls
  const method = usePlatformName(platform)
  if (factor !== 'totp' && factor !== 'platform') {
    return null
  }
  const onCode = (code: string) => {
    update({ code })
  }
  const prompt = platform === 'none' ? t('lock.factor.platformMissing') : t('lock.factor.platformPrompt', { method })
  const toFactor =
    factor === 'totp'
      ? t('lock.factor.useApp')
      : platform === 'none'
        ? t('lock.factor.usePlatform')
        : t('lock.factor.useMethod', { method })
  return (
    <div className="flex flex-col gap-2">
      {input.recovery ? (
        <CodeField label={t('lock.factor.recovery')} value={input.code} onChange={onCode} autoComplete="off" autoFocus />
      ) : factor === 'totp' ? (
        <CodeField label={t('lock.factor.code')} value={input.code} onChange={onCode} autoComplete="one-time-code" />
      ) : (
        <p className="text-muted-foreground">{prompt}</p>
      )}
      <Button variant="link" className="self-start" onClick={toggleRecovery}>
        {input.recovery ? toFactor : t('lock.factor.useRecovery')}
      </Button>
    </div>
  )
}
