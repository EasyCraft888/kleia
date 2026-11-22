import { useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import {
  acceptInstall,
  cancelInstall,
  listInstalled,
  previewInstall,
  type InstallPreview,
  type InstalledPlugin,
} from '../api/plugins'
import { InstallDialog } from './InstallDialog'

/** Installed plugins, and the dialog that accepts or cancels a local archive. */
export function PluginsSection() {
  const { t } = useTranslation()
  const [plugins, setPlugins] = useState<InstalledPlugin[]>([])
  const [preview, setPreview] = useState<InstallPreview | undefined>(undefined)
  const [failure, setFailure] = useState<unknown>(undefined)

  useEffect(() => {
    listInstalled().then(setPlugins).catch(setFailure)
  }, [])

  const install = () => {
    setFailure(undefined)
    previewInstall()
      .then((next) => {
        if (next.id !== '') {
          setPreview(next)
        }
      })
      .catch(setFailure)
  }
  const accept = () => {
    acceptInstall()
      .then(() => {
        setPreview(undefined)
        return listInstalled().then(setPlugins)
      })
      .catch(setFailure)
  }
  const cancel = () => {
    cancelInstall()
      .then(() => {
        setPreview(undefined)
      })
      .catch(setFailure)
  }

  return (
    <div className="flex flex-col gap-4">
      <p className="text-muted-foreground">{t('settings.plugins.description')}</p>
      {failure !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={failure} />
        </p>
      )}
      {plugins.length === 0 ? (
        <p className="text-muted-foreground">{t('settings.plugins.empty')}</p>
      ) : (
        <ul className="flex flex-col gap-1">
          {plugins.map((plugin) => (
            <li key={plugin.id} className="flex items-center gap-2 rounded-md border bg-card px-3 py-1.5">
              <span className="font-mono text-[12px]">{plugin.id}</span>
              {plugin.enabled && (
                <span className="text-[12px] text-muted-foreground">{t('settings.plugins.enabled')}</span>
              )}
            </li>
          ))}
        </ul>
      )}
      <div>
        <Button onClick={install}>{t('settings.plugins.install')}</Button>
      </div>
      {preview !== undefined && <InstallDialog preview={preview} onAccept={accept} onCancel={cancel} />}
    </div>
  )
}
