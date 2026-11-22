import { ChevronLeft, ChevronRight, ImageOff } from 'lucide-react'
import type { KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/shared/ui/dialog'
import { attachmentUrl } from '../api/chat'
import type { Attachment } from '../model/thread'

export interface AttachmentLightboxProps {
  /** The images of the message whose bytes are stored, in order. */
  images: readonly Attachment[]
  /** Index of the image shown; undefined: closed. */
  index: number | undefined
  onIndex: (index: number | undefined) => void
  /** The bytes of an image could not be loaded. */
  onBroken: (id: string) => void
  broken: ReadonlySet<string>
}

/**
 * The full image of a thumbnail, with its name, and previous / next among
 * the images of its message (buttons, Left / Right). Esc closes it: the
 * chat's Esc-to-stop ignores a key pressed while a dialog is open.
 */
export function AttachmentLightbox({ images, index, onIndex, onBroken, broken }: AttachmentLightboxProps) {
  const { t } = useTranslation()
  const current = index === undefined ? undefined : images[index]
  const total = images.length
  const step = (delta: number) => {
    if (index !== undefined && total > 0) {
      onIndex((index + delta + total) % total)
    }
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
      event.preventDefault()
      step(event.key === 'ArrowLeft' ? -1 : 1)
    }
  }
  return (
    <Dialog
      open={current !== undefined}
      onOpenChange={(open) => {
        if (!open) {
          onIndex(undefined)
        }
      }}
    >
      {current !== undefined && index !== undefined && (
        <DialogContent
          closeLabel={t('chat.attachments.lightbox.close')}
          aria-describedby={undefined}
          className="w-[960px] gap-3 p-4 sm:max-w-[min(960px,calc(100%-2rem))]"
          onKeyDown={onKeyDown}
        >
          <DialogTitle className="truncate pr-10 text-[14px]" title={current.name}>
            {current.name}
          </DialogTitle>
          <span aria-live="polite" aria-atomic className="sr-only">
            {t('chat.attachments.lightbox.announce', { name: current.name, n: index + 1, total })}
          </span>
          {broken.has(current.id) ? (
            <div className="flex h-[240px] flex-col items-center justify-center gap-2 rounded-md border text-muted-foreground">
              <ImageOff aria-hidden className="size-6" />
              {t('chat.attachments.unavailable')}
            </div>
          ) : (
            // From Kleia's local asset route, by id, never the network (ADR 0006).
            <img
              src={attachmentUrl(current.id, current.name)}
              alt={current.name}
              draggable={false}
              className="max-h-[70vh] min-h-0 w-full object-contain"
              onError={() => {
                onBroken(current.id)
              }}
            />
          )}
          {total > 1 && (
            <div className="flex items-center justify-between gap-2">
              <Button
                variant="ghost"
                size="icon"
                aria-label={t('chat.attachments.lightbox.previous')}
                onClick={() => {
                  step(-1)
                }}
              >
                <ChevronLeft aria-hidden className="size-4" />
              </Button>
              <span className="text-[12px] text-muted-foreground">
                {t('chat.attachments.lightbox.position', { n: index + 1, total })}
              </span>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t('chat.attachments.lightbox.next')}
                onClick={() => {
                  step(1)
                }}
              >
                <ChevronRight aria-hidden className="size-4" />
              </Button>
            </div>
          )}
        </DialogContent>
      )}
    </Dialog>
  )
}
