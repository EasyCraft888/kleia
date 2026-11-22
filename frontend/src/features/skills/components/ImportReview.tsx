import { FileText, ShieldAlert } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/shared/ui/dialog'
import type { SkillImport } from '../api/skills'

export interface ImportReviewProps {
  review: SkillImport
  onImport: () => void
  onCancel: () => void
}

/** What an imported skill says and holds, before the user adds it. */
export function ImportReview({ review, onImport, onCancel }: ImportReviewProps) {
  const { t } = useTranslation()
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          onCancel()
        }
      }}
    >
      <DialogContent className="max-h-[90vh] gap-3 overflow-y-auto p-5 sm:max-w-2xl">
        <DialogTitle>{t('skills.import.title')}</DialogTitle>
        <DialogDescription>{t('skills.import.from', { source: review.source })}</DialogDescription>
        <div className="flex items-center gap-2">
          <span className="font-semibold">{review.name}</span>
          {review.version !== '' && <Badge variant="outline">{review.version}</Badge>}
        </div>
        <p className="break-words">{review.description}</p>
        {review.allowedTools.length > 0 && (
          <p className="text-[12px] text-muted-foreground">
            {t('skills.allowedTools', { tools: review.allowedTools.join(', ') })}
          </p>
        )}
        <section aria-label={t('skills.import.instructions')} className="flex flex-col gap-1">
          <span className="text-[13px] font-medium">{t('skills.import.instructions')}</span>
          <pre className="max-h-64 overflow-auto whitespace-pre-wrap rounded-md border bg-accent p-3 font-mono text-[12px]">
            {review.instructions}
          </pre>
        </section>
        <section aria-label={t('skills.import.files')} className="flex flex-col gap-1">
          <span className="text-[13px] font-medium">{t('skills.import.files')}</span>
          <ul className="flex flex-col gap-1">
            {review.files.map((f) => (
              <li key={f} className="flex items-center gap-2">
                <FileText aria-hidden className="size-3.5 text-muted-foreground" />
                <code className="font-mono text-[12px]">{f}</code>
              </li>
            ))}
          </ul>
        </section>
        <p className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-brand-800">
          <ShieldAlert aria-hidden className="mt-0.5 size-4 flex-none" />
          <span>{t('skills.import.warning')}</span>
        </p>
        <DialogFooter>
          <Button onClick={onCancel}>{t('skills.import.cancel')}</Button>
          <Button variant="primary" onClick={onImport}>
            {t('skills.import.confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
