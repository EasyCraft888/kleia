import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it, vi } from 'vitest'
import { IndexerState, type KnowledgeView } from '../api/knowledge'
import { EmailSources } from './EmailSources'

const api = vi.hoisted(() => ({
  emailAccounts: vi.fn(() => Promise.resolve([{ id: 'work', kind: 'imap_smtp', indexable: true, reason: '' }])),
  emailFolders: vi.fn((): Promise<string[]> => Promise.resolve(['INBOX', 'Archive'])),
  addEmailSource: vi.fn(() => Promise.resolve()),
  replaceEmailSource: vi.fn((): Promise<void> => Promise.resolve()),
  removeEmailSource: vi.fn(() => Promise.resolve()),
}))

vi.mock('../api/knowledge', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const documents = vi.hoisted(() => ({
  getDocuments: vi.fn(() => Promise.resolve({ types: [], modules: [] } as unknown)),
}))

vi.mock('../api/documents', async (importOriginal) => ({ ...(await importOriginal<object>()), ...documents }))

const SOURCE = {
  account: 'work',
  include: [
    { dimension: 'folder', value: 'Old' },
    { dimension: 'since', value: '2026-01-01' },
  ],
  exclude: [{ dimension: 'sender', value: '@news.example' }],
}

type Scope = NonNullable<KnowledgeView['scopes']>[number]

/** The section of a scope holding `emails`, with the progress given. */
const view = (progress: Partial<KnowledgeView['progress']> = {}, emails = [SOURCE]) => {
  const scope: Scope = { id: 'default', name: 'Default', default: true, sources: [], emails, contacts: [] }
  const v: KnowledgeView = {
    scopes: [scope],
    providers: [],
    toolkit: null,
    embedder: { provider: '', model: '', dimensions: 0 },
    store: { kind: '', url: '', collection: '', trusted: false, remote: false, consentedAt: '', error: '' },
    progress: { state: IndexerState.Idle, files: 0, done: 0, ...progress },
  }
  return v
}

beforeEach(() => {
  vi.clearAllMocks()
})

/** Renders the sources of the default scope; resolves `onSaved` once an action ran (as KnowledgeState.run does). */
function renderSources(v = view(), onSaved = vi.fn()) {
  const [scope] = v.scopes ?? []
  if (scope === undefined) {
    throw new Error('no scope')
  }
  const run = async (action: () => Promise<unknown>) => {
    await action()
    onSaved()
    return true
  }
  render(
    <EmailSources view={v} scope={scope} run={run} onReconnect={undefined}>
      <span />
    </EmailSources>,
  )
  return onSaved
}

it('shows what a source keeps and the count of an account with no total', () => {
  renderSources(view({ accounts: [{ kind: 'email', account: 'work', total: 0, done: 1240 }] }))
  expect(screen.getByText('Old · since 2026-01-01')).toBeVisible()
  expect(screen.getByText('1,240 emails')).toBeVisible()
})

it('counts the attachments an account skipped, with their plural form (E24-6)', () => {
  renderSources(view({ accounts: [{ kind: 'email', account: 'work', total: 12, done: 9, skipped: 3 }] }))
  expect(screen.getByText('9 / 12 emails · 3 attachments skipped')).toBeVisible()
})

it('says one attachment skipped', () => {
  renderSources(view({ accounts: [{ kind: 'email', account: 'work', total: 0, done: 2, skipped: 1 }] }))
  expect(screen.getByText('2 emails · 1 attachment skipped')).toBeVisible()
})

it('says nothing of the attachments when none is skipped', () => {
  renderSources(view({ accounts: [{ kind: 'email', account: 'work', total: 4, done: 4, skipped: 0 }] }))
  expect(screen.getByText('4 / 4 emails')).toBeVisible()
})

it('shows "every folder" for a source with no folder rule', () => {
  renderSources(view({}, [{ account: 'work', include: [], exclude: [] }]))
  expect(screen.getByText('Every folder')).toBeVisible()
})

it('edits a source in the same dialog: its rules filled in, replaced in place', async () => {
  const onSaved = renderSources()
  await userEvent.click(screen.getByRole('button', { name: 'Edit the emails of work' }))
  const dialog = await screen.findByRole('dialog', { name: 'Edit the emails of “work”' })
  expect(within(dialog).getByRole('radio', { name: 'work' })).toBeDisabled()
  expect(within(dialog).getByLabelText('Since')).toHaveValue('2026-01-01')
  expect(within(dialog).getByRole('textbox', { name: 'Senders to exclude' })).toHaveValue('@news.example')
  // A folder the server no longer lists stays, checked.
  expect(await within(dialog).findByRole('checkbox', { name: 'INBOX' })).not.toBeChecked()
  expect(within(dialog).getByRole('checkbox', { name: 'Old' })).toBeChecked()
  await userEvent.click(within(dialog).getByRole('checkbox', { name: 'Old' }))
  await userEvent.click(within(dialog).getByRole('checkbox', { name: 'INBOX' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'All the mail' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() => {
    expect(onSaved).toHaveBeenCalledOnce()
  })
  expect(api.replaceEmailSource).toHaveBeenCalledWith('default', SOURCE, {
    account: 'work',
    include: [{ dimension: 'folder', value: 'INBOX' }],
    exclude: [{ dimension: 'sender', value: '@news.example' }],
  })
})

it('keeps the dialog open with the refusal of the backend', async () => {
  api.replaceEmailSource.mockImplementationOnce(() =>
    Promise.reject(
      new Error('knowledge.unknown_account', {
        cause: { code: 'knowledge.unknown_account', params: { account: 'work' } },
      }),
    ),
  )
  const onSaved = renderSources()
  await userEvent.click(screen.getByRole('button', { name: 'Edit the emails of work' }))
  const dialog = await screen.findByRole('dialog', { name: 'Edit the emails of “work”' })
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  expect(
    await within(dialog).findByText(
      'The email account “work” is not configured: an email source needs an account of the settings.',
    ),
  ).toBeVisible()
  expect(onSaved).not.toHaveBeenCalled()
})

it('shows why the folders of an account cannot be read', async () => {
  api.emailFolders.mockImplementationOnce(() =>
    Promise.reject(
      new Error('email.unreachable', { cause: { code: 'email.unreachable', params: { account: 'work' } } }),
    ),
  )
  renderSources(view({}, []))
  await userEvent.click(screen.getByRole('button', { name: 'Add emails' }))
  const dialog = await screen.findByRole('dialog', { name: 'Add emails' })
  expect(within(dialog).getByRole('button', { name: 'Save' })).toBeDisabled()
  await userEvent.click(await within(dialog).findByRole('radio', { name: 'work' }))
  expect(await within(dialog).findByRole('alert')).toBeVisible()
  await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(api.addEmailSource).not.toHaveBeenCalled()
})

it('names every destination when both the embedder and the store are remote, and saves once confirmed', async () => {
  const v = view({}, [])
  v.embedder = { provider: 'kleia_toolkit', model: '', dimensions: 768 }
  v.toolkit = { id: 'kleia_toolkit', remote: true }
  v.store = { ...v.store, kind: 'qdrant', url: 'https://qdrant.example.com:6333', remote: true }
  const onSaved = renderSources(v)
  await userEvent.click(screen.getByRole('button', { name: 'Add emails' }))
  const dialog = await screen.findByRole('dialog', { name: 'Add emails' })
  await userEvent.click(await within(dialog).findByRole('radio', { name: 'work' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  const confirmation = await screen.findByRole('alertdialog')
  expect(within(confirmation).getByText('The content of your indexed emails is sent to Kleia toolkit.')).toBeVisible()
  expect(
    within(confirmation).getByText('The content of your indexed emails is sent to qdrant.example.com.'),
  ).toBeVisible()
  await userEvent.click(within(confirmation).getByRole('button', { name: 'Send and index' }))
  await waitFor(() => {
    expect(onSaved).toHaveBeenCalledOnce()
  })
  expect(api.addEmailSource).toHaveBeenCalledOnce()
})

it('names a remote document module with its consent, which reads the attachments (E24-6)', async () => {
  documents.getDocuments.mockImplementationOnce(() =>
    Promise.resolve({
      types: [{ type: 'pdf', modules: ['local_pdf', 'cloud_ocr'] }],
      modules: [
        { id: 'local_pdf', remote: false, state: 'ready', consented: false },
        { id: 'cloud_ocr', remote: true, state: 'ready', consented: true },
      ],
    }),
  )
  const onSaved = renderSources(view({}, []))
  await userEvent.click(screen.getByRole('button', { name: 'Add emails' }))
  const dialog = await screen.findByRole('dialog', { name: 'Add emails' })
  await userEvent.click(await within(dialog).findByRole('radio', { name: 'work' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  const confirmation = await screen.findByRole('alertdialog')
  expect(
    within(confirmation).getByText(
      'The attachments of your indexed emails are sent to cloud_ocr, which reads your documents.',
    ),
  ).toBeVisible()
  expect(within(confirmation).queryByText(/The content of your indexed emails/)).toBeNull()
  await userEvent.click(within(confirmation).getByRole('button', { name: 'Send and index' }))
  await waitFor(() => {
    expect(onSaved).toHaveBeenCalledOnce()
  })
})

it('removes a source', async () => {
  const onSaved = renderSources()
  await userEvent.click(screen.getByRole('button', { name: 'Remove the emails of work' }))
  await waitFor(() => {
    expect(onSaved).toHaveBeenCalledOnce()
  })
  expect(api.removeEmailSource).toHaveBeenCalledWith('default', SOURCE)
})

it('keeps the rules the dialog does not show when a source is edited', async () => {
  const personal = { ...SOURCE, exclude: [...SOURCE.exclude, { dimension: 'folder', value: 'Personal' }] }
  renderSources(view({}, [personal]))
  await userEvent.click(screen.getByRole('button', { name: 'Edit the emails of work' }))
  const dialog = await screen.findByRole('dialog', { name: 'Edit the emails of “work”' })
  await userEvent.click(await within(dialog).findByRole('checkbox', { name: 'INBOX' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() => {
    expect(api.replaceEmailSource).toHaveBeenCalledOnce()
  })
  expect(api.replaceEmailSource).toHaveBeenCalledWith('default', personal, {
    account: 'work',
    include: [
      { dimension: 'folder', value: 'Old' },
      { dimension: 'folder', value: 'INBOX' },
      { dimension: 'since', value: '2026-01-01' },
    ],
    exclude: [
      { dimension: 'sender', value: '@news.example' },
      { dimension: 'folder', value: 'Personal' },
    ],
  })
})

it('explains the disabled Save, and refuses a date partly typed', async () => {
  renderSources(view({}, []))
  await userEvent.click(screen.getByRole('button', { name: 'Add emails' }))
  const dialog = await screen.findByRole('dialog', { name: 'Add emails' })
  expect(within(dialog).getByRole('button', { name: 'Save' })).toHaveAccessibleDescription('Pick an account.')
  await userEvent.click(await within(dialog).findByRole('radio', { name: 'work' }))
  expect(within(dialog).getByRole('button', { name: 'Save' })).not.toHaveAccessibleDescription()
  const since = within(dialog).getByLabelText('Since')
  Object.defineProperty(since, 'validity', { configurable: true, value: { badInput: true } })
  fireEvent.change(since, { target: { value: '' } })
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  expect(within(dialog).getByText('Finish typing the date, or clear it to keep all the mail.')).toBeVisible()
  expect(since).toHaveAccessibleDescription('Finish typing the date, or clear it to keep all the mail.')
  expect(api.addEmailSource).not.toHaveBeenCalled()
  // "All the mail" clears it on purpose.
  Object.defineProperty(since, 'validity', { configurable: true, value: { badInput: false } })
  await userEvent.click(within(dialog).getByRole('button', { name: 'All the mail' }))
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() => {
    expect(api.addEmailSource).toHaveBeenCalledWith('default', { account: 'work', include: [], exclude: [] })
  })
})

it('disables Save while the request runs', async () => {
  let finish: () => void = () => undefined
  api.addEmailSource.mockImplementationOnce(
    () =>
      new Promise<void>((resolve) => {
        finish = resolve
      }),
  )
  const onSaved = renderSources(view({}, []))
  await userEvent.click(screen.getByRole('button', { name: 'Add emails' }))
  const dialog = await screen.findByRole('dialog', { name: 'Add emails' })
  await userEvent.click(await within(dialog).findByRole('radio', { name: 'work' }))
  const save = within(dialog).getByRole('button', { name: 'Save' })
  await userEvent.click(save)
  expect(save).toBeDisabled()
  await userEvent.click(save)
  expect(api.addEmailSource).toHaveBeenCalledOnce()
  finish()
  await waitFor(() => {
    expect(onSaved).toHaveBeenCalledOnce()
  })
})
