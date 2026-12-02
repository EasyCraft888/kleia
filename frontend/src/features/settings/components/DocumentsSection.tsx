import { useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog'
import { consentToToolkit, setDocumentProvider } from '../api/documents'
import { TOOLKIT } from '../model/setupChoices'
import { useDocuments } from '../model/useDocuments'

/** The locale key of each document type; an unknown type is shown as it comes. */
const TYPE_KEYS = {
  pdf: 'documents.types.pdf',
  image: 'documents.types.image',
  office: 'documents.types.office',
  ebook: 'documents.types.ebook',
  other: 'documents.types.other',
} as const

const isKey = <K extends string>(keys: Readonly<Record<K, string>>, value: string): value is K => value in keys

/**
 * Document analysis: whether the Kleia toolkit, the only reader of
 * documents (ADR 0086), reads them, and which types it reads. A toolkit
 * on another computer is consented to only through the dialog "Documents
 * leave this computer", shown when it is chosen and offered again while it
 * is chosen without a consent; the backend never consents on its own.
 */
export function DocumentsSection() {
  const { t } = useTranslation()
  const { view, failure, run } = useDocuments()
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  if (view === undefined) {
    return failure === undefined ? null : (
      <p className="text-primary">
        <ErrorMessage error={failure} />
      </p>
    )
  }
  const types = (view.types ?? []).map((type) => (isKey(TYPE_KEYS, type) ? t(TYPE_KEYS[type]) : type)).join(', ')
  const chosen = view.provider === TOOLKIT
  const waiting = chosen && view.remote && !view.consented
  /** Runs one change at a time: the controls wait while it is saved. */
  const change = (action: () => Promise<unknown>) => {
    setBusy(true)
    void run(action).finally(() => {
      setBusy(false)
    })
  }
  const status = waiting
    ? t('settings.documents.waiting')
    : chosen
      ? t('settings.documents.on', { types })
      : t('settings.documents.off', { types })
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.documents.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <p role="status">{status}</p>
        {view.remote && <Badge variant="outline">{t('settings.documents.remote')}</Badge>}
      </div>
      <div className="flex flex-wrap gap-2">
        {!chosen && (
          <Button
            disabled={busy}
            onClick={() => {
              if (view.remote && !view.consented) {
                setAsking(true)
              } else {
                change(() => setDocumentProvider(TOOLKIT))
              }
            }}
          >
            {t('settings.documents.useToolkit')}
          </Button>
        )}
        {waiting && (
          <Button
            disabled={busy}
            onClick={() => {
              setAsking(true)
            }}
          >
            {t('settings.documents.giveConsent')}
          </Button>
        )}
        {chosen && (
          <Button
            variant="secondary"
            disabled={busy}
            onClick={() => {
              change(() => setDocumentProvider(''))
            }}
          >
            {t('settings.documents.stop')}
          </Button>
        )}
      </div>
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.documents.consent.title')}</DialogTitle>
            <DialogDescription>{t('settings.documents.consent.description')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t('settings.documents.consent.cancel')}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                setAsking(false)
                change(async () => {
                  await consentToToolkit()
                  if (!chosen) {
                    await setDocumentProvider(TOOLKIT)
                  }
                })
              }}
            >
              {chosen ? t('settings.documents.consent.give') : t('settings.documents.consent.useToolkit')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
