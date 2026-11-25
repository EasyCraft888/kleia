import { Events } from '@wailsio/runtime'
import * as SpeechModelService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/speechmodelservice'

/** What the speech model of the settings still needs; undefined when it is in place. */
export interface SpeechModelNeed {
  modelSize: string
  size: number
  source: string
}

/** What the speech model still needs to download (ADR 0037); undefined when it is on this computer. */
export async function speechModelMissing(): Promise<SpeechModelNeed | undefined> {
  const need = await SpeechModelService.Missing()
  return need === null ? undefined : { modelSize: need.modelSize, size: need.size, source: need.source }
}

/** Starts the download the user asked for; its progress comes through `onSpeechModel`. */
export async function downloadSpeechModel(): Promise<void> {
  await SpeechModelService.Download()
}

/** Stops the download. */
export async function cancelSpeechModelDownload(): Promise<boolean> {
  return SpeechModelService.CancelDownload()
}

/** A step of the download of the speech model. */
export type SpeechModelProgress =
  | { state: 'running'; percent: number }
  | { state: 'done' }
  | { state: 'cancelled' }
  | { state: 'failed'; error: unknown }

function asSpeechModel(data: unknown): SpeechModelProgress | undefined {
  if (typeof data !== 'object' || data === null) {
    return undefined
  }
  const { state, percent, error } = data as Record<string, unknown>
  switch (state) {
    case 'running':
      return { state, percent: typeof percent === 'number' && Number.isFinite(percent) ? percent : 0 }
    case 'done':
    case 'cancelled':
      return { state }
    case 'failed':
      return { state, error }
    default:
      return undefined
  }
}

/** Calls `listener` at each step of the download. */
export function onSpeechModel(listener: (progress: SpeechModelProgress) => void): () => void {
  return Events.On('speech:model', (event) => {
    const progress = asSpeechModel(event.data)
    if (progress !== undefined) {
      listener(progress)
    }
  })
}
