import { useCallback, useEffect, useState } from 'react'
import { listMCPServers, onMCPChanged, type MCPServerView } from '../api/mcp'

export interface MCPServersState {
  servers: readonly MCPServerView[]
  /** Error of the last action, from its backend code. */
  failure: unknown
  /** Runs an action then reloads; the error, if any, is kept in `failure`. */
  run: (action: () => Promise<unknown>) => Promise<boolean>
  /** Reloads the servers. */
  reload: () => void
}

/** The MCP servers, reloaded whenever the backend reports a change. */
export function useMcpServers(): MCPServersState {
  const [servers, setServers] = useState<readonly MCPServerView[]>([])
  const [failure, setFailure] = useState<unknown>(undefined)

  const reload = useCallback(() => {
    listMCPServers().then(setServers).catch(setFailure)
  }, [])

  useEffect(() => {
    reload()
    return onMCPChanged(reload)
  }, [reload])

  const run = useCallback(
    async (action: () => Promise<unknown>) => {
      setFailure(undefined)
      try {
        await action()
        reload()
        return true
      } catch (error: unknown) {
        setFailure(error)
        return false
      }
    },
    [reload],
  )

  return { servers, failure, run, reload }
}
