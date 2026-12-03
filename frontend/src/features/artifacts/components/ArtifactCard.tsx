import { Eye, FileSpreadsheet, FileText, FolderOpen, Globe, Presentation, SquareArrowOutUpRight } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { ErrorMessage, toAppError, type AppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { artifactStatus, artifactViewToken, openArtifact, showArtifactInFolder } from '../api/artifacts'
import { parseArtifactCard, type ArtifactKind } from '../model/card'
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
 * and show in the folder. It asks once whether its file is still there.
 */
export function ArtifactCard({ data }: { data: unknown }): ReactNode {
  const card = parseArtifactCard(data)
  return card === undefined ? null : <Card {...card} />
}

function Card({ path, name, kind, size }: { path: string; name: string; kind: ArtifactKind; size: number }) {
  const { t, i18n } = useTranslation()
  // Unknown until the status answers: the actions stay available.
  const [present, setPresent] = useState(true)
  const [token, setToken] = useState<string | undefined>()
  const [failure, setFailure] = useState<AppError | undefined>()

  useEffect(() => {
    let current = true
    artifactStatus(path)
      .then((status) => {
        if (current) {
          setPresent(status.exists)
        }
      })
      .catch(() => {
        // The status is a hint: the actions report their own failure.
      })
    return () => {
      current = false
    }
  }, [path])

  const act = (action: () => Promise<void>) => () => {
    setFailure(undefined)
    action().catch((error: unknown) => {
      setFailure(toAppError(error))
    })
  }

  return (
    <div className="flex flex-col gap-2 rounded-md border bg-card px-3 py-2.5">
      <div className="flex items-center gap-2.5">
        <span className="text-muted-foreground">{KIND_ICONS[kind]}</span>
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate text-[13px] font-medium">{name}</span>
          <span className="flex gap-1.5 text-[12px] text-muted-foreground">
            <span>{t(`artifacts.kind.${kind}`)}</span>
            <span aria-hidden>·</span>
            <span>{formatBytes(size, i18n.language)}</span>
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
          name={name}
          token={token}
          onClose={() => {
            setToken(undefined)
          }}
        />
      )}
    </div>
  )
}

/** The thread's view of artifact.create results, registered by the shell. */
export function artifactResultViews() {
  return {
    'artifact.create': (data: unknown) => <ArtifactCard data={data} />,
  }
}
