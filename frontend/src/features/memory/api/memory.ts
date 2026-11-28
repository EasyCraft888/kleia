import * as MemoryService from '@/bindings/github.com/easycraft/kleia/internal/adapters/wails/memoryservice'

/** A memory Kleia saved (wails.MemoryView). */
export interface Memory {
  id: string
  text: string
  createdAt: Date
  /** The project the memory is attached to, "" for none. */
  project: string
}

/** Every memory, the most recent first. */
export async function listMemories(): Promise<Memory[]> {
  return ((await MemoryService.List()) ?? []).map((m) => ({
    id: m.id,
    text: m.text,
    createdAt: new Date(m.createdAt),
    project: m.project,
  }))
}

/** Deletes a memory for good. */
export async function deleteMemory(id: string): Promise<void> {
  await MemoryService.Delete(id)
}
