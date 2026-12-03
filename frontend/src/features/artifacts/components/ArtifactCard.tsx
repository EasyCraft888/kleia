import { Eye, FileSpreadsheet, FileText, FolderOpen, Globe, Presentation, SquareArrowOutUpRight } from 'lucide-react'
import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { ErrorMessage, toAppError, type AppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import {
  artifactStatus,
  artifactViewToken,
  onArtifactChanged,
  openArtifact,
  showArtifactInFolder,
} from '../api/artifacts'
import { parseArtifactCard, type ArtifactCardData, type ArtifactKind } from '../model/card'
import { PageViewer } from './PageViewer'

const KIND_ICONS: Record<ArtifactKind, ReactNode> = {
  page: <Globe aria-hidden className="size-4" />,
  spreadsheet: <FileSpreadsheet aria-hidden className="size-4" />,
  document: <FileText aria-hidden className="size-4" />,
  presentation: <Presentation aria-hidden className="size-4" />,
}

/**
 * The card of an artifact in the thread (ADR 0088): its name, kind and
 * size, and the actions view (pages only), open in the default application
 * and show in the folder. It asks whether its file is still there, and asks
 * again each time Kleia rewrites it, then shows its new size.
 */
export function ArtifactCard({ data }: { data: unknown }): ReactNode {
  const card = parseArtifactCard(data)
  return card === undefined ? null : <Card {...card} />
}

/**
 * How many times Kleia rewrote the file of path since the component
 * mounted: a viewer keyed on it loads the page again. onChange is told
 * each time.
 */
function useRevision(path: string, onChange?: () => void): number {
  const [revision, setRevision] = useState(0)
  useEffect(
    () =>
      onArtifactChanged((changed) => {
        if (changed === path) {
          setRevision((current) => current + 1)
          onChange?.()
        }
      }),
    [path, onChange],
  )
  return revision
}

/** An action of the user, its failure kept for display. */
function useAction() {
  const [failure, setFailure] = useState<AppError | undefined>()
  const act = (action: () => Promise<void>) => () => {
    setFailure(undefined)
    action().catch((error: unknown) => {
      setFailure(toAppError(error))
    })
  }
  return { failure, act }
}

function Card({ path, name, kind, size }: ArtifactCardData) {
  const { t, i18n } = useTranslation()
  // Unknown until the status answers: the actions stay available.
  const [present, setPresent] = useState(true)
  // The size the status read after Kleia rewrote the file; until then, the
  // size of the result.
  const [changedSize, setChangedSize] = useState<number | undefined>()
  const [token, setToken] = useState<string | undefined>()
  const { failure, act } = useAction()
  // A change of the file asks the status again: bumped on each change.
  const [asked, setAsked] = useState(0)
  const ask = useCallback(() => {
    setAsked((current) => current + 1)
  }, [])
  const revision = useRevision(path, ask)

  useEffect(() => {
    let current = true
    artifactStatus(path)
      .then((status) => {
        if (current) {
          setPresent(status.exists)
          if (asked > 0) {
            setChangedSize(status.size)
          }
        }
      })
      .catch(() => {
        // The status is a hint: the actions report their own failure.
      })
    return () => {
      current = false
    }
  }, [path, asked])

  return (
    <div className="flex flex-col gap-2 rounded-md border bg-card px-3 py-2.5">
      <div className="flex items-center gap-2.5">
        <span className="text-muted-foreground">{KIND_ICONS[kind]}</span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-[13px] font-medium">{name}</span>
          <span className="flex gap-1.5 text-[12px] text-muted-foreground">
            <span>{t(`artifacts.kind.${kind}`)}</span>
            <span aria-hidden>·</span>
            <span>{formatBytes(changedSize ?? size, i18n.language)}</span>
          </span>
        </div>
      </div>
      {!present && <p className="text-[12px] text-muted-foreground">{t('artifacts.missing')}</p>}
      <div className="flex flex-wrap gap-1.5">
        {kind === 'page' && (
          <Button
            size="sm"
            disabled={!present}
            onClick={act(async () => {
              setToken(await artifactViewToken(path))
            })}
          >
            <Eye aria-hidden className="size-3.5" />
            {t('artifacts.view')}
          </Button>
        )}
        <Button
          size="sm"
          disabled={!present}
          onClick={act(async () => {
            await openArtifact(path)
          })}
        >
          <SquareArrowOutUpRight aria-hidden className="size-3.5" />
          {t('artifacts.open')}
        </Button>
        <Button
          size="sm"
          disabled={!present}
          onClick={act(async () => {
            await showArtifactInFolder(path)
          })}
        >
          <FolderOpen aria-hidden className="size-3.5" />
          {t('artifacts.showInFolder')}
        </Button>
      </div>
      {failure !== undefined && (
        <p className="text-[12px] text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {kind === 'page' && (
        <PageViewer
          path={path}
          name={name}
          token={token}
          revision={revision}
          onClose={() => {
            setToken(undefined)
          }}
        />
      )}
    </div>
  )
}

/**
 * The change of an artifact in the thread: a line naming it, with View for
 * a page. The thread keeps one artifact, not one per change: the card of
 * its creation follows the file (ADR 0088).
 */
function ChangedLine({ path, name, kind }: ArtifactCardData) {
  const { t } = useTranslation()
  const [token, setToken] = useState<string | undefined>()
  const { failure, act } = useAction()
  const revision = useRevision(path)
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-2 text-[13px] text-muted-foreground">
        <span className="shrink-0">{KIND_ICONS[kind]}</span>
        <span className="min-w-0 truncate">{t('artifacts.changed', { name })}</span>
        {kind === 'page' && (
          <Button
            size="sm"
            onClick={act(async () => {
              setToken(await artifactViewToken(path))
            })}
          >
            <Eye aria-hidden className="size-3.5" />
            {t('artifacts.view')}
          </Button>
        )}
      </div>
      {failure !== undefined && (
        <p className="text-[12px] text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {kind === 'page' && (
        <PageViewer
          path={path}
          name={name}
          token={token}
          revision={revision}
          onClose={() => {
            setToken(undefined)
          }}
        />
      )}
    </div>
  )
}

/**
 * The result of artifact.update: the line of a change in place, or the card
 * of the new page written beside a file the user edited.
 */
function ArtifactChange({ data }: { data: unknown }): ReactNode {
  const card = parseArtifactCard(data)
  if (card === undefined) {
    return null
  }
  return card.changed ? <ChangedLine {...card} /> : <Card {...card} />
}

/** The thread's views of the artifact tools' results, registered by the shell. */
export function artifactResultViews() {
  return {
    'artifact.create': (data: unknown) => <ArtifactCard data={data} />,
    'artifact.update': (data: unknown) => <ArtifactChange data={data} />,
  }
}
