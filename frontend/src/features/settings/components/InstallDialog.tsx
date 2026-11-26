import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog'
import type { InstallPreview } from '../api/plugins'

export interface InstallDialogProps {
  preview: InstallPreview
  onAccept: () => void
  onCancel: () => void
}

function badgeKey(
  preview: InstallPreview,
): 'settings.plugins.badge.local' | 'settings.plugins.badge.unknown' | undefined {
  if (preview.class === 'local') {
    return 'settings.plugins.badge.local'
  }
  if (preview.class === 'unknown' && !preview.accepted) {
    return 'settings.plugins.badge.unknown'
  }
  return undefined
}

/** One accept or cancel for a plugin archive. Tools are already prefixed. */
export function InstallDialog({ preview, onAccept, onCancel }: InstallDialogProps) {
  const { t } = useTranslation()
  const badge = badgeKey(preview)
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          onCancel()
        }
      }}
    >
      <DialogContent className="gap-4 p-6">
        <DialogTitle>{t('settings.plugins.dialogTitle')}</DialogTitle>
        <DialogDescription>{t('settings.plugins.dialogDescription')}</DialogDescription>
        {badge !== undefined && <p>{t(badge)}</p>}
        <div>
          <h3 className="text-[13px] font-medium">{t('settings.plugins.tools')}</h3>
          <ul className="mt-1 flex flex-col gap-1">
            {preview.tools.map((name) => (
              <li key={name} className="font-mono text-[12px]">
                {name}
              </li>
            ))}
          </ul>
        </div>
        <div>
          <h3 className="text-[13px] font-medium">{t('settings.plugins.moduleTools')}</h3>
          <ul className="mt-1 flex flex-col gap-1">
            {preview.moduleTools.map((name) => (
              <li key={name} className="font-mono text-[12px]">
                {name}
              </li>
            ))}
          </ul>
        </div>
        {preview.dependencies.length > 0 && (
          <div>
            <h3 className="text-[13px] font-medium">{t('settings.plugins.dependencies')}</h3>
            <ul className="mt-1 flex flex-col gap-1">
              {preview.dependencies.map((dep) => (
                <li key={dep.id} className="font-mono text-[12px]">
                  {t('settings.plugins.dependency', { id: dep.id, range: dep.version })}
                </li>
              ))}
            </ul>
          </div>
        )}
        {preview.dependencyTools.length > 0 && (
          <div>
            <h3 className="text-[13px] font-medium">{t('settings.plugins.dependencyTools')}</h3>
            <ul className="mt-1 flex flex-col gap-1">
              {preview.dependencyTools.map((name) => (
                <li key={name} className="font-mono text-[12px]">
                  {name}
                </li>
              ))}
            </ul>
          </div>
        )}
        <div className="flex justify-end gap-2">
          <Button onClick={onCancel}>{t('settings.plugins.cancel')}</Button>
          <Button variant="primary" onClick={onAccept}>
            {t('settings.plugins.accept')}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
