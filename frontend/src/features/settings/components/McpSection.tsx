import { ChevronDown, KeyRound, LogOut, Plus, Trash2, TriangleAlert, Wrench } from 'lucide-react'
import { useState } from 'react'
import { ErrorMessage, toAppError } from '@/shared/errors'
import { cn } from '@/shared/lib/cn'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/shared/ui/collapsible'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog'
import { Switch } from '@/shared/ui/switch'
import {
  addMCPPreset,
  addMCPServer,
  cancelMCPSignIn,
  removeMCPServer,
  setMCPServerEnabled,
  signInMCPServer,
  signOutMCPServer,
  type MCPServerDraft,
  type MCPServerView,
} from '../api/mcp'
import { useMcpPresets } from '../model/useMcpPresets'
import { useMcpServers } from '../model/useMcpServers'
import { McpCatalog } from './McpCatalog'
import { McpServerForm } from './McpServerForm'
import { McpServerIcon } from './McpServerIcon'

const STATES = ['disabled', 'starting', 'running', 'failed', 'crashed', 'sign_in_required'] as const
type State = (typeof STATES)[number]

const stateOf = (s: string): State => ((STATES as readonly string[]).includes(s) ? (s as State) : 'failed')

/** The sign-in of an OAuth server: sign in, the browser pending, sign out. */
function SignIn({
  server,
  name,
  signing,
  onSignIn,
  onCancel,
  onSignOut,
}: {
  server: MCPServerView
  name: string
  signing: boolean
  onSignIn: () => void
  onCancel: () => void
  onSignOut: () => void
}) {
  const { t } = useTranslation()
  if (signing) {
    return (
      <div className="flex items-center gap-2">
        <span className="text-muted-foreground" role="status">
          {t('settings.mcp.signingIn')}
        </span>
        <Button variant="ghost" size="sm" onClick={onCancel}>
          {t('settings.mcp.cancelSignIn')}
        </Button>
      </div>
    )
  }
  if (server.signedIn) {
    return (
      <div className="flex items-center gap-2">
        <Badge variant="outline">{t('settings.mcp.signedIn')}</Badge>
        <Button variant="ghost" size="sm" aria-label={t('settings.mcp.signOutName', { name })} onClick={onSignOut}>
          <LogOut aria-hidden className="size-3.5" />
          {t('settings.mcp.signOut')}
        </Button>
      </div>
    )
  }
  return (
    <Button size="sm" className="self-start" aria-label={t('settings.mcp.signInName', { name })} onClick={onSignIn}>
      <KeyRound aria-hidden className="size-3.5" />
      {t('settings.mcp.signIn')}
    </Button>
  )
}

interface SignInActions {
  signing: boolean
  onSignIn: () => void
  onCancelSignIn: () => void
  onSignOut: () => void
}

