import { useTranslation } from '@/shared/i18n'
import { SandboxedPage } from '@/shared/sandbox'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/shared/ui/dialog'
import { artifactViewSource } from '../model/card'

export interface PageViewerProps {
  name: string
  /** The page's view token; undefined: the viewer is closed. */
  token: string | undefined
  /** How many times Kleia rewrote the page: a new revision loads it again. */
  revision?: number
  onClose: () => void
}

/**
 * The viewer of a page (ADR 0088): a large dialog running the page in a
 * sandboxed frame Kleia serves with no network.
 */
export function PageViewer({ name, token, revision = 0, onClose }: PageViewerProps) {
  const { t } = useTranslation()
  return (
    <Dialog
      open={token !== undefined}
      onOpenChange={(open) => {
        if (!open) {
          onClose()
        }
      }}
    >
      <DialogContent closeLabel={t('artifacts.close')} className="h-[85vh] gap-3 p-4 sm:max-w-5xl">
        <DialogHeader className="pr-10">
          <DialogTitle className="truncate">{name}</DialogTitle>
          <DialogDescription className="sr-only">{t('artifacts.viewer', { name })}</DialogDescription>
        </DialogHeader>
        {token !== undefined && (
          <SandboxedPage
            key={revision}
            src={artifactViewSource(token)}
            title={name}
            className="min-h-0 w-full flex-1 rounded-md border bg-white"
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
