import { QRCodeSVG } from 'qrcode.react'
import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { confirmTOTP, type TOTPEnrollment } from '../api/lock'
import { useLockAction } from '../model/useLock'
import { CodeField } from './CodeField'

export interface TOTPSetupProps {
  enrollment: TOTPEnrollment
  /** The app is enrolled: its recovery codes, to show once. */
  onEnrolled: (codes: string[]) => void
  /** Abandons the setup; the factor in place stays. */
  onCancel: () => void
}

/**
 * The pending authenticator app: its secret as text and as a QR code drawn
 * here from the otpauth:// URI (nothing leaves Kleia), then a current code.
 */
export function TOTPSetup({ enrollment, onEnrolled, onCancel }: TOTPSetupProps) {
  const { t } = useTranslation()
  const { busy, error, submit } = useLockAction()
  const [code, setCode] = useState('')
  const name = t('lock.totp.title')
  return (
    <form
      aria-label={name}
      className="flex max-w-md flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault()
        let codes: string[] = []
        void submit(async () => {
          codes = await confirmTOTP(code.trim())
        }).then((done) => {
          if (done) {
            onEnrolled(codes)
          }
        })
      }}
    >
      <h3 className="text-[15px] font-semibold">{name}</h3>
      <p className="text-muted-foreground">{t('lock.totp.scan')}</p>
      <QRCodeSVG
        value={enrollment.uri}
        size={176}
        marginSize={2}
        role="img"
        aria-label={t('lock.totp.qr')}
        className="rounded-md bg-white"
      />
      <p className="text-muted-foreground">{t('lock.totp.secret')}</p>
      <code className="self-start rounded-md border px-2 py-1 font-mono break-all select-all">{enrollment.secret}</code>
      <CodeField label={t('lock.factor.code')} value={code} onChange={setCode} autoComplete="one-time-code" />
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      <div className="flex gap-2">
        <Button type="submit" variant="primary" disabled={busy}>
          {t('lock.totp.confirm')}
        </Button>
        <Button onClick={onCancel}>{t('lock.totp.cancel')}</Button>
      </div>
    </form>
  )
}
