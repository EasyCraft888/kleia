import { Eye, FolderOpen, SquareArrowOutUpRight } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { openFile, previewFile, showFileInFolder, viewFile } from '../api/files'
import { fileViewSource, type FileContent, type FileView } from '../model/data'
import { FileContentView } from './FileContentView'

type State =
  | { kind: 'loading' }
  | { kind: 'text'; file: FileContent }
  | { kind: 'shown'; view: FileView }
  | { kind: 'failed'; error: unknown }

export interface FilePreviewPanelProps {
  path: string
  /** Asks the shell to open a web page in the page viewer. */
  onPage: (path: string) => void
}

/** The panel's state for a file: its text read, or what Kleia said it is. */
async function load(path: string): Promise<State> {
  const view = await viewFile(path)
  if (view.kind !== 'text') {
    return { kind: 'shown', view }
  }
  const preview = await previewFile(view.path)
  return {
    kind: 'text',
    file: {
      path: preview.path,
      size: preview.size,
      content: preview.content,
      truncated: preview.truncated,
      downloaded: preview.downloaded,
    },
  }
}

/**
 * Content of the side panel for a file, by what Kleia says it is: a text
 * as its preview, an image or a PDF from Kleia's file view, a web page in
 * the shell's page viewer, any other file opened at once in its default
 * application; or why it cannot be read.
 */
export function FilePreviewPanel({ path, onPage }: FilePreviewPanelProps) {
  const { t } = useTranslation()
  const [state, setState] = useState<State>({ kind: 'loading' })
  const [failure, setFailure] = useState<unknown>(undefined)
  // The shell's latest callback: a new one is no reason to load the file
  // again, nor to open it once more.
  const pageRequest = useRef(onPage)
  useEffect(() => {
    pageRequest.current = onPage
  }, [onPage])
  useEffect(() => {
    // Only the last load acts: under StrictMode's double effect, the page
    // viewer and the application open once.
    let active = true
    load(path)
      .then((next) => {
        if (!active) {
          return
        }
        setState(next)
        if (next.kind !== 'shown') {
          return
        }
        if (next.view.kind === 'page') {
          pageRequest.current(next.view.path)
        } else if (next.view.kind === 'other') {
          openFile(next.view.path).catch((error: unknown) => {
            if (active) {
              setFailure(error)
            }
          })
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setState({ kind: 'failed', error })
        }
      })
    return () => {
      active = false
    }
  }, [path])
  const act = (action: () => Promise<void>) => () => {
    setFailure(undefined)
    action().catch(setFailure)
  }
  switch (state.kind) {
    case 'loading':
      return <p className="p-4 text-muted-foreground">{t('files.loading')}</p>
    case 'failed':
      return (
        <p className="p-4 text-primary">
          <ErrorMessage error={state.error} />
        </p>
      )
    case 'text':
      return <FileContentView file={state.file} />
    case 'shown':
      break
  }
  const { view } = state
  switch (view.kind) {
    case 'image':
      return (
        <div className="p-4">
          <img alt={view.name} src={fileViewSource(view.token ?? '')} className="h-auto max-w-full" />
        </div>
      )
    case 'pdf':
      return <iframe title={view.name} src={fileViewSource(view.token ?? '')} className="block size-full border-0" />
    case 'text':
    case 'page':
    case 'other':
      return (
        <div className="flex flex-col gap-3 p-4">
          <div className="flex flex-col gap-0.5">
            <span className="truncate text-[14px] font-medium">{view.name}</span>
            <span className="text-[13px] text-muted-foreground">
              {t(view.kind === 'page' ? 'files.openedInViewer' : 'files.openedInApp')}
            </span>
          </div>
          <div className="flex flex-wrap gap-1.5">
            {view.kind === 'page' ? (
              <Button
                size="sm"
                onClick={() => {
                  onPage(view.path)
                }}
              >
                <Eye aria-hidden className="size-3.5" />
                {t('files.viewAgain')}
              </Button>
            ) : (
              <Button
                size="sm"
                onClick={act(async () => {
                  await openFile(view.path)
                })}
              >
                <SquareArrowOutUpRight aria-hidden className="size-3.5" />
                {t('files.openAgain')}
              </Button>
            )}
            <Button
              size="sm"
              onClick={act(async () => {
                await showFileInFolder(view.path)
              })}
            >
              <FolderOpen aria-hidden className="size-3.5" />
              {t('files.showInFolder')}
            </Button>
          </div>
          {failure !== undefined && (
            <p className="text-[12px] text-primary">
              <ErrorMessage error={failure} />
            </p>
          )}
        </div>
      )
  }
}
