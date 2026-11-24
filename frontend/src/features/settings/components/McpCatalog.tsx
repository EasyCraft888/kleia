import { Plus, TriangleAlert } from 'lucide-react'
import { useId, useState } from 'react'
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
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import type { MCPPresetView, MCPServerDraft } from '../api/mcp'
import { McpServerIcon } from './McpServerIcon'

export interface McpCatalogProps {
  presets: readonly MCPPresetView[]
  /** Adds the preset with the values typed; rejects with its error code. */
  onAdd: (id: string, values: Record<string, string>) => Promise<void>
  /** Opens the custom form, filled from the preset. */
  onCustom: (draft: MCPServerDraft) => void
}

/**
 * The texts of a preset come from the locales, under keys built from its id
 * (settings.mcp.catalog.presets.<id>); a key a newer backend adds before its
 * translation falls back to a neutral value.
 */
function usePresetText() {
  const { t, i18n } = useTranslation()
  const tr = t as unknown as (key: string) => string
  const text = (key: string, fallback: string) => (i18n.exists(key) ? tr(key) : fallback)
  const base = (id: string) => `settings.mcp.catalog.presets.${id}`
  return {
    description: (id: string) => text(`${base(id)}.description`, ''),
    input: (id: string, name: string) => text(`${base(id)}.input.${name}`, name),
    runtimeMissing: (runtime: string) => text(`settings.mcp.catalog.runtimeMissing.${runtime}`, runtime),
  }
}

function Warning({ text }: { text: string }) {
  return (
    <p className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-brand-800">
      <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
      <span>{text}</span>
    </p>
  )
}

/** The dialog that asks for the values of a preset, then adds it. */
function PresetDialog({
  preset,
  onAdd,
  onCustom,
  onClose,
}: {
  preset: MCPPresetView
  onAdd: McpCatalogProps['onAdd']
  onCustom: McpCatalogProps['onCustom']
  onClose: () => void
}) {
  const { t } = useTranslation()
  const text = usePresetText()
  const ids = useId()
  const [values, setValues] = useState<Record<string, string>>({})
  const [failure, setFailure] = useState<unknown>(undefined)
  const [busy, setBusy] = useState(false)
  const name = preset.draft.name
  const inputs = preset.inputs ?? []
  const runtime = preset.runtime ?? ''

  return (
    <DialogContent className="gap-4 p-5">
      <DialogHeader>
        <DialogTitle className="flex items-center gap-2">
          <McpServerIcon id={preset.id} />
          {t('settings.mcp.catalog.dialogTitle', { name })}
        </DialogTitle>
        <DialogDescription>{text.description(preset.id)}</DialogDescription>
      </DialogHeader>
      <form
        aria-label={t('settings.mcp.catalog.dialogTitle', { name })}
        className="flex flex-col gap-3"
        onSubmit={(event) => {
          event.preventDefault()
          setBusy(true)
          setFailure(undefined)
          onAdd(preset.id, values)
            .then(onClose)
            .catch((error: unknown) => {
              setFailure(error)
            })
            .finally(() => {
              setBusy(false)
            })
        }}
      >
        {preset.remote && <Warning text={t('settings.mcp.remote')} />}
        {preset.runtimeMissing && runtime !== '' && (
          <Warning text={text.runtimeMissing(runtime)} />
        )}
        {preset.oauth && !preset.needsClient && (
          <p className="text-muted-foreground">{t('settings.mcp.catalog.oauthNoInput', { name })}</p>
        )}
        {preset.needsClient && (
          <p className="text-muted-foreground">
            {t('settings.mcp.catalog.ownClient', { name, uri: preset.redirect ?? '' })}
          </p>
        )}
        {inputs.length === 0 && !preset.oauth && (
          <p className="text-muted-foreground">{t('settings.mcp.catalog.noInput')}</p>
        )}
        {inputs.map((input) => (
          <div key={input.name} className="grid gap-1">
            <Label htmlFor={`${ids}-${input.name}`}>{text.input(preset.id, input.name)}</Label>
            <Input
              id={`${ids}-${input.name}`}
              className="font-mono"
              type={input.secret ? 'password' : 'text'}
              autoComplete="off"
              value={values[input.name] ?? ''}
              onChange={(e) => {
                setValues({ ...values, [input.name]: e.target.value })
              }}
            />
          </div>
        ))}
        {inputs.some((i) => i.secret) && (
          <p className="text-[12px] text-muted-foreground">{t('settings.mcp.secretHint')}</p>
        )}
        {failure !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
        <DialogFooter>
          <Button
            type="button"
            variant="ghost"
            className="mr-auto"
            onClick={() => {
              onCustom(preset.draft)
              onClose()
            }}
          >
            {t('settings.mcp.catalog.custom')}
          </Button>
          <DialogClose asChild>
            <Button type="button" variant="ghost">
              {t('settings.mcp.cancel')}
            </Button>
          </DialogClose>
          <Button type="submit" disabled={busy || inputs.some((i) => (values[i.name] ?? '').trim() === '')}>
            {preset.oauth ? t('settings.mcp.catalog.signIn', { name }) : t('settings.mcp.catalog.confirm')}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}

/**
 * Well-known MCP servers, added with their token only (ADR 0043), or
 * signed in with OAuth once added (ADR 0044).
 */
export function McpCatalog({ presets, onAdd, onCustom }: McpCatalogProps) {
  const { t } = useTranslation()
  const text = usePresetText()
  const [open, setOpen] = useState<MCPPresetView | undefined>(undefined)
  if (presets.length === 0) {
    return null
  }
  return (
    <section aria-labelledby="mcp-catalog-title" className="flex flex-col gap-2">
      <h3 id="mcp-catalog-title" className="text-[15px] font-semibold">
        {t('settings.mcp.catalog.title')}
      </h3>
      <p className="text-muted-foreground">{t('settings.mcp.catalog.description')}</p>
      <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        {presets.map((p) => {
          const name = p.draft.name
          const runtime = p.runtime ?? ''
          return (
            <li key={p.id} className="flex flex-col gap-1.5 rounded-lg border bg-card p-3">
              <div className="flex items-center gap-2">
                <McpServerIcon id={p.id} />
                <span className="font-medium">{name}</span>
                {p.remote && <Badge variant="outline">{t('settings.mcp.catalog.remote')}</Badge>}
                {p.oauth && <Badge variant="outline">{t('settings.mcp.catalog.oauth')}</Badge>}
                {p.added && <Badge>{t('settings.mcp.catalog.added')}</Badge>}
              </div>
              <p className="text-[12px] text-muted-foreground">{text.description(p.id)}</p>
              {p.runtimeMissing && runtime !== '' && (
                <p className="text-[12px] text-brand-800">{text.runtimeMissing(runtime)}</p>
              )}
              <Button
                variant="ghost"
                size="sm"
                className="mt-auto self-start"
                disabled={p.added}
                onClick={() => {
                  setOpen(p)
                }}
              >
                <Plus aria-hidden className="size-4" />
                {t('settings.mcp.catalog.add', { name })}
              </Button>
            </li>
          )
        })}
      </ul>
      <Dialog
        open={open !== undefined}
        onOpenChange={(o) => {
          if (!o) {
            setOpen(undefined)
          }
        }}
      >
        {open !== undefined && (
          <PresetDialog
            key={open.id}
            preset={open}
            onAdd={onAdd}
            onCustom={onCustom}
            onClose={() => {
              setOpen(undefined)
            }}
          />
        )}
      </Dialog>
    </section>
  )
}
