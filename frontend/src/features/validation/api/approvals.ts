import { Events } from '@wailsio/runtime'
import * as ApprovalService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/approvalservice'
import type {
  PendingApproval,
  PermissionAskEvent,
} from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'

export type { PendingApproval, PermissionAskEvent }

export interface Answer {
  verdict: 'approved' | 'rejected'
  scope?: 'once' | 'session' | 'conversation' | 'project' | 'defaults'
  /** "Yes, always, even in contaminated conversations", saved where scope says (ADR 0079). */
  evenContaminated?: boolean
  note?: string
  editedArgs?: unknown
}

export async function pendingApprovals(): Promise<PendingApproval[]> {
  return (await ApprovalService.Pending()) ?? []
}

export async function respond(id: string, answer: Answer): Promise<void> {
  await ApprovalService.Respond(id, {
    verdict: answer.verdict,
    scope: answer.scope ?? 'once',
    evenContaminated: answer.evenContaminated === true,
    note: answer.note ?? '',
    editedArgs: answer.editedArgs,
  })
}

export type ApprovalEvent =
  | { kind: 'requested'; approval: PendingApproval }
  | { kind: 'explained'; id: string; summary: string }
  | { kind: 'resolved'; id: string }

/** Validation requests and answers, from the agent stream. */
export function onApprovalEvent(listener: (event: ApprovalEvent) => void): () => void {
  return Events.On('agent:event', ({ data }) => {
    if (data.kind === 'approval_requested' && data.approval != null) {
      listener({
        kind: 'requested',
        approval: { ...data.approval, conversation: data.conversation, requestedAt: new Date().toISOString() },
      })
    } else if (data.kind === 'approval_explained' && data.approval != null) {
      listener({ kind: 'explained', id: data.approval.id, summary: data.approval.summary ?? '' })
    } else if (data.kind === 'approval_resolved' && data.approval != null) {
      listener({ kind: 'resolved', id: data.approval.id })
    }
  })
}
