import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import {
  beginPlatform,
  beginTOTP,
  changePassphrase,
  clearFactor,
  confirmPlatform,
  disable,
  setPassphrase,
  type LockState,
  type TOTPEnrollment,
} from '../api/lock'
import { useLockState } from '../model/useLock'
import { CredentialsForm } from './CredentialsForm'
import { usePlatformName } from './CredentialFields'
import { NewPassphraseForm } from './NewPassphraseForm'
import { RecoveryCodes } from './RecoveryCodes'
import { TOTPSetup } from './TOTPSetup'

/** Where an enrollment of the second factor stands in the Lock section. */
type Step = { kind: 'settings' } | { kind: 'totp'; enrollment: TOTPEnrollment } | { kind: 'codes'; codes: string[] }

const SETTINGS: Step = { kind: 'settings' }

/**
 * The Lock section of the settings: turn the lock on while Kleia is open;
 * change the passphrase, set up, switch or remove the second factor, or turn
 * the lock off while it is unlocked.
 */
export function LockSection() {
  const { t } = useTranslation()
  const state = useLockState()
  const [step, setStep] = useState<Step>(SETTINGS)
  if (state?.decision === 'open') {
    const name = t('lock.section.turnOn')
    return (
      <div className="flex flex-col gap-4">
        <p className="text-muted-foreground">{t('lock.section.offDescription')}</p>
        <NewPassphraseForm
          name={name}
          newLabel={t('lock.new')}
          confirmLabel={t('lock.confirmNew')}
          onSubmit={setPassphrase}
        >
          <h3 className="text-[15px] font-semibold">{name}</h3>
        </NewPassphraseForm>
      </div>
    )
  }
  if (state?.decision !== 'unlocked') {
    return null
  }
  const showCodes = (codes: string[]) => {
    setStep({ kind: 'codes', codes })
  }
  const back = () => {
    setStep(SETTINGS)
  }
  if (step.kind === 'totp') {
    return <TOTPSetup enrollment={step.enrollment} onEnrolled={showCodes} onCancel={back} />
  }
  if (step.kind === 'codes') {
    return <RecoveryCodes codes={step.codes} onSaved={back} />
  }
  return (
    <UnlockedSettings
      state={state}
      onTOTP={(enrollment) => {
        setStep({ kind: 'totp', enrollment })
      }}
      onCodes={showCodes}
    />
  )
}

interface UnlockedSettingsProps {
  state: LockState
  /** A TOTP enrollment started: its secret, waiting for a code. */
  onTOTP: (enrollment: TOTPEnrollment) => void
  /** The platform authenticator is enrolled: its recovery codes. */
  onCodes: (codes: string[]) => void
}

function UnlockedSettings({ state, onTOTP, onCodes }: UnlockedSettingsProps) {
  const { t } = useTranslation()
  const [changed, setChanged] = useState(false)
  const method = usePlatformName(state.platform)
  const enrolled = state.factor !== 'none'
  const replaces = enrolled ? ` ${t('lock.section.replaces')}` : ''
  const change = t('lock.section.change')
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('lock.section.onDescription')}</p>
      <NewPassphraseForm
        name={change}
        newLabel={t('lock.new')}
        confirmLabel={t('lock.confirmNew')}
        withCurrent
        onSubmit={(next, current) => changePassphrase(current, next)}
        onDone={() => {
          setChanged(true)
        }}
      >
        <h3 className="text-[15px] font-semibold">{change}</h3>
        {changed && <p role="status">{t('lock.section.changed')}</p>}
      </NewPassphraseForm>
      <CredentialsForm
        name={t('lock.section.setUpTOTP')}
        description={t('lock.section.totpDescription') + replaces}
        onSubmit={async (current) => {
          onTOTP(await beginTOTP(current))
        }}
      />
      {state.platform !== 'none' && state.factor !== 'platform' && (
        <CredentialsForm
          name={t('lock.section.setUpPlatform', { method })}
          description={t('lock.section.platformDescription', { method }) + replaces}
          onSubmit={async (current) => {
            await beginPlatform(current)
            onCodes(await confirmPlatform(t('lock.factor.reason.enroll', { method })))
          }}
        />
      )}
      {enrolled && (
        <CredentialsForm
          name={t('lock.section.removeFactor')}
          description={t('lock.section.removeFactorDescription')}
          onSubmit={clearFactor}
        />
      )}
      <CredentialsForm
        name={t('lock.section.turnOff')}
        description={t('lock.section.turnOffDescription')}
        onSubmit={disable}
      />
    </div>
  )
}
