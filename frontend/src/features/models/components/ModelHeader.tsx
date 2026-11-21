import { useModel } from '../model/useModel'
import { ModelSelector } from './ModelSelector'
import { UsageIndicator } from './UsageIndicator'

export interface ModelHeaderProps {
  conversationId: string | undefined
  /** Creates a conversation when a model is chosen before any message. */
  createConversation: () => Promise<string>
}

/** Model selector and usage of the conversation header (E7-5). */
export function ModelHeader({ conversationId, createConversation }: ModelHeaderProps) {
  const { models, current, usage, choose } = useModel(conversationId, createConversation)
  return (
    <>
      <ModelSelector models={models} current={current} onChoose={choose} />
      <div className="ml-auto">{usage !== undefined && <UsageIndicator usage={usage} />}</div>
    </>
  )
}
