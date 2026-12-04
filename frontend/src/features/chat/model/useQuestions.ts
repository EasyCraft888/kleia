import { useEffect, useState } from 'react'
import { onQuestionsChanged, pendingQuestions, type QuestionView } from '../api/questions'
import { logger } from '@/shared/logging'

/** One list for "no question", so an unchanged thread is not new content (F1-10). */
const NONE: readonly QuestionView[] = []

/** A question does not change once asked: the same ids are the same list. */
function sameQuestions(previous: readonly QuestionView[], next: readonly QuestionView[]): boolean {
  return previous.length === next.length && previous.every((question, index) => question.id === next[index]?.id)
}

/**
 * Pending questions of the agent in a conversation, kept up to date. The
 * list keeps its identity while its questions stay the same.
 */
export function useQuestions(conversationId: string | undefined): readonly QuestionView[] {
  const [questions, setQuestions] = useState<readonly QuestionView[]>(NONE)
  useEffect(() => {
    if (conversationId === undefined) {
      return
    }
    let active = true
    const reload = () => {
      pendingQuestions(conversationId)
        .then((list) => {
          if (active) {
            setQuestions((previous) => (sameQuestions(previous, list) ? previous : list))
          }
        })
        .catch((error: unknown) => {
          logger.error('questions:', error)
        })
    }
    reload()
    const off = onQuestionsChanged(reload)
    return () => {
      active = false
      off()
      setQuestions(NONE)
    }
  }, [conversationId])
  return conversationId === undefined ? NONE : questions
}
