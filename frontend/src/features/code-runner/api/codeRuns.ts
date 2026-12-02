import { Events } from '@wailsio/runtime'
import type { CodeResultView, CodeRunView } from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/models'
import * as CodeRunService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/coderunservice'

export type { CodeResultView, CodeRunView }

/** The runs waiting for the engine, and the runs to stop. */
export async function codeQueue(): Promise<{ runs: CodeRunView[]; stops: string[] }> {
  const queue = await CodeRunService.Queue()
  return { runs: queue.runs ?? [], stops: queue.stops ?? [] }
}

/** Takes a run for the engine; rejects when another took it. */
export async function takeCodeRun(id: string): Promise<void> {
  await CodeRunService.Start(id)
}

export async function completeCodeRun(id: string, result: CodeResultView): Promise<void> {
  await CodeRunService.Complete(id, result)
}

/** Tells the core a stopped run's interpreter is destroyed. */
export async function confirmCodeRunStopped(id: string): Promise<void> {
  await CodeRunService.Stopped(id)
}

export function onCodeRunsChanged(listener: () => void): () => void {
  return Events.On('coderuns:changed', listener)
}
