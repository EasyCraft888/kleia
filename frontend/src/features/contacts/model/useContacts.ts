import { useCallback, useEffect, useState } from 'react'
import {
  getContact,
  listContacts,
  listContactSources,
  type ContactCard,
  type ContactGroupItem,
  type ContactsListPage,
  type ContactsSourceView,
} from '../api/contacts'

/** How long the search waits after the last key before it reads again. */
export const SEARCH_DELAY_MS = 250

export interface ContactsFilter {
  account: string
  group: string
  text: string
}

export interface ContactsState {
  sources: ContactsSourceView[]
  /** The groups the group filter offers: those of the accounts last read without a group. */
  groups: ContactGroupItem[]
  filter: ContactsFilter
  setAccount: (account: string) => void
  setGroup: (group: string) => void
  setText: (text: string) => void
  page: ContactsListPage | undefined
  failure: unknown
  loading: boolean
  refresh: () => void
}

/**
 * The contacts panel's listing: the enabled accounts, then the contacts the
 * filter selects, read again on every change of the filter (the text after a
 * pause) and on every refresh. Changing the account clears the group.
 */
export function useContacts(): ContactsState {
  const [sources, setSources] = useState<ContactsSourceView[]>([])
  const [groups, setGroups] = useState<ContactGroupItem[]>([])
  const [filter, setFilter] = useState<ContactsFilter>({ account: '', group: '', text: '' })
  const [text, setTextNow] = useState('')
  const [page, setPage] = useState<ContactsListPage | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)
  const [round, setRound] = useState(0)
  // The request last answered: the panel is loading until it is the one asked.
  const asked = `${JSON.stringify(filter)}#${String(round)}`
  const [answered, setAnswered] = useState<string | undefined>(undefined)

  useEffect(() => {
    const timer = setTimeout(() => {
      setFilter((f) => (f.text === text ? f : { ...f, text }))
    }, SEARCH_DELAY_MS)
    return () => {
      clearTimeout(timer)
    }
  }, [text])

  useEffect(() => {
    let live = true
    const request = `${JSON.stringify(filter)}#${String(round)}`
    Promise.all([listContactSources(), listContacts(filter.account, filter.group, filter.text)])
      .then(([s, p]) => {
        if (live) {
          setSources(s)
          setPage(p)
          setFailure(undefined)
          if (filter.group === '') {
            setGroups(p.groups ?? [])
          }
        }
      })
      .catch((error: unknown) => {
        if (live) {
          setPage(undefined)
          setFailure(error)
        }
      })
      .finally(() => {
        if (live) {
          setAnswered(request)
        }
      })
    return () => {
      live = false
    }
  }, [filter, round])

  const setAccount = useCallback((account: string) => {
    setFilter((f) => ({ ...f, account, group: '' }))
  }, [])
  const setGroup = useCallback((group: string) => {
    setFilter((f) => ({ ...f, group }))
  }, [])
  const refresh = useCallback(() => {
    setRound((n) => n + 1)
  }, [])
  return {
    sources,
    groups,
    filter: { ...filter, text },
    setAccount,
    setGroup,
    setText: setTextNow,
    page,
    failure,
    loading: answered !== asked,
    refresh,
  }
}

export interface ContactState {
  contact: ContactCard | undefined
  failure: unknown
}

/** One contact, read when its card opens. */
export function useContact(ref: string): ContactState {
  const [contact, setContact] = useState<ContactCard | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)
  useEffect(() => {
    let live = true
    getContact(ref)
      .then((c) => {
        if (live) {
          setContact(c)
        }
      })
      .catch((error: unknown) => {
        if (live) {
          setFailure(error)
        }
      })
    return () => {
      live = false
    }
  }, [ref])
  return { contact, failure }
}
