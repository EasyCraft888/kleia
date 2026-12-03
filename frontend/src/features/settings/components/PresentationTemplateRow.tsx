import { Presentation } from 'lucide-react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'

export interface PresentationTemplateRowProps {
  /** The default presentation template (F7-10); "" when none. */
  template: string
  /** Why the saved template is not used (outside the allowed folders). */
  error?: unknown
  /** Saves the template; "" clears it. */
  onSave: (path: string) => Promise<boolean>
  /** The native file dialog, filtered to .pptx and .potx: "" when cancelled. */
  pickTemplate: () => Promise<string>
}

/** The default presentation template, beside the artifacts folder. */
export function PresentationTemplateRow({ template, error, onSave, pickTemplate }: PresentationTemplateRowProps) {
  const { t } = useTranslation()
  return (
    <section aria-label={t('settings.folders.template')} className="flex flex-col gap-1.5">
      <h3 className="font-semibold">{t('settings.folders.template')}</h3>
      <p className="text-muted-foreground">{t('settings.folders.templateDescription')}</p>
      <div className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
        <Presentation aria-hidden className="size-4 text-muted-foreground" />
        {template === '' ? (
          <span className="flex-1 text-muted-foreground">{t('settings.folders.templateNone')}</span>
        ) : (
          <code className="flex-1 font-mono text-[12px]">{template}</code>
        )}
        <Button
          size="sm"
          onClick={() => {
            void pickTemplate().then((path) => (path === '' ? false : onSave(path)))
          }}
        >
          {t('settings.folders.templateChoose')}
        </Button>
        {template !== '' && (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              void onSave('')
            }}
          >
            {t('settings.folders.templateClear')}
          </Button>
        )}
      </div>
      {error !== undefined && error !== null && (
        <p className="text-[12px] text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
    </section>
  )
}
