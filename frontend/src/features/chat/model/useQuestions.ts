import { useEffect, useState } from 'react'
import { onQuestionsChanged, pendingQuestions, type QuestionView } from '../api/questions'
import { logger } from '@/shared/logging'

/** Pending questions of the agent in a conversation, kept up to date. */
export function useQuestions(conversationId: string | undefined): readonly QuestionView[] {
  const [questions, setQuestions] = useState<readonly QuestionView[]>([])
  useEffect(() => {
    if (conversationId === undefined) {
      return
    }
    let active = true
    const reload = () => {
      pendingQuestions(conversationId)
        .then((list) => {
          if (active) {
            setQuestions(list)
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
      setQuestions([])
    }
  }, [conversationId])
  return conversationId === undefined ? [] : questions
}
