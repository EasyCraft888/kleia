import { Plus, Trash2, TriangleAlert } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Checkbox } from '@/shared/ui/checkbox'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Textarea } from '@/shared/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import { mcpOAuthRedirect, type MCPServerDraft } from '../api/mcp'

type Transport = 'stdio' | 'http'
type Auth = 'headers' | 'oauth'

interface Row {
  key: number
  name: string
  value: string
  secret: boolean
}

export interface McpServerFormProps {
  onAdd: (draft: MCPServerDraft) => Promise<boolean>
  onCancel: () => void
  /** A server to start from (a preset of the catalog). */
  initial?: MCPServerDraft | undefined
}

/** Rows of environment variables or headers; a secret value is typed masked. */
function Variables({
  rows,
  addLabel,
  onChange,
}: {
  rows: readonly Row[]
  addLabel: string
  onChange: (rows: Row[]) => void
}) {
  const { t } = useTranslation()
  const next = useRef(0)
  const update = (key: number, patch: Partial<Row>) => {
    onChange(rows.map((r) => (r.key === key ? { ...r, ...patch } : r)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {rows.map((r) => (
        <div key={r.key} className="flex items-center gap-2">
          <Input
            aria-label={t('settings.mcp.variableName')}
            placeholder={t('settings.mcp.variableName')}
            className="w-44 font-mono"
            value={r.name}
            onChange={(e) => {
              update(r.key, { name: e.target.value })
            }}
          />
          <Input
            aria-label={t('settings.mcp.variableValue')}
            placeholder={t('settings.mcp.variableValue')}
            type={r.secret ? 'password' : 'text'}
            autoComplete="off"
            className="flex-1 font-mono"
            value={r.value}
            onChange={(e) => {
              update(r.key, { value: e.target.value })
            }}
          />
          <label className="flex items-center gap-1.5 text-[12px]">
            <Checkbox
              aria-label={t('settings.mcp.secret')}
              checked={r.secret}
              onCheckedChange={(checked) => {
                update(r.key, { secret: checked === true })
              }}
            />
            <span aria-hidden>{t('settings.mcp.secret')}</span>
          </label>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('settings.mcp.removeVariable', { name: r.name })}
            onClick={() => {
              onChange(rows.filter((x) => x.key !== r.key))
            }}
          >
            <Trash2 aria-hidden className="size-3.5" />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="self-start"
        onClick={() => {
          next.current += 1
          onChange([...rows, { key: next.current, name: '', value: '', secret: false }])
        }}
      >
        <Plus aria-hidden className="size-4" />
        {addLabel}
      </Button>
    </div>
  )
}

type Variable = Pick<Row, 'name' | 'value' | 'secret'>

const toRows = (vars: readonly Variable[] | null | undefined): Row[] =>
  (vars ?? []).map((v, i) => ({ key: -1 - i, name: v.name, value: v.value, secret: v.secret }))

const toVariables = (rows: readonly Row[]) =>
  rows.filter((r) => r.name.trim() !== '').map((r) => ({ name: r.name.trim(), value: r.value, secret: r.secret }))

/** Form to add an MCP server: a local program or a remote server. */
export function McpServerForm({ onAdd, onCancel, initial }: McpServerFormProps) {
  const { t } = useTranslation()
  const ids = useId()
  const [id, setId] = useState(initial?.id ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [transport, setTransport] = useState<Transport>(initial?.transport === 'http' ? 'http' : 'stdio')
  const [command, setCommand] = useState(initial?.command ?? '')
  const [args, setArgs] = useState((initial?.args ?? []).join('\n'))
  const [url, setUrl] = useState(initial?.url ?? '')
  const [env, setEnv] = useState<Row[]>(() => toRows(initial?.env))
  const [headers, setHeaders] = useState<Row[]>(() => toRows(initial?.headers))
  const [auth, setAuth] = useState<Auth>(initial?.auth === 'oauth' ? 'oauth' : 'headers')
  const [clientId, setClientId] = useState(initial?.oauthClientId ?? '')
  const [clientSecret, setClientSecret] = useState('')
  const [redirect, setRedirect] = useState('')
  const stdio = transport === 'stdio'
  const oauth = !stdio && auth === 'oauth'

  useEffect(() => {
    if (!oauth || redirect !== '') {
      return
    }
    mcpOAuthRedirect()
      .then(setRedirect)
      .catch(() => {
        setRedirect('')
      })
  }, [oauth, redirect])

  const field = (key: string, label: string, input: ReactNode, hint?: string) => (
    <div className="grid gap-1">
      <Label htmlFor={`${ids}-${key}`}>{label}</Label>
      {input}
      {hint !== undefined && <p className="text-[12px] text-muted-foreground">{hint}</p>}
    </div>
  )

  return (
    <form
      aria-label={t('settings.mcp.addTitle')}
      className="flex flex-col gap-3 rounded-lg border bg-card p-4"
      onSubmit={(event) => {
        event.preventDefault()
        void onAdd({
          id: id.trim(),
          name: name.trim(),
          transport,
          command: stdio ? command.trim() : '',
          args: stdio
            ? args
                .split('\n')
                .map((a) => a.trim())
                .filter((a) => a !== '')
            : [],
          env: stdio ? toVariables(env) : [],
          url: stdio ? '' : url.trim(),
          headers: stdio ? [] : toVariables(headers),
          auth: oauth ? 'oauth' : '',
          oauthClientId: oauth ? clientId.trim() : '',
          oauthClientSecret: oauth && clientId.trim() !== '' ? clientSecret : '',
          enabled: true,
        })
      }}
    >
      <h3 className="text-[15px] font-semibold">{t('settings.mcp.addTitle')}</h3>
      {field(
        'id',
        t('settings.mcp.id'),
        <Input
          id={`${ids}-id`}
          className="max-w-xs font-mono"
          value={id}
          onChange={(e) => {
            setId(e.target.value)
          }}
        />,
        t('settings.mcp.idHint'),
      )}
      {field(
        'name',
        t('settings.mcp.name'),
        <Input
          id={`${ids}-name`}
          className="max-w-xs"
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />,
      )}
      <ToggleGroup
        type="single"
        aria-label={t('settings.mcp.transport')}
        className="self-start"
        value={transport}
        onValueChange={(value) => {
          if (value === 'stdio' || value === 'http') {
            setTransport(value)
          }
        }}
      >
        <ToggleGroupItem value="stdio">{t('settings.mcp.stdio')}</ToggleGroupItem>
        <ToggleGroupItem value="http">{t('settings.mcp.http')}</ToggleGroupItem>
      </ToggleGroup>
      {stdio ? (
        <>
          {field(
            'command',
            t('settings.mcp.command'),
            <Input
              id={`${ids}-command`}
              className="font-mono"
              value={command}
              onChange={(e) => {
                setCommand(e.target.value)
              }}
            />,
          )}
          {field(
            'args',
            t('settings.mcp.args'),
            <Textarea
              id={`${ids}-args`}
              className="font-mono"
              rows={3}
              value={args}
              onChange={(e) => {
                setArgs(e.target.value)
              }}
            />,
            t('settings.mcp.argsHint'),
          )}
          <div className="text-[12px] font-medium text-muted-foreground">{t('settings.mcp.env')}</div>
          <Variables rows={env} addLabel={t('settings.mcp.addVariable')} onChange={setEnv} />
        </>
      ) : (
        <>
          <p className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-brand-800">
            <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
            <span>{t('settings.mcp.remote')}</span>
          </p>
          {field(
            'url',
            t('settings.mcp.url'),
            <Input
              id={`${ids}-url`}
              className="font-mono"
              value={url}
              onChange={(e) => {
                setUrl(e.target.value)
              }}
            />,
          )}
          <ToggleGroup
            type="single"
            aria-label={t('settings.mcp.auth')}
            className="self-start"
            value={auth}
            onValueChange={(value) => {
              if (value === 'headers' || value === 'oauth') {
                setAuth(value)
              }
            }}
          >
            <ToggleGroupItem value="headers">{t('settings.mcp.authHeaders')}</ToggleGroupItem>
            <ToggleGroupItem value="oauth">{t('settings.mcp.authOAuth')}</ToggleGroupItem>
          </ToggleGroup>
          {oauth && (
            <>
              <p className="text-[12px] text-muted-foreground">{t('settings.mcp.oauthHint')}</p>
              {field(
                'client-id',
                t('settings.mcp.oauthClientId'),
                <Input
                  id={`${ids}-client-id`}
                  className="max-w-md font-mono"
                  autoComplete="off"
                  value={clientId}
                  onChange={(e) => {
                    setClientId(e.target.value)
                  }}
                />,
                t('settings.mcp.oauthClientIdHint'),
              )}
              {clientId.trim() !== '' && (
                <>
                  {field(
                    'client-secret',
                    t('settings.mcp.oauthClientSecret'),
                    <Input
                      id={`${ids}-client-secret`}
                      className="max-w-md font-mono"
                      type="password"
                      autoComplete="off"
                      value={clientSecret}
                      onChange={(e) => {
                        setClientSecret(e.target.value)
                      }}
                    />,
                  )}
                  {redirect !== '' && (
                    <p className="text-[12px] text-muted-foreground">
                      {t('settings.mcp.oauthRedirect', { uri: redirect })}
                    </p>
                  )}
                </>
              )}
            </>
          )}
          <div className="text-[12px] font-medium text-muted-foreground">{t('settings.mcp.headers')}</div>
          <Variables rows={headers} addLabel={t('settings.mcp.addHeader')} onChange={setHeaders} />
        </>
      )}
      <p className="text-[12px] text-muted-foreground">{t('settings.mcp.secretHint')}</p>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t('settings.mcp.cancel')}
        </Button>
        <Button type="submit" disabled={id.trim() === '' || (stdio ? command.trim() === '' : url.trim() === '')}>
          {t('settings.mcp.save')}
        </Button>
      </div>
    </form>
  )
}
