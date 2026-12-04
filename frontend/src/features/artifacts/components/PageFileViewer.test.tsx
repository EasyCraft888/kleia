import { render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { PageFileViewer } from './PageFileViewer'

const PATH = '/Users/ada/Documents/report.html'

const api = vi.hoisted(() => ({
  artifactViewToken: vi.fn((): Promise<string> => Promise.resolve('token-page')),
  openPageSession: vi.fn(() => Promise.resolve({ id: 's1', name: 'report.html', origin: 'clean' })),
  pageDomains: vi.fn(() => Promise.resolve([])),
  fetchForPage: vi.fn(),
  approvePageDomain: vi.fn(),
  revokePageDomain: vi.fn(),
}))

vi.mock('../api/artifacts', () => api)

describe('PageFileViewer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('asks the token of the page itself and shows it in the viewer', async () => {
    render(<PageFileViewer path={PATH} onClose={vi.fn()} onError={vi.fn()} />)
    const frame = (await screen.findAllByTitle('report.html')).find((element) => element instanceof HTMLIFrameElement)
    expect(frame).toHaveAttribute('src', '/artifact-view/token-page')
    expect(api.artifactViewToken).toHaveBeenCalledWith(PATH)
  })

  it('reports a refusal and shows no viewer', async () => {
    const refusal = new Error('files.outside_folders')
    api.artifactViewToken.mockRejectedValueOnce(refusal)
    const onError = vi.fn()
    render(<PageFileViewer path={PATH} onClose={vi.fn()} onError={onError} />)
    await waitFor(() => {
      expect(onError).toHaveBeenCalledWith(refusal)
    })
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
