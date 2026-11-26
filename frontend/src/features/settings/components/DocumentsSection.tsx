import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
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
import {
  consentToModule,
  DocumentModuleState,
  resetDocumentRoutes,
  setDocumentRoutes,
  type DocumentModuleView,
  type DocumentRoutes,
  type DocumentsView,
} from '../api/documents'
import { useDocuments } from '../model/useDocuments'

/** The locale key of each document type; an unknown type is shown as it comes. */
const TYPE_KEYS = {
  pdf: 'documents.types.pdf',
  image: 'documents.types.image',
  office: 'documents.types.office',
  ebook: 'documents.types.ebook',
  other: 'documents.types.other',
} as const

const STATE_KEYS = {
  ready: 'settings.documents.state.ready',
  not_configured: 'settings.documents.state.not_configured',
  needs_account: 'settings.documents.state.needs_account',
} as const

const isKey = <K extends string>(keys: Readonly<Record<K, string>>, value: string): value is K => value in keys

/** The id of the Kleia toolkit's module (ADR 0065). */
const TOOLKIT = 'kleia_toolkit'

/** The table of the view, every type with its modules. */
const tableOf = (view: DocumentsView): DocumentRoutes =>
  Object.fromEntries((view.types ?? []).map((t) => [t.type, t.modules ?? []]))

/**
 * A remote module waiting for the user's consent: being added to a type,
 * or already listed there without one; or, routes given, the table about
 * to be saved with it ("Use the Kleia toolkit").
 */
interface Pending {
  type: string
  module: string
  adding: boolean
  routes?: DocumentRoutes
}

interface TypeListProps {
  type: string
  ids: string[]
  modules: DocumentModuleView[]
  name: (type: string) => string
  moduleName: (id: string) => string
  /** A save is in flight: the controls wait for it. */
  busy: boolean
  onChange: (ids: string[]) => void
  onAdd: (id: string) => void
  onConsent: (id: string) => void
}

/** A document type: its ordered modules, each movable and removable, and the module to add. */
function TypeList({ type, ids, modules, name, moduleName, busy, onChange, onAdd, onConsent }: TypeListProps) {
  const { t } = useTranslation()
  const [choice, setChoice] = useState('')
  const typeName = name(type)
  const available = modules.filter((m) => !ids.includes(m.id))
  const move = (from: number, to: number) => {
    const next = [...ids]
    const [id] = next.splice(from, 1)
    if (id !== undefined) {
      next.splice(to, 0, id)
      onChange(next)
    }
  }
  return (
    <section aria-labelledby={`documents-${type}`} className="flex flex-col gap-2">
      <h3 id={`documents-${type}`} className="font-semibold">
        {typeName}
      </h3>
      {ids.length === 0 && <p className="text-muted-foreground">{t('settings.documents.none')}</p>}
      <ol aria-label={typeName} className="flex flex-col gap-1">
        {ids.map((id, i) => {
          const module = modules.find((m) => m.id === id)
          const label = moduleName(id)
          const waiting = module?.remote === true && !module.consented
          return (
            <li key={id} className="flex flex-wrap items-center gap-2 rounded-md border bg-card px-3 py-1.5">
              <span className="flex-1 truncate">{label}</span>
              {module?.remote === true && <Badge variant="outline">{t('settings.documents.remote')}</Badge>}
              {module !== undefined && (
                <Badge variant={module.state === DocumentModuleState.DocumentModuleReady ? 'default' : 'accent'}>
                  {isKey(STATE_KEYS, module.state) ? t(STATE_KEYS[module.state]) : module.state}
                </Badge>
              )}
              {waiting && (
                <>
                  <Badge variant="accent-outline">{t('settings.documents.waiting')}</Badge>
                  <Button
                    variant="secondary"
                    size="sm"
                    disabled={busy}
                    aria-label={t('settings.documents.giveConsentLabel', { module: label })}
                    onClick={() => {
                      onConsent(id)
                    }}
                  >
                    {t('settings.documents.giveConsent')}
                  </Button>
                </>
              )}
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy || i === 0}
                aria-label={t('settings.documents.moveUp', { module: label })}
                onClick={() => {
                  move(i, i - 1)
                }}
              >
                <ArrowUp aria-hidden className="size-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy || i === ids.length - 1}
                aria-label={t('settings.documents.moveDown', { module: label })}
                onClick={() => {
                  move(i, i + 1)
                }}
              >
                <ArrowDown aria-hidden className="size-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                disabled={busy}
                aria-label={t('settings.documents.remove', { module: label })}
                onClick={() => {
                  onChange(ids.filter((m) => m !== id))
                }}
              >
                <Trash2 aria-hidden className="size-3.5" />
              </Button>
            </li>
          )
        })}
      </ol>
      {available.length > 0 && (
        <div className="flex items-center gap-2">
          <select
            aria-label={t('settings.documents.addLabel', { type: typeName })}
            className="h-8 rounded-md border bg-background px-2"
            value={choice}
            disabled={busy}
            onChange={(e) => {
              setChoice(e.target.value)
            }}
          >
            <option value="">{t('settings.documents.addPlaceholder')}</option>
            {available.map((m) => (
              <option key={m.id} value={m.id}>
                {moduleName(m.id)}
              </option>
            ))}
          </select>
          <Button
            variant="secondary"
            disabled={busy || choice === ''}
            onClick={() => {
              onAdd(choice)
              setChoice('')
            }}
          >
            <Plus aria-hidden className="size-4" />
            {t('settings.documents.add', { type: typeName })}
          </Button>
        </div>
      )}
    </section>
  )
}

