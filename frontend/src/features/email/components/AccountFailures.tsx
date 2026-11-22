import { TriangleAlert } from 'lucide-react'
import { toAppError, useErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Alert, AlertDescription } from '@/shared/ui/alert'
import type { AccountFailure } from '../api/email'

/**
 * The accounts that did not answer, each by its error: a banner beside the
 * others' messages, or the whole state when every account failed.
 */
export function AccountFailures({ failures, all }: { failures: AccountFailure[]; all: boolean }) {
  const { t } = useTranslation()
  const message = useErrorMessage()
  return (
    <Alert role="alert">
      <TriangleAlert aria-hidden className="text-primary" />
      <AlertDescription>
        <p className="font-medium">{all ? t('email.allFailed') : t('email.someFailed')}</p>
        {failures.map((f) => (
          <p key={f.account} className="text-[12px] text-muted-foreground">
            {toAppError(f.error).params['account'] === f.account
              ? message(f.error)
              : t('email.accountFailure', { account: f.account, error: message(f.error) })}
          </p>
        ))}
      </AlertDescription>
    </Alert>
  )
}
