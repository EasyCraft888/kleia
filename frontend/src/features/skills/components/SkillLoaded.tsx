import { Sparkles } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from '@/shared/i18n'

/** The data of a skills.load result (skills.Data). */
export interface SkillLoadData {
  name: string
  resource?: string
  origin: 'created' | 'imported'
}

/** Reads the data of a skills.load result; null when it is not one. */
export function parseSkillLoad(data: unknown): SkillLoadData | null {
  if (typeof data !== 'object' || data === null) {
    return null
  }
  const d = data as Record<string, unknown>
  if (typeof d['name'] !== 'string' || (d['origin'] !== 'created' && d['origin'] !== 'imported')) {
    return null
  }
  const out: SkillLoadData = { name: d['name'], origin: d['origin'] }
  if (typeof d['resource'] === 'string' && d['resource'] !== '') {
    out.resource = d['resource']
  }
  return out
}

/** Which skill a load used, in the thread (E18-8). */
export function SkillLoaded({ data }: { data: SkillLoadData }) {
  const { t } = useTranslation()
  return (
    <p className="flex items-center gap-1.5 text-[13px]">
      <Sparkles aria-hidden className="size-3.5 text-primary" />
      {data.resource === undefined
        ? t('skills.loaded.skill', { name: data.name })
        : t('skills.loaded.resource', { name: data.name, path: data.resource })}
      {data.origin === 'imported' && <span className="text-muted-foreground">{t('skills.loaded.imported')}</span>}
    </p>
  )
}

/** The result view of skills.load, for the chat (registered by app/). */
export function skillResultViews(): Record<string, (data: unknown) => ReactNode> {
  return {
    'skills.load': (data) => {
      const parsed = parseSkillLoad(data)
      return parsed === null ? null : <SkillLoaded data={parsed} />
    },
  }
}