/**
 * Document analysis (E38-9): for each document type, the ordered modules
 * that read it. Every change saves the whole table. A remote module is
 * consented to only through the dialog "Documents leave this computer",
 * shown when it is added and offered again while it is listed without a
 * consent; the backend never consents on its own.
 */
export function DocumentsSection() {
  const { t, i18n } = useTranslation()
  const { view, failure, run } = useDocuments()
  const [pending, setPending] = useState<Pending | undefined>(undefined)
  const [busy, setBusy] = useState(false)
  const typeName = (type: string) => (isKey(TYPE_KEYS, type) ? t(TYPE_KEYS[type]) : type)
  const moduleName = (id: string) => {
    const key = `documents.modules.${id}`
    return i18n.exists(key) ? (t as unknown as (k: string) => string)(key) : id
  }
  if (view === undefined) {
    return failure === undefined ? null : (
      <p className="text-primary">
        <ErrorMessage error={failure} />
      </p>
    )
  }
  const modules = view.modules ?? []
  const table = tableOf(view)
  /** Runs one change at a time: the controls wait while it is saved. */
  const change = (action: () => Promise<unknown>) => {
    setBusy(true)
    void run(action).finally(() => {
      setBusy(false)
    })
  }
  const save = (type: string, ids: string[]) => {
    change(() => setDocumentRoutes({ ...table, [type]: ids }))
  }
  const add = (type: string, id: string) => {
    const module = modules.find((m) => m.id === id)
    if (module?.remote === true && !module.consented) {
      setPending({ type, module: id, adding: true })
      return
    }
    save(type, [...(table[type] ?? []), id])
  }
  /** "Use the Kleia toolkit": every type read by the toolkit alone, saved as any change. */
  const toolkit = modules.find((m) => m.id === TOOLKIT)
  const chooseToolkit = (module: DocumentModuleView) => {
    const routes = Object.fromEntries(Object.keys(table).map((type) => [type, [module.id]]))
    if (module.remote && !module.consented) {
      setPending({ type: '', module: module.id, adding: false, routes })
      return
    }
    change(() => setDocumentRoutes(routes))
  }
  const confirm = (p: Pending) => {
    change(async () => {
      await consentToModule(p.module)
      if (p.routes !== undefined) {
        await setDocumentRoutes(p.routes)
      } else if (p.adding) {
        await setDocumentRoutes({ ...table, [p.type]: [...(table[p.type] ?? []), p.module] })
      }
    })
  }
  return (
    <div className="flex flex-col gap-6">
      <p className="text-muted-foreground">{t('settings.documents.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {(view.types ?? []).map(({ type }) => (
        <TypeList
          key={type}
          type={type}
          ids={table[type] ?? []}
          modules={modules}
          name={typeName}
          moduleName={moduleName}
          busy={busy}
          onChange={(ids) => {
            save(type, ids)
          }}
          onAdd={(id) => {
            add(type, id)
          }}
          onConsent={(id) => {
            setPending({ type, module: id, adding: false })
          }}
        />
      ))}
      <div className="flex flex-wrap gap-2">
        {toolkit !== undefined && (
          <Button
            disabled={busy}
            onClick={() => {
              chooseToolkit(toolkit)
            }}
          >
            {t('settings.documents.useToolkit')}
          </Button>
        )}
        <Button
          variant="secondary"
          disabled={busy}
          onClick={() => {
            change(resetDocumentRoutes)
          }}
        >
          {t('settings.documents.reset')}
        </Button>
      </div>
      <Dialog
        open={pending !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            setPending(undefined)
          }
        }}
      >
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.documents.consent.title')}</DialogTitle>
            <DialogDescription>
              {pending !== undefined &&
                (pending.routes === undefined
                  ? t('settings.documents.consent.description', {
                      type: typeName(pending.type),
                      module: moduleName(pending.module),
                    })
                  : t('settings.documents.consent.descriptionAllIndexed', { module: moduleName(pending.module) }))}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">{t('settings.documents.consent.cancel')}</Button>
            </DialogClose>
            <Button
              onClick={() => {
                if (pending !== undefined) {
                  confirm(pending)
                }
                setPending(undefined)
              }}
            >
              {pending?.routes !== undefined
                ? t('settings.documents.consent.useToolkit')
                : pending?.adding === false
                  ? t('settings.documents.consent.give')
                  : t('settings.documents.consent.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
