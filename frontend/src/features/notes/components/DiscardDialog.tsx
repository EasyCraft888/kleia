import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'

export interface DiscardDialogProps {
  open: boolean
  onDiscard: () => void
  onKeep: () => void
}

/** Asks before unsaved changes of a note are dropped. */
export function DiscardDialog({ open, onDiscard, onKeep }: DiscardDialogProps) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          onKeep()
        }
      }}
    >
      <DialogContent role="alertdialog" className="gap-4 p-5">
        <DialogHeader>
          <DialogTitle>{t('notes.discard.title')}</DialogTitle>
          <DialogDescription>{t('notes.discard.description')}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button onClick={onKeep}>{t('notes.discard.cancel')}</Button>
          <Button variant="destructive" onClick={onDiscard}>
            {t('notes.discard.confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
