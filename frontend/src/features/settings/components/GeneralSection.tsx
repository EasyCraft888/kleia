import { useTranslation, type LanguagePreference } from '@/shared/i18n'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'

export interface GeneralSectionProps {
  language: LanguagePreference
  onLanguage: (language: LanguagePreference) => void
}

const SYSTEM = 'system'

/** Interface language: system, English or French (E7-0). */
export function GeneralSection({ language, onLanguage }: GeneralSectionProps) {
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
