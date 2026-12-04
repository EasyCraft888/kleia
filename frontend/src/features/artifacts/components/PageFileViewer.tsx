import { useEffect, useState } from 'react'
import { fileName } from '@/shared/lib/text'
import { artifactViewToken } from '../api/artifacts'
import { PageViewer } from './PageViewer'

export interface PageFileViewerProps {
  /** The page's file, inside the allowed folders. */
  path: string
  onClose: () => void
  /** Kleia refused the page (its error code): the viewer stays closed. */
  onError: (error: unknown) => void
}

/**
 * The page viewer opened on a file the shell names (a page clicked in the
 * side panel): it asks Kleia for the page's token itself, then shows the
 * same viewer, in the same sandbox, as an artifact card's View.
 */
export function PageFileViewer({ path, onClose, onError }: PageFileViewerProps) {
  const [token, setToken] = useState<string | undefined>()
  useEffect(() => {
    let active = true
    artifactViewToken(path)
      .then((next) => {
        if (active) {
          setToken(next)
        }
      })
      .catch((error: unknown) => {
        if (active) {
          onError(error)
        }
      })
    return () => {
      active = false
    }
    // A new onError is no reason to ask for the token again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path])
  return <PageViewer path={path} name={fileName(path)} token={token} onClose={onClose} />
}
