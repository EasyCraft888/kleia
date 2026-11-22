import { Plus } from 'lucide-react'
import { useState, type SyntheticEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import type { Draft } from '../api/tasks'
import type { Priority } from '../model/data'

const PRIORITIES: readonly Priority[] = ['low', 'normal', 'high']

export interface QuickAddProps {
  /** Adds the task; resolves to whether it was added (the field is then cleared). */
  onAdd: (draft: Draft) => Promise<boolean>
}

/** Quick add: a title, and optionally a due date and a priority. */
export function QuickAdd({ onAdd }: QuickAddProps) {
  const { t } = useTranslation()
  const [title, setTitle] = useState('')
  const [due, setDue] = useState('')
  const [priority, setPriority] = useState<Priority>('normal')
  const submit = (e: SyntheticEvent) => {
    e.preventDefault()
    if (title.trim() === '') {
      return
    }
    void onAdd({ title, due, priority }).then((added) => {
      if (added) {
        setTitle('')
        setDue('')
        setPriority('normal')
      }
    })
  }
  return (
    <form onSubmit={submit} className="flex flex-col gap-2 border-b px-3 py-2.5">
      <div className="flex gap-2">
        <Input
          aria-label={t('tasks.newTask')}
          placeholder={t('tasks.newTaskPlaceholder')}
          value={title}
          onChange={(e) => {
            setTitle(e.target.value)
          }}
        />
        <Button type="submit" variant="primary" size="icon" aria-label={t('tasks.add')} disabled={title.trim() === ''}>
          <Plus aria-hidden />
        </Button>
      </div>
      <div className="flex items-center gap-2">
        <Input
          type="date"
          aria-label={t('tasks.due')}
          className="w-auto"
          value={due}
          onChange={(e) => {
            setDue(e.target.value)
          }}
        />
        <ToggleGroup
          type="single"
          aria-label={t('tasks.priorityLabel')}
          value={priority}
          onValueChange={(v) => {
            const next = PRIORITIES.find((p) => p === v)
            if (next !== undefined) {
              setPriority(next)
            }
          }}
        >
          {PRIORITIES.map((p) => (
            <ToggleGroupItem key={p} value={p}>
              {t(`tasks.priority.${p}`)}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </div>
    </form>
  )
}
