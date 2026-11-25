import { useCallback, useEffect, useState } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { formatBytes } from '@/shared/lib/format'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import type { TranscriptionView } from '../api/settings'
import {
  cancelSpeechModelDownload,
  downloadSpeechModel,
  onSpeechModel,
  speechModelMissing,
  type SpeechModelNeed,
} from '../api/speech'

export interface TranscriptionSectionProps {
  transcription: TranscriptionView
  onSave: (v: TranscriptionView) => Promise<boolean>
}

type Model =
  | { state: 'checking' }
  | { state: 'installed' }
  | { state: 'missing'; need: SpeechModelNeed }
  | { state: 'downloading'; percent: number }
  | { state: 'unavailable'; error: unknown }

/**
 * The local transcription (ADR 0037, E13-6): the size of the speech model
 * and the language, and the model's download, only when the user asks.
 */
export function TranscriptionSection({ transcription, onSave }: TranscriptionSectionProps) {
  const { t, i18n } = useTranslation()
  const [language, setLanguage] = useState(transcription.language)
  const [model, setModel] = useState<Model>({ state: 'checking' })
  const [failure, setFailure] = useState<unknown>(undefined)

  const check = useCallback(() => {
    speechModelMissing().then(
      (need) => {
        setModel(need === undefined ? { state: 'installed' } : { state: 'missing', need })
      },
      (error: unknown) => {
        setModel({ state: 'unavailable', error })
      },
    )
  }, [])

  useEffect(() => {
    check()
  }, [check, transcription.modelSize])

  useEffect(
    () =>
      onSpeechModel((p) => {
        switch (p.state) {
          case 'running':
            setModel({ state: 'downloading', percent: p.percent })
            break
          case 'failed':
            setFailure(p.error)
            check()
            break
          default:
            check()
        }
      }),
    [check],
  )

  const save = (change: Partial<TranscriptionView>) => {
    setFailure(undefined)
    void onSave({ ...transcription, language, ...change })
  }

  return (
    <div className="flex max-w-lg flex-col gap-5">
      <p className="text-muted-foreground">{t('settings.transcription.description')}</p>
      <div className="flex flex-col gap-2">
        <span id="settings-transcription-size" className="font-medium">
          {t('settings.transcription.size')}
        </span>
        <ToggleGroup
          type="single"
          aria-labelledby="settings-transcription-size"
          value={transcription.modelSize}
          onValueChange={(size) => {
            if (size !== '') {
              save({ modelSize: size })
            }
          }}
        >
          {(transcription.sizes ?? []).map((size) => (
            <ToggleGroupItem key={size} value={size}>
              {t(`settings.transcription.sizes.${size}`, { defaultValue: size })}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        <p className="text-[12px] text-muted-foreground">{t('settings.transcription.sizeHint')}</p>
      </div>
      <div className="flex flex-col gap-2">
        <Label htmlFor="settings-transcription-language">{t('settings.transcription.language')}</Label>
        <div className="flex gap-2">
          <Input
            id="settings-transcription-language"
            aria-describedby="settings-transcription-language-hint"
            className="w-24"
            maxLength={2}
            placeholder={t('settings.transcription.languagePlaceholder')}
            value={language}
            onChange={(e) => {
              setLanguage(e.target.value)
            }}
          />
          <Button
            onClick={() => {
              save({})
            }}
          >
            {t('settings.transcription.save')}
          </Button>
        </div>
        <p id="settings-transcription-language-hint" className="text-[12px] text-muted-foreground">
          {t('settings.transcription.languageHint')}
        </p>
      </div>
      <section className="flex flex-col gap-2 border-t pt-4" aria-label={t('settings.transcription.model')}>
        <span className="font-medium">{t('settings.transcription.model')}</span>
        {model.state === 'installed' && (
          <p>{t('settings.transcription.installed', { size: transcription.modelSize })}</p>
        )}
        {model.state === 'unavailable' && (
          <p className="text-primary">
            <ErrorMessage error={model.error} />
          </p>
        )}
        {model.state === 'missing' && (
          <>
            <p>
              {t('settings.transcription.missing', {
                size: model.need.modelSize,
                bytes: formatBytes(model.need.size, i18n.language),
                source: model.need.source,
              })}
            </p>
            <div>
              <Button
                variant="primary"
                onClick={() => {
                  setFailure(undefined)
                  setModel({ state: 'downloading', percent: 0 })
                  downloadSpeechModel().catch((error: unknown) => {
                    setFailure(error)
                    check()
                  })
                }}
              >
                {t('settings.transcription.download')}
              </Button>
            </div>
          </>
        )}
        {model.state === 'downloading' && (
          <div className="flex items-center gap-3">
            <span
              role="progressbar"
              aria-label={t('settings.transcription.downloading')}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={model.percent}
            >
              {t('settings.transcription.progress', { percent: model.percent })}
            </span>
            <Button
              onClick={() => {
                void cancelSpeechModelDownload()
              }}
            >
              {t('settings.transcription.cancel')}
            </Button>
          </div>
        )}
        {failure !== undefined && (
          <p className="text-primary">
            <ErrorMessage error={failure} />
          </p>
        )}
      </section>
    </div>
  )
}