function ServerCard({
  server,
  onEnabled,
  onRemove,
  signIn,
}: {
  server: MCPServerView
  onEnabled: (enabled: boolean) => void
  onRemove: () => void
  signIn: SignInActions
}) {
  const { t } = useTranslation()
  const [unfolded, setUnfolded] = useState(false)
  const name = server.name === '' ? server.id : server.name
  const state = stateOf(server.state)
  const tools = server.tools ?? []
  const target = server.transport === 'http' ? server.url : [server.command, ...(server.args ?? [])].join(' ')
  return (
    <Card aria-label={name}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <McpServerIcon id={server.id} fallback={false} />
          {name}
        </CardTitle>
        <Badge variant={state === 'running' ? 'default' : 'outline'}>{t(`settings.mcp.state.${state}`)}</Badge>
        <Switch
          className="ml-auto"
          aria-label={t('settings.mcp.enable', { name })}
          checked={server.enabled}
          onCheckedChange={onEnabled}
        />
        <Button variant="ghost" size="icon-sm" aria-label={t('settings.mcp.remove', { name })} onClick={onRemove}>
          <Trash2 aria-hidden className="size-3.5" />
        </Button>
      </CardHeader>
      <CardContent>
        <div className="flex items-center gap-2 text-[12px] text-muted-foreground">
          <span>{t(server.transport === 'http' ? 'settings.mcp.http' : 'settings.mcp.stdio')}</span>
          <code className="truncate font-mono">{target}</code>
        </div>
        {server.remote && (
          <p className="flex items-start gap-2 rounded-md bg-brand-100 px-3 py-2 text-brand-800">
            <TriangleAlert aria-hidden className="mt-0.5 size-4 flex-none" />
            <span>{t('settings.mcp.remote')}</span>
          </p>
        )}
        {server.error != null && (
          <p className="text-primary">
            <ErrorMessage error={server.error} />
          </p>
        )}
        {server.auth === 'oauth' && server.enabled && (
          <SignIn
            server={server}
            name={name}
            signing={signIn.signing}
            onSignIn={signIn.onSignIn}
            onCancel={signIn.onCancelSignIn}
            onSignOut={signIn.onSignOut}
          />
        )}
        {tools.length === 0 ? (
          <p className="text-muted-foreground">{t('settings.mcp.noTools')}</p>
        ) : (
          <Collapsible open={unfolded} onOpenChange={setUnfolded} className="flex flex-col gap-1">
            <CollapsibleTrigger className="flex cursor-pointer items-center gap-1 self-start rounded-md text-[12px] font-medium text-muted-foreground hover:text-foreground">
              {t('settings.mcp.toolsCount', { count: tools.length })}
              <ChevronDown aria-hidden className={cn('size-3.5 transition-transform', unfolded && 'rotate-180')} />
            </CollapsibleTrigger>
            <CollapsibleContent>
              <ul className="flex flex-col gap-1">
                {tools.map((tool) => (
                  <li key={tool.server} className="flex flex-col gap-0.5">
                    <div className="flex items-center gap-2">
                      <Wrench aria-hidden className="size-3.5 text-muted-foreground" />
                      <code className="font-mono text-[12px]">{tool.name}</code>
                      {tool.description !== undefined && (
                        <span className="truncate text-[12px] text-muted-foreground">{tool.description}</span>
                      )}
                    </div>
                    {tool.error != null && (
                      <p className="pl-5 text-[12px] text-primary">
                        <ErrorMessage error={tool.error} />
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            </CollapsibleContent>
          </Collapsible>
        )}
      </CardContent>
    </Card>
  )
}

/** The form being filled: empty, or started from a preset. */
interface Adding {
  initial?: MCPServerDraft
  key: number
}

/** The MCP servers: status, tools, add (custom or from the catalog), disable, remove. */
export function McpSection() {
  const { t } = useTranslation()
  const { servers, failure, run, reload } = useMcpServers()
  const presets = useMcpPresets(servers)
  const [adding, setAdding] = useState<Adding | undefined>(undefined)
  const [removing, setRemoving] = useState<MCPServerView | undefined>(undefined)
  const [signing, setSigning] = useState<ReadonlySet<string>>(new Set())
  const mark = (id: string, on: boolean) => {
    setSigning((prev) => {
      const next = new Set(prev)
      if (on) {
        next.add(id)
      } else {
        next.delete(id)
      }
      return next
    })
  }
  /** Signs a server in; a cancelled sign-in is no failure. */
  const signIn = async (id: string) => {
    mark(id, true)
    await run(async () => {
      try {
        await signInMCPServer(id)
      } catch (error: unknown) {
        if (toAppError(error).code !== 'mcp.sign_in_cancelled') {
          throw error
        }
      }
    })
    mark(id, false)
  }
  const removingName = removing === undefined ? '' : removing.name === '' ? removing.id : removing.name

  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground">{t('settings.mcp.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {servers.length === 0 && <p className="text-muted-foreground">{t('settings.mcp.empty')}</p>}
      {servers.map((s) => (
        <ServerCard
          key={s.id}
          server={s}
          onEnabled={(enabled) => void run(() => setMCPServerEnabled(s.id, enabled))}
          onRemove={() => {
            setRemoving(s)
          }}
          signIn={{
            signing: signing.has(s.id),
            onSignIn: () => void signIn(s.id),
            onCancelSignIn: () => void cancelMCPSignIn(s.id),
            onSignOut: () => void run(() => signOutMCPServer(s.id)),
          }}
        />
      ))}
      {adding !== undefined ? (
        <McpServerForm
          key={adding.key}
          initial={adding.initial}
          onAdd={async (draft) => {
            const ok = await run(() => addMCPServer(draft))
            if (ok) {
              setAdding(undefined)
              if (draft.auth === 'oauth') {
                void signIn(draft.id)
              }
            }
            return ok
          }}
          onCancel={() => {
            setAdding(undefined)
          }}
        />
      ) : (
        <Button
          className="self-start"
          onClick={() => {
            setAdding({ key: Date.now() })
          }}
        >
          <Plus aria-hidden className="size-4" />
          {t('settings.mcp.add')}
        </Button>
      )}
      <McpCatalog
        presets={presets}
        onAdd={async (id, values) => {
          await addMCPPreset(id, values)
          reload()
          if (presets.some((p) => p.id === id && p.oauth)) {
            void signIn(id)
          }
        }}
        onCustom={(initial) => {
          setAdding({ initial, key: Date.now() })
        }}
      />
      <Dialog
        open={removing !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            setRemoving(undefined)
          }
        }}
      >
        <DialogContent className="gap-4 p-5">
          <DialogHeader>
            <DialogTitle>{t('settings.mcp.removeTitle', { name: removingName })}</DialogTitle>
            <DialogDescription>{t('settings.mcp.removeDescription')}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="ghost">{t('settings.mcp.cancel')}</Button>
            </DialogClose>
            <Button
              variant="destructive"
              onClick={() => {
                const id = removing?.id
                setRemoving(undefined)
                if (id !== undefined) {
                  void run(() => removeMCPServer(id))
                }
              }}
            >
              {t('settings.mcp.confirmRemove')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
