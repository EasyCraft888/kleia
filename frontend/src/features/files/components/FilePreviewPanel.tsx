import { useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { previewFile } from '../api/files'
import type { FileContent } from '../model/data'
import { FileContentView } from './FileContentView'

type State = { kind: 'loading' } | { kind: 'loaded'; file: FileContent } | { kind: 'failed'; error: unknown }

/** Content of the side panel for a file: its preview, or why it cannot be read. */
export function FilePreviewPanel({ path }: { path: string }) {
  const { t } = useTranslation()
  const [state, setState] = useState<State>({ kind: 'loading' })
  useEffect(() => {
    let active = true
    previewFile(path)
      .then((p) => {
        if (active) {
          setState({
            kind: 'loaded',
            file: { path: p.path, size: p.size, content: p.content, truncated: p.truncated, downloaded: p.downloaded },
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
  switch (state.kind) {
    case 'loading':
      return <p className="p-4 text-muted-foreground">{t('files.loading')}</p>
    case 'failed':
      return (
        <p className="p-4 text-primary">
          <ErrorMessage error={state.error} />
        </p>
      )
    case 'loaded':
      return <FileContentView file={state.file} />
  }
}
