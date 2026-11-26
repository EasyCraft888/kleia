import { useId, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { Label } from '@/shared/ui/label'
import { Textarea } from '@/shared/ui/textarea'
import type { AgentProfileView } from '../api/settings'

/** The longest description (subagent.MaxDraftDescription); the backend checks it again. */
const MAX_DESCRIPTION = 2000

export interface AgentDraftDialogProps {
  open: boolean
  /** Drafts the agent described; rejects with the coded refusal. */
  onDraft: (description: string) => Promise<AgentProfileView>
  /** The draft, to fill the editor with. */
  onDrafted: (draft: AgentProfileView) => void
  onClose: () => void
}

/**
 * "Write with help" (E39-4): the user describes the agent in plain words,
 * a model drafts it. A draft closes the dialog and fills the editor; a
 * refusal shows its message; Cancel leaves the editor as it was.
 */
export function AgentDraftDialog({ open, onDraft, onDrafted, onClose }: AgentDraftDialogProps) {
  const { t } = useTranslation()
  const id = useId()
  const [description, setDescription] = useState('')
  const [busy, setBusy] = useState(false)
  const [refusal, setRefusal] = useState<unknown>(undefined)

  const close = () => {
    setDescription('')
    setRefusal(undefined)
    setBusy(false)
    onClose()
  }
  const draft = async () => {
    setBusy(true)
    setRefusal(undefined)
    try {
      const profile = await onDraft(description.trim())
      onDrafted(profile)
      close()
    } catch (error: unknown) {
      setRefusal(error)
      setBusy(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          close()
        }
      }}
    >
      <DialogContent className="gap-3 p-5">
        <DialogHeader>
          <DialogTitle>{t('settings.subagents.writeWithHelp')}</DialogTitle>
          <DialogDescription>{t('settings.subagents.writeWithHelpDescription')}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-description`}>{t('settings.subagents.describeAgent')}</Label>
          <Textarea
            id={`${id}-description`}
            rows={5}
            maxLength={MAX_DESCRIPTION}
            value={description}
            onChange={(e) => {
              setDescription(e.target.value)
            }}
          />
        </div>
        {refusal !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={refusal} />
          </p>
        )}
        <DialogFooter>
          <Button type="button" onClick={close}>
            {t('settings.subagents.cancel')}
          </Button>
          {busy ? (
            <Button type="button" variant="primary" disabled>
              {t('settings.subagents.drafting')}
            </Button>
          ) : (
            <Button
              type="button"
              variant="primary"
              disabled={description.trim() === ''}
              onClick={() => void draft()}
            >
              {t('settings.subagents.draft')}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
