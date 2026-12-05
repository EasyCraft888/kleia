import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import en from '@/shared/i18n/locales/en.json'
import { renderInLocale } from '@/shared/i18n/testing'
import type { ModuleView } from '../api/settings'
import { ModulePage } from './ModulePage'

function page(over: Partial<ModuleView>) {
  const module: ModuleView = {
    id: 'gh',
    schema: { type: 'object', properties: {} },
    config: {},
    enabled: false,
    ...over,
  }
  renderInLocale(
    <ModulePage module={module} onSave={() => Promise.resolve(undefined)} onAccountsChanged={() => undefined} />,
    'en',
  )
}

describe('ModulePage of a privileged module (F16-2)', () => {
  it('says it runs programs, and which are not installed', () => {
    page({
      privileged: true,
      programs: [
        { name: 'gh', installed: false },
        { name: 'git', installed: true },
      ],
    })
    expect(screen.getByText(en.settings.modules.privileged)).toBeInTheDocument()
    expect(screen.getByText(en.settings.modules.programMissing.replace('{{program}}', 'gh'))).toBeInTheDocument()
    expect(screen.getByText(en.settings.modules.programInstalled.replace('{{program}}', 'git'))).toBeInTheDocument()
  })

  it('says nothing of programs for a plain module', () => {
    page({ id: 'memory' })
    expect(screen.queryByText(en.settings.modules.privileged)).not.toBeInTheDocument()
    expect(screen.queryByRole('list', { name: en.settings.modules.programs })).not.toBeInTheDocument()
  })
})

describe('ModulePage of a module whose kinds are added elsewhere (E29-2)', () => {
  const kind = { schema: { type: 'object', properties: {} }, available: false }

  it('lists its accounts but offers no new one', () => {
    page({
      id: 'calendar',
      accountKinds: { google: kind },
      accounts: [{ id: 'perso', kind: 'google', config: { address: 'alice@gmail.test' } }],
    })
    expect(screen.getByText('perso')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: en.settings.accounts.add })).not.toBeInTheDocument()
  })

  it('offers a new account when a kind is available', () => {
    page({ id: 'calendar', accountKinds: { google: kind, ics: { ...kind, available: true } } })
    expect(screen.getByRole('button', { name: en.settings.accounts.add })).toBeInTheDocument()
  })
})

describe('ModulePage of the calendar module with the kinds a user adds (E29-4)', () => {
  const caldav = {
    schema: {
      type: 'object',
      required: ['url', 'username', 'calendar'],
      properties: {
        url: { type: 'string', format: 'uri' },
        username: { type: 'string' },
        password: { type: 'string', format: 'password' },
        calendar: { type: 'string' },
      },
    },
    uiSchema: { 'ui:order': ['url', 'username', 'password', 'calendar'], calendar: { 'ui:widget': 'connect' } },
    available: true,
  }

  it('adds a CalDAV account from the generated form, its default calendar chosen by the connect step', async () => {
    page({
      id: 'calendar',
      accountKinds: {
        google: { schema: { type: 'object', properties: {} }, available: false },
        caldav,
        ics: {
          schema: { type: 'object', required: ['path'], properties: { path: { type: 'string' } } },
          available: true,
        },
      },
    })
    await userEvent.click(screen.getByRole('button', { name: en.settings.accounts.add }))
    const dialog = screen.getByRole('dialog')
    const kinds = en.modules.calendar.kinds
    expect(within(dialog).getAllByText(kinds.caldav.label).length).toBeGreaterThan(0)
    expect(within(dialog).getByLabelText(new RegExp(kinds.caldav.fields.url))).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: kinds.caldav.connect })).toBeInTheDocument()
  })
})

describe('ModulePage of the calendar module as one section of sources (E29-7)', () => {
  const ics = {
    schema: { type: 'object', required: ['path'], properties: { path: { type: 'string' } } },
    available: true,
  }

  it('names its accounts the calendar sources and says what can be added', () => {
    page({
      id: 'calendar',
      accountKinds: { ics },
      accounts: [{ id: 'holidays', kind: 'ics', config: { path: '/cal/holidays.ics' } }],
    })
    const section = screen.getByRole('region', { name: en.modules.calendar.accounts.title })
    expect(within(section).getByText(en.modules.calendar.accounts.hint)).toBeInTheDocument()
    expect(within(section).getByText('holidays')).toBeInTheDocument()
    expect(within(section).getByRole('button', { name: en.settings.accounts.remove })).toBeInTheDocument()
  })

  it('keeps "Accounts" for a module that names nothing', () => {
    page({ id: 'email', accountKinds: { imap: ics } })
    expect(screen.getByRole('region', { name: en.settings.accounts.title })).toBeInTheDocument()
  })
})

describe('ModulePage of the contacts module with the kinds a user adds (E28-4)', () => {
  const carddav = {
    schema: {
      type: 'object',
      required: ['url', 'username', 'addressBook'],
      properties: {
        url: { type: 'string', format: 'uri' },
        username: { type: 'string' },
        password: { type: 'string', format: 'password' },
        addressBook: { type: 'string' },
      },
    },
    uiSchema: { 'ui:order': ['url', 'username', 'password', 'addressBook'], addressBook: { 'ui:widget': 'connect' } },
    available: true,
  }

  it('adds a CardDAV account from the generated form, its address book chosen by the connect step', async () => {
    page({
      id: 'contacts',
      accountKinds: {
        google: { schema: { type: 'object', properties: {} }, available: false },
        carddav,
        vcf: {
          schema: { type: 'object', required: ['path'], properties: { path: { type: 'string' } } },
          available: true,
        },
      },
    })
    await userEvent.click(screen.getByRole('button', { name: en.settings.accounts.add }))
    const dialog = screen.getByRole('dialog')
    const kinds = en.modules.contacts.kinds
    expect(within(dialog).getAllByText(kinds.carddav.label).length).toBeGreaterThan(0)
    expect(within(dialog).getByLabelText(new RegExp(kinds.carddav.fields.url))).toBeInTheDocument()
    expect(within(dialog).getByText(kinds.carddav.fields.help.password)).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: kinds.carddav.connect })).toBeInTheDocument()
  })
})

describe('ModulePage of the contacts module as one section of sources (E28-7)', () => {
  const kind = (available: boolean) => ({ schema: { type: 'object', properties: {} }, available })

  it('lists every source with its kind and its address', () => {
    page({
      id: 'contacts',
      accountKinds: {
        google: kind(false),
        apple_contacts: kind(true),
        outlook_classic: kind(false),
        carddav: kind(true),
      },
      accounts: [
        { id: 'perso', kind: 'google', config: { address: 'alice@gmail.test' } },
        { id: 'mac', kind: 'apple_contacts', config: { address: 'Contacts' } },
        { id: 'nas', kind: 'carddav', config: { username: 'alice' } },
      ],
    })
    const section = screen.getByRole('region', { name: en.modules.contacts.accounts.title })
    expect(within(section).getByText(en.modules.contacts.accounts.hint)).toBeInTheDocument()
    const rows = within(section).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    const [google, mac, nas] = rows.map((r) => within(r))
    expect(google?.getByText(en.modules.contacts.kinds.google.label)).toBeInTheDocument()
    expect(google?.getByText('alice@gmail.test')).toBeInTheDocument()
    expect(mac?.getByText(en.modules.contacts.kinds.apple_contacts.label)).toBeInTheDocument()
    // A kind added later shows the same way, by its id and its address.
    expect(nas?.getByText('nas')).toBeInTheDocument()
    expect(nas?.getByText('alice')).toBeInTheDocument()
  })
})
