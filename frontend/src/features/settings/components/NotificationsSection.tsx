import { useTranslation } from '@/shared/i18n'
import { Label } from '@/shared/ui/label'
import { Switch } from '@/shared/ui/switch'
import type { NotificationsView } from '../api/settings'

const SOURCES = ['validation', 'budget', 'schedules'] as const

export interface NotificationsSectionProps {
  notifications: NotificationsView
  onSave: (n: NotificationsView) => Promise<boolean>
}

/** Native notifications and sources. */
export function NotificationsSection({ notifications, onSave }: NotificationsSectionProps) {
  const { t } = useTranslation()
  const sources = notifications.sources ?? {}
  return (
    <div className="flex max-w-lg flex-col gap-4">
      <div className="flex items-start gap-3">
        <div className="flex-1">
          <Label htmlFor="settings-native">{t('settings.notifications.native')}</Label>
          <p className="text-[12px] text-muted-foreground">{t('settings.notifications.nativeHint')}</p>
        </div>
        <Switch
          id="settings-native"
          checked={notifications.native}
          onCheckedChange={(native) => {
            void onSave({ ...notifications, native })
          }}
        />
      </div>
      <h3 className="text-[12px] font-medium text-muted-foreground">{t('settings.notifications.sources')}</h3>
      {SOURCES.map((source) => (
        <div key={source} className="flex items-center gap-3">
          <Label htmlFor={`settings-source-${source}`} className="flex-1 font-normal">
            {t(`settings.notifications.source.${source}`)}
          </Label>
          <Switch
            id={`settings-source-${source}`}
            checked={sources[source] ?? true}
            onCheckedChange={(on) => {
              void onSave({ ...notifications, sources: { ...sources, [source]: on } })
            }}
          />
        </div>
      ))}
    </div>
  )
}
