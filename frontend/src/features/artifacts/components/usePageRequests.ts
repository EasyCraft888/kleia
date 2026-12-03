import { useCallback, useEffect, useRef, useState } from 'react'
import type { PageReply, PageRequest } from '@/shared/sandbox'
import {
  approvePageHost,
  fetchForPage,
  openPageSession,
  pageHosts,
  revokePageHost,
  type PageFetchResult,
  type PageOrigin,
  type PageSession,
} from '../api/artifacts'

/** A host the viewer asks the user about, for the page's opening. */
export interface HostQuestion {
  host: string
  /** The page's file name. */
  page: string
  origin: PageOrigin
  session: string
}

/** The user's answer: allow for the page, allow this time, or refuse. */
export type HostAnswer = 'page' | 'once' | 'refuse'

const REFUSED: PageReply = { ok: false, error: 'artifact.fetch_refused' }

function reply(result: PageFetchResult): PageReply {
  if (!result.ok) {
    return { ok: false, error: result.error }
  }
  return result
}

/**
 * The requests of a page in the viewer (ADR 0088): each is asked of Kleia
 * for this opening of the page, opened on its first request; a host the
 * user has not answered about yet waits for the question to be answered.
 * A refused host is not asked about again in the opening. A new revision of
 * the page, or a closed viewer, is a new opening.
 */
export function usePageRequests(path: string, revision: number, open: boolean) {
  const session = useRef<Promise<PageSession> | undefined>(undefined)
  const refused = useRef(new Set<string>())
  const waiting = useRef(new Map<string, ((allowed: boolean) => void)[]>())
  const [questions, setQuestions] = useState<HostQuestion[]>([])
  const [hosts, setHosts] = useState<string[]>([])

  const settle = useCallback((host: string, allowed: boolean) => {
    for (const resolve of waiting.current.get(host) ?? []) {
      resolve(allowed)
    }
    waiting.current.delete(host)
    setQuestions((current) => current.filter((question) => question.host !== host))
  }, [])

  const loadHosts = useCallback(() => {
    pageHosts(path)
      .then(setHosts)
      .catch(() => {
        setHosts([])
      })
  }, [path])

  useEffect(() => {
    session.current = undefined
    refused.current = new Set()
    for (const host of [...waiting.current.keys()]) {
      settle(host, false)
    }
    if (open) {
      loadHosts()
    }
  }, [path, revision, open, settle, loadHosts])

  const ask = useCallback((host: string, current: PageSession) => {
    return new Promise<boolean>((resolve) => {
      const pending = waiting.current.get(host)
      if (pending !== undefined) {
        pending.push(resolve)
        return
      }
      waiting.current.set(host, [resolve])
      setQuestions((asked) => [...asked, { host, page: current.name, origin: current.origin, session: current.id }])
    })
  }, [])

  const onRequest = useCallback(
    async ({ url }: PageRequest): Promise<PageReply> => {
      session.current ??= openPageSession(path)
      const opening = session.current
      const current = await opening.catch((error: unknown) => {
        if (session.current === opening) {
          session.current = undefined
        }
        throw error
      })
      const result = await fetchForPage(current.id, url)
      if (result.ok || result.ask === undefined) {
        return reply(result)
      }
      const host = result.ask
      if (refused.current.has(host) || !(await ask(host, current))) {
        return REFUSED
      }
      const again = await fetchForPage(current.id, url)
      return again.ok || again.ask === undefined ? reply(again) : REFUSED
    },
    [path, ask],
  )

  const answer = useCallback(
    (question: HostQuestion, choice: HostAnswer) => {
      if (choice === 'refuse') {
        refused.current.add(question.host)
        settle(question.host, false)
        return
      }
      const remember = choice === 'page'
      approvePageHost(question.session, question.host, remember)
        .then(() => {
          settle(question.host, true)
          if (remember) {
            loadHosts()
          }
        })
        .catch(() => {
          settle(question.host, false)
        })
    },
    [settle, loadHosts],
  )

  const revoke = useCallback(
    (host: string) => {
      revokePageHost(path, host)
        .catch(() => undefined)
        .finally(loadHosts)
    },
    [path, loadHosts],
  )

  return { onRequest, question: questions[0], answer, hosts, revoke }
}
