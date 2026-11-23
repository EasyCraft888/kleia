import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'

/** The ten recovery codes of a new factor, shown this once. */
export function RecoveryCodes({ codes, onSaved }: { codes: readonly string[]; onSaved: () => void }) {
  const { t } = useTranslation()
  const name = t('lock.codes.title')
  return (
    <section aria-labelledby="lock-recovery-codes" className="flex max-w-md flex-col gap-3">
      <h3 id="lock-recovery-codes" className="text-[15px] font-semibold">
        {name}
      </h3>
      <p className="text-muted-foreground">{t('lock.codes.description')}</p>
      <ul aria-label={name} className="grid grid-cols-2 gap-2 rounded-md border p-3 font-mono select-all">
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <Button variant="primary" className="self-start" onClick={onSaved}>
        {t('lock.codes.saved')}
      </Button>
    </section>
  )
}
