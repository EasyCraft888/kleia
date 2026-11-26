import type {
  TranscriptionChoiceView,
  TranscriptionProviderView,
  TranscriptionView,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as TranscriptionService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/transcriptionservice'

export type { TranscriptionChoiceView, TranscriptionProviderView, TranscriptionView }

// A refusal rejects with an error code (settings.unknown_provider,
// settings.invalid with the field in error…).

/** The transcription section: the choice, the providers, the system ffmpeg. */
export async function getTranscription(): Promise<TranscriptionView> {
  return TranscriptionService.View()
}

/** Chooses who transcribes; an empty provider is none: transcription is not configured. */
export async function setTranscriptionProvider(choice: TranscriptionChoiceView): Promise<void> {
  return TranscriptionService.SetProvider(choice)
}

/** Sets the language of the speech, an ISO 639-1 code; empty detects it. */
export async function setTranscriptionLanguage(language: string): Promise<void> {
  return TranscriptionService.SetLanguage(language)
}
