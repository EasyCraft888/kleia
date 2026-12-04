import { describeFeature, loadFeature } from '@amiceli/vitest-cucumber'
import { render, screen, waitFor } from '@testing-library/react'
import { expect, vi } from 'vitest'
import { FilePreviewPanel } from '.'

// In-memory backend behind the generated FilesService bindings: each file
// is what View tells about it (its kind, and a token for what Kleia serves),
// what Preview reads of a text, and the files Kleia opens or reveals.
const backend = vi.hoisted(() => {
  type Kind = 'text' | 'page' | 'image' | 'pdf' | 'other'
  interface StoredFile {
    kind: Kind
    content: string
    token?: string
  }
  const state = {
    files: new Map<string, StoredFile>(),
    refused: new Map<string, string>(),
    opened: [] as string[],
    revealed: [] as string[],
  }
  const nameOf = (path: string) => path.slice(path.lastIndexOf('/') + 1)
  const refusal = (path: string) => {
    const code = state.refused.get(path)
    return code === undefined ? undefined : new Error(code, { cause: JSON.stringify({ code }) })
  }
  return {
    state,
    reset() {
      state.files.clear()
      state.refused.clear()
      state.opened.length = 0
      state.revealed.length = 0
    },
    service: {
      View: (path: string) => {
        const error = refusal(path)
        if (error !== undefined) {
          return Promise.reject(error)
        }
        const file = state.files.get(path)
        if (file === undefined) {
          return Promise.reject(new Error('files.not_found', { cause: JSON.stringify({ code: 'files.not_found' }) }))
        }
        return Promise.resolve({
          path,
          name: nameOf(path),
          size: file.content.length,
          kind: file.kind,
          ...(file.token === undefined ? {} : { token: file.token }),
        })
      },
      // As the backend does today: only a text file is read, and a web
      // page is read as its source text.
      Preview: (path: string) => {
        const error = refusal(path)
        if (error !== undefined) {
          return Promise.reject(error)
        }
        const file = state.files.get(path)
        if (file === undefined || (file.kind !== 'text' && file.kind !== 'page')) {
          return Promise.reject(new Error('files.not_text', { cause: JSON.stringify({ code: 'files.not_text' }) }))
        }
        return Promise.resolve({
          path,
          name: nameOf(path),
          size: file.content.length,
          content: file.content,
          truncated: false,
          downloaded: false,
        })
      },
      Open: (path: string) => {
        state.opened.push(path)
        return Promise.resolve()
      },
      ShowInFolder: (path: string) => {
        state.revealed.push(path)
        return Promise.resolve()
      },
    },
  }
})

vi.mock('@/bindings/github.com/easycraft/kleia/internal/adapters/wails/filesservice', () => backend.service)

const feature = await loadFeature('./file-preview.feature')

describeFeature(feature, ({ Scenario, BeforeEachScenario }) => {
  const pageRequests: string[] = []

  BeforeEachScenario(() => {
    backend.reset()
    pageRequests.length = 0
  })

  /** The panel as the shell renders it for a file: the shell opens the page viewer itself. */
  const opens = (_ctx: unknown, path: string) => {
    render(
      <FilePreviewPanel
        path={path}
        onPage={(requested: string) => {
          pageRequests.push(requested)
        }}
      />,
    )
  }
  const shows = async (_ctx: unknown, text: string) => {
    expect(await screen.findByText(text)).toBeVisible()
  }

  Scenario('a text file shows its text', ({ Given, When, Then }) => {
    Given('the file {string} is a text file reading {string}', (_ctx, path: string, content: string) => {
      backend.state.files.set(path, { kind: 'text', content })
    })
    When('the side panel opens {string}', opens)
    Then('the panel shows {string}', shows)
  })

  Scenario('an image shows as an image served by Kleia', ({ Given, When, Then }) => {
    Given('the file {string} is an image Kleia serves with the token {string}', (_ctx, path: string, token: string) => {
      backend.state.files.set(path, { kind: 'image', content: 'PNG', token })
    })
    When('the side panel opens {string}', opens)
    Then('the panel shows the image {string} from {string}', async (_ctx, name: string, source: string) => {
      expect(await screen.findByRole('img', { name })).toHaveAttribute('src', source)
    })
  })

  Scenario('a PDF shows in a frame served by Kleia', ({ Given, When, Then }) => {
    Given('the file {string} is a PDF Kleia serves with the token {string}', (_ctx, path: string, token: string) => {
      backend.state.files.set(path, { kind: 'pdf', content: '%PDF', token })
    })
    When('the side panel opens {string}', opens)
    Then('the panel shows a frame titled {string} from {string}', async (_ctx, title: string, source: string) => {
      const frame = await screen.findByTitle(title)
      expect(frame.tagName).toBe('IFRAME')
      expect(frame).toHaveAttribute('src', source)
    })
  })

  Scenario(
    'a presentation opens in its application, and the panel offers to open it again or show it in its folder',
    ({ Given, When, Then, And }) => {
      Given('the file {string} is a file Kleia cannot show', (_ctx, path: string) => {
        backend.state.files.set(path, { kind: 'other', content: 'PK' })
      })
      When('the side panel opens {string}', opens)
      Then('Kleia opens {string} in its default application, once', async (_ctx, path: string) => {
        await waitFor(() => {
          expect(backend.state.opened).toEqual([path])
        })
        expect(backend.state.revealed).toEqual([])
      })
      And('the panel shows {string} and {string}', async (_ctx, name: string, notice: string) => {
        expect(await screen.findByText(name)).toBeVisible()
        expect(screen.getByText(notice)).toBeVisible()
      })
      And('the panel offers the actions {string} and {string}', (_ctx, openAgain: string, reveal: string) => {
        expect(screen.getByRole('button', { name: openAgain })).toBeEnabled()
        expect(screen.getByRole('button', { name: reveal })).toBeEnabled()
        // Offering is not doing: the file was opened once, never revealed.
        expect(backend.state.opened).toHaveLength(1)
        expect(backend.state.revealed).toEqual([])
      })
    },
  )

  Scenario('a web page asks the shell to open the page viewer and shows no text', ({ Given, When, Then, And }) => {
    Given('the file {string} is a web page whose source reads {string}', (_ctx, path: string, content: string) => {
      backend.state.files.set(path, { kind: 'page', content })
    })
    When('the side panel opens {string}', opens)
    Then('the shell is asked to open the page viewer for {string}', async (_ctx, path: string) => {
      await waitFor(() => {
        expect(pageRequests).toEqual([path])
      })
    })
    And('the panel does not show {string}', (_ctx, source: string) => {
      expect(screen.queryByText(source)).toBeNull()
    })
  })

  Scenario('a file Kleia may not read shows why', ({ Given, When, Then }) => {
    Given('the file {string} is refused with the code {string}', (_ctx, path: string, code: string) => {
      backend.state.refused.set(path, code)
    })
    When('the side panel opens {string}', opens)
    Then('the panel shows the error {string}', async (_ctx, message: string) => {
      expect(await screen.findByRole('alert')).toHaveTextContent(message)
    })
  })
})
