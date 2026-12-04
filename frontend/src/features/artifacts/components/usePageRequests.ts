import { useCallback, useEffect, useRef, useState } from 'react'
import type { PageReply, PageRequest } from '@/shared/sandbox'
import {
  approvePageDomain,
  fetchForPage,
  openPageSession,
  pageDomains,
  revokePageDomain,
  type PageDomain,
  type PageFetchResult,
  type PageOrigin,
  type PageSession,
} from '../api/artifacts'

/** A host the viewer asks the user about, for the page's opening, and the domain an answer approves. */
export interface HostQuestion {
  host: string
  domain: string
  /** "Don't ask again" is offered for domain: the host has a registrable domain, and no rule forbids loosening. */
  always: boolean
  /** The page's file name. */
  page: string
  origin: PageOrigin
  session: string
}

/** The user's answer: allow the domain for good, allow it this time, or refuse. */
export type HostAnswer = 'always' | 'once' | 'refuse'

const REFUSED: PageReply = { ok: false, error: 'artifact.fetch_refused' }

function reply(result: PageFetchResult): PageReply {
  if (!result.ok) {
    return { ok: false, error: result.error }
  }
  return result
}

/**
 * The requests of a page in the viewer (ADR 0088): each is asked of Kleia
 * for this opening of the page, opened with the viewer; a domain the user
 * has not answered about yet waits for the question to be answered. A
 * refused domain is not asked about again in the opening. A new revision of
 * the page, or a closed viewer, is a new opening. The domains the opening
 * may read from, by a rule of the user or this time, are listed with their
 * revoke.
 */
export function usePageRequests(path: string, revision: number, open: boolean) {
  const session = useRef<Promise<PageSession> | undefined>(undefined)
  const refused = useRef(new Set<string>())
  const waiting = useRef(new Map<string, ((allowed: boolean) => void)[]>())
  const [questions, setQuestions] = useState<HostQuestion[]>([])
  const [domains, setDomains] = useState<PageDomain[]>([])

  const settle = useCallback((domain: string, allowed: boolean) => {
    for (const resolve of waiting.current.get(domain) ?? []) {
      resolve(allowed)
    }
    waiting.current.delete(domain)
    setQuestions((current) => current.filter((question) => question.domain !== domain))
  }, [])

  /** The opening of the page, opened on first use; a failed one is opened again next time. */
  const opening = useCallback(async () => {
    session.current ??= openPageSession(path)
    const pending = session.current
    return pending.catch((error: unknown) => {
      if (session.current === pending) {
        session.current = undefined
      }
      throw error
    })
  }, [path])

  const loadDomains = useCallback(() => {
    opening()
      .then((current) => pageDomains(current.id))
      .then(setDomains)
      .catch(() => {
        setDomains([])
      })
  }, [opening])

  useEffect(() => {
    session.current = undefined
    refused.current = new Set()
    for (const domain of [...waiting.current.keys()]) {
      settle(domain, false)
    }
    setDomains([])
    if (open) {
      loadDomains()
    }
  }, [path, revision, open, settle, loadDomains])

  const ask = useCallback((host: string, domain: string, always: boolean, current: PageSession) => {
    return new Promise<boolean>((resolve) => {
      const pending = waiting.current.get(domain)
      if (pending !== undefined) {
        pending.push(resolve)
        return
      }
      waiting.current.set(domain, [resolve])
      setQuestions((asked) => [
        ...asked,
        { host, domain, always, page: current.name, origin: current.origin, session: current.id },
      ])
    })
  }, [])

  const onRequest = useCallback(
    async ({ url }: PageRequest): Promise<PageReply> => {
      const current = await opening()
      const result = await fetchForPage(current.id, url)
      if (result.ok || result.ask === undefined) {
        return reply(result)
      }
      const domain = result.domain ?? result.ask
      if (refused.current.has(domain) || !(await ask(result.ask, domain, result.always === true, current))) {
        return REFUSED
      }
      const again = await fetchForPage(current.id, url)
      return again.ok || again.ask === undefined ? reply(again) : REFUSED
    },
    [opening, ask],
  )

  const answer = useCallback(
    (question: HostQuestion, choice: HostAnswer) => {
      if (choice === 'refuse') {
        refused.current.add(question.domain)
        settle(question.domain, false)
        return
      }
      approvePageDomain(question.session, question.host, choice)
        .then(() => {
          settle(question.domain, true)
        })
        .catch(() => {
          settle(question.domain, false)
        })
        .finally(loadDomains)
    },
    [settle, loadDomains],
  )

  const revoke = useCallback(
    (domain: string) => {
      opening()
        .then((current) => revokePageDomain(current.id, domain))
        .catch(() => undefined)
        .finally(loadDomains)
    },
    [opening, loadDomains],
  )

  return { onRequest, question: questions[0], answer, domains, revoke }
}
