import { Sparkles, Trash2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/shared/ui/dialog'
import { Switch } from '@/shared/ui/switch'
import type { Skill } from '../api/skills'
import { useSkills } from '../model/useSkills'

export interface SkillsSectionProps {
  /** Actions shown above the list and in the empty state (create, import). */
  actions?: ReactNode
  /** Extra controls of one skill (edit…), shown in its card. */
  renderSkillActions?: (skill: Skill) => ReactNode
}

function formatDay(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(date)
}

/**
 * The user's skills (Settings › Skills): name, description and origin of
 * each, an enable switch and a delete action after a confirmation.
 */
export function SkillsSection({ actions, renderSkillActions }: SkillsSectionProps) {
  const { t } = useTranslation()
  const { skills, error, setEnabled, remove } = useSkills()
  const [pending, setPending] = useState<Skill | undefined>(undefined)

  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground">{t('skills.hint')}</p>
      {error !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={error} />
        </p>
      )}
      {skills?.length === 0 && (
        <div className="flex flex-col items-start gap-2 rounded-md border border-dashed p-5">
          <Sparkles aria-hidden className="size-5 text-muted-foreground" />
          <p className="font-semibold">{t('skills.empty.title')}</p>
          <p className="text-muted-foreground">{t('skills.empty.body')}</p>
          {actions !== undefined && <div className="flex gap-2">{actions}</div>}
        </div>
      )}
      {skills !== undefined && skills.length > 0 && (
        <>
          {actions !== undefined && <div className="flex gap-2">{actions}</div>}
          <ul className="flex flex-col gap-3">
            {skills.map((s) => (
              <li key={s.name}>
                <SkillCard
                  skill={s}
                  onEnabled={(enabled) => {
                    setEnabled(s.name, enabled)
                  }}
                  onDelete={() => {
                    setPending(s)
                  }}
                >
                  {renderSkillActions?.(s)}
                </SkillCard>
              </li>
            ))}
          </ul>
        </>
      )}
      <Dialog
        open={pending !== undefined}
        onOpenChange={(open) => {
          if (!open) {
            setPending(undefined)
          }
        }}
      >
        <DialogContent className="gap-3 p-5">
          <DialogTitle>{t('skills.confirm.title')}</DialogTitle>
          <DialogDescription className="break-words text-foreground">{pending?.name}</DialogDescription>
          <p className="text-[12px] text-muted-foreground">{t('skills.confirm.permanent')}</p>
          <DialogFooter>
            <Button
              onClick={() => {
                setPending(undefined)
              }}
            >
              {t('skills.confirm.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (pending !== undefined) {
                  remove(pending.name)
                }
                setPending(undefined)
              }}
            >
              {t('skills.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function SkillCard({
  skill,
  onEnabled,
  onDelete,
  children,
}: {
  skill: Skill
  onEnabled: (enabled: boolean) => void
  onDelete: () => void
  children?: ReactNode
}) {
  const { t, i18n } = useTranslation()
  let origin = t('skills.origin.created')
  if (skill.origin === 'imported') {
    if (skill.source !== '' && skill.importedAt !== undefined) {
      origin = t('skills.origin.importedFrom', {
        source: skill.source,
        date: formatDay(skill.importedAt, i18n.language),
      })
    } else {
      origin = t('skills.origin.imported')
    }
  }
  return (
    <Card aria-label={skill.name}>
      <CardHeader>
        <CardTitle>{skill.name}</CardTitle>
        {skill.version !== '' && <Badge variant="outline">{skill.version}</Badge>}
        <Badge variant={skill.origin === 'imported' ? 'accent' : 'default'}>{origin}</Badge>
        <Switch
          className="ml-auto"
          aria-label={t('skills.enable', { name: skill.name })}
          checked={skill.enabled}
          onCheckedChange={onEnabled}
        />
        {children}
        <Button variant="ghost" size="icon-sm" aria-label={t('skills.deleteOne', { name: skill.name })} onClick={onDelete}>
          <Trash2 aria-hidden className="size-3.5" />
        </Button>
      </CardHeader>
      <CardContent>
        <p className="break-words">{skill.description}</p>
        {skill.allowedTools.length > 0 && (
          <p className="text-[12px] text-muted-foreground">
            {t('skills.allowedTools', { tools: skill.allowedTools.join(', ') })}
          </p>
        )}
      </CardContent>
    </Card>
  )
}
