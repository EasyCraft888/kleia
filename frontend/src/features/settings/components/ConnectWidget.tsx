import type { WidgetProps } from '@rjsf/utils'
import { CircleCheck } from 'lucide-react'
import { createContext, useContext } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import type { Connection } from '../model/useConnection'

/** What the connect widget of an account form needs (ADR 0028). */
export interface ConnectContextValue {
  module: string
  kind: string
  /** The account's name is valid: the sign-in may start. */
  ready: boolean
  /** A name was typed: when not, the widget asks for it first. */
  named: boolean
  connection: Connection
  /** Starts the sign-in with the form as typed. */
  connect: () => void
  /** Picks one of several identities. */
  choose: (index: number) => void
}

export const ConnectContext = createContext<ConnectContextValue | undefined>(undefined)

/**
 * The connect step of an account form, in place of the field the sign-in
 * fills in (uiSchema "ui:widget": "connect"): the address signed in,
 * read-only, the button that signs in (again), the identity picker when
 * the provider reports several, and the error of a sign-in that failed.
 * A kind whose connection asks the OS for a permission (a mail app, ADR
 * 0029) says so next to the button, beforehand.
 */
export function ConnectWidget(props: WidgetProps) {
  const { t, i18n } = useTranslation()
  const tr = t as unknown as (key: string, params?: Record<string, string>) => string
  const ctx = useContext(ConnectContext)
  if (ctx === undefined) {
    return null
  }
  const { connection: c } = ctx
  const key = (name: string) => `modules.${ctx.module}.kinds.${ctx.kind}.${name}`
  const address = typeof props.value === 'string' ? props.value : ''
  return (
    <div id={props.id} className="flex flex-col items-start gap-2">
      {c.signedIn && address !== '' && (
        <p role="status" className="flex items-center gap-2 text-sm font-medium">
          <CircleCheck aria-hidden className="size-4 shrink-0" />
          {tr(key('connected'), { address })}
        </p>
      )}
      {c.identities.length > 1 && (
        <Select
          value={c.chosen >= 0 ? String(c.chosen) : ''}
          onValueChange={(v) => {
            ctx.choose(Number(v))
          }}
        >
          <SelectTrigger className="w-72" aria-label={tr(key('pick'))}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {c.identities.map((ident, i) => (
              <SelectItem key={ident.address} value={String(i)}>
                {ident.address}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button disabled={c.connecting || !ctx.ready || props.disabled === true} onClick={ctx.connect}>
          {tr(key(c.signedIn ? 'signInAgain' : 'connect'))}
        </Button>
        {!ctx.named && <p className="text-[12px] text-muted-foreground">{t('settings.accounts.nameFirst')}</p>}
        {i18n.exists(key('permission')) && (
          <p className="text-[12px] text-muted-foreground">{tr(key('permission'))}</p>
        )}
      </div>
      {c.error !== undefined && (
        <p className="text-[12px] text-primary">
          <ErrorMessage error={c.error} />
        </p>
      )}
    </div>
  )
}

/** The widgets an account form adds to SchemaForm. */
export const accountWidgets = { connect: ConnectWidget }
