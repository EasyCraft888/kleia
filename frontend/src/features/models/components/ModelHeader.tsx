import { useTranslation } from '@/shared/i18n'
import { providerName } from '@/shared/lib/providers'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/shared/ui/dialog'
import { useModel } from '../model/useModel'
import { ModelSelector } from './ModelSelector'
import { UsageIndicator } from './UsageIndicator'

export interface ModelHeaderProps {
  conversationId: string | undefined
  /** Creates a conversation when a model is chosen before any message. */
  createConversation: () => Promise<string>
}

/** Model selector and usage of the conversation header (E7-5). */
export function ModelHeader({ conversationId, createConversation }: ModelHeaderProps) {
  const { t } = useTranslation()
  const { models, current, usage, pending, choose, confirm, cancel } = useModel(conversationId, createConversation)
  const provider = pending === null ? '' : providerName(pending.provider)
  return (
    <>
      <ModelSelector models={models} current={current} onChoose={choose} />
      <div className="ml-auto">{usage !== undefined && <UsageIndicator usage={usage} />}</div>
      <Dialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) {
            cancel()
          }
        }}
      >
        <DialogContent className="gap-4 p-6">
          <DialogTitle>{t('models.confirmRemote.title')}</DialogTitle>
          <DialogDescription>{t('models.confirmRemote.body', { provider })}</DialogDescription>
          <DialogFooter>
            <Button onClick={cancel}>{t('models.confirmRemote.cancel')}</Button>
            <Button variant="primary" onClick={confirm}>
              {t('models.confirmRemote.confirm', { provider })}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
