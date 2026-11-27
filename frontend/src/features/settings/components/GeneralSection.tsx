import { useTranslation, type LanguagePreference } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import { Switch } from '@/shared/ui/switch'

export interface GeneralSectionProps {
  language: LanguagePreference
  onLanguage: (language: LanguagePreference) => void
  /** A model summarizes the commands to confirm (ADR 0070). */
  explainCommands: boolean
  onExplainCommands: (on: boolean) => void
  /** Reopens the setup wizard (E38-15); no button without it. */
  onOpenSetup?: () => void
}

const SYSTEM = 'system'

/**
 * Interface language: system, English or French (E7-0); the summary of the
 * commands to confirm (ADR 0070); the setup wizard, reopened (E38-15).
 */
export function GeneralSection({
  language,
  onLanguage,
  explainCommands,
  onExplainCommands,
  onOpenSetup,
}: GeneralSectionProps) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col gap-6">
      <Language language={language} onLanguage={onLanguage} />
      <div className="flex max-w-md items-start gap-3">
        <div className="flex-1">
          <Label htmlFor="settings-explain-commands">{t('settings.general.explainCommands')}</Label>
          <p id="settings-explain-commands-hint" className="text-[12px] text-muted-foreground">
            {t('settings.general.explainCommandsHint')}
          </p>
        </div>
        <Switch
          id="settings-explain-commands"
          aria-describedby="settings-explain-commands-hint"
          checked={explainCommands}
          onCheckedChange={onExplainCommands}
        />
      </div>
      {onOpenSetup !== undefined && (
        <div className="flex max-w-md flex-col items-start gap-1.5">
          <p className="text-muted-foreground">{t('settings.setup.reopenHint')}</p>
          <Button onClick={onOpenSetup}>{t('settings.setup.reopen')}</Button>
        </div>
      )}
    </div>
  )
}

function Language({ language, onLanguage }: Pick<GeneralSectionProps, 'language' | 'onLanguage'>) {
  const { t } = useTranslation()
  return (
    <div className="flex max-w-sm flex-col gap-1.5">
      <Label htmlFor="settings-language">{t('settings.general.language')}</Label>
      <Select
        value={language === '' ? SYSTEM : language}
        onValueChange={(value) => {
          onLanguage(value === 'en' || value === 'fr' ? value : '')
        }}
      >
        <SelectTrigger id="settings-language">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={SYSTEM}>{t('settings.general.system')}</SelectItem>
          <SelectItem value="en">{t('settings.general.en')}</SelectItem>
          <SelectItem value="fr">{t('settings.general.fr')}</SelectItem>
        </SelectContent>
      </Select>
    </div>
  )
}
