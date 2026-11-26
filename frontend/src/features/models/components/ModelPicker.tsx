import { useModel } from '../model/useModel'
import { ModelSelector } from './ModelSelector'

export interface ModelPickerProps {
  conversationId: string | undefined
  /** Creates a conversation when a model is chosen before any message. */
  createConversation: () => Promise<string>
}

/** The model selector alone, without the usage (the conversation panel, E26-4). */
export function ModelPicker({ conversationId, createConversation }: ModelPickerProps) {
  const { models, current, choose } = useModel(conversationId, createConversation)
  return <ModelSelector models={models} current={current} onChoose={choose} />
}
