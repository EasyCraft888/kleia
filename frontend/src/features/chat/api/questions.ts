import { Events } from '@wailsio/runtime'
import type { QuestionView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as QuestionService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/questionservice'

export type { QuestionView }

export async function pendingQuestions(conversation: string): Promise<QuestionView[]> {
  return (await QuestionService.Pending(conversation)) ?? []
}

export async function answerQuestion(id: string, action: 'accept' | 'decline', content?: unknown): Promise<void> {
  await QuestionService.Answer(id, action, content ?? null)
}

export function onQuestionsChanged(listener: () => void): () => void {
  return Events.On('questions:changed', listener)
}
