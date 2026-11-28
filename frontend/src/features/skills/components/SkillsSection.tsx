import { FolderInput, Pencil, Plus, Sparkles, Trash2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ErrorMessage } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/shared/ui/dialog'
import { Switch } from '@/shared/ui/switch'
import { discardImport, importSkill, reviewImport, type Skill, type SkillImport } from '../api/skills'
import { useSkills } from '../model/useSkills'
import { ImportReview } from './ImportReview'
import { SkillEditor } from './SkillEditor'

export interface SkillsSectionProps {
  /** More actions next to "Create a skill" and "Import a skill". */
  actions?: ReactNode
}

function formatDay(date: Date, locale: string): string {
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(date)
}

/**
 * The user's skills (Settings › Skills): name, description and origin of
 * each, an enable switch, an editor, and a delete action after a
 * confirmation.
 */
export function SkillsSection({ actions }: SkillsSectionProps) {
  const { t } = useTranslation()
  const { skills, error, setEnabled, remove, reload } = useSkills()
  const [pending, setPending] = useState<Skill | undefined>(undefined)
  // The skill in the editor: undefined when closed, '' for a new one.
  const [editing, setEditing] = useState<string | undefined>(undefined)
  const [review, setReview] = useState<SkillImport | undefined>(undefined)
  const [importError, setImportError] = useState<unknown>(undefined)

  const startImport = () => {
    setImportError(undefined)
    reviewImport()
      .then((r) => {
        if (r.token !== '') {
          setReview(r)
        }
      })
      .catch(setImportError)
  }
  const confirmImport = (token: string) => {
    setReview(undefined)
    importSkill(token).catch(setImportError).finally(reload)
  }
  const cancelImport = (token: string) => {
    setReview(undefined)
    void discardImport(token).catch(() => undefined)
  }

  const toolbar = (
    <div className="flex gap-2">
      <Button
        size="sm"
        variant="primary"
        onClick={() => {
          setEditing('')
        }}
      >
        <Plus aria-hidden className="size-3.5" />
        {t('skills.create')}
      </Button>
      <Button size="sm" variant="secondary" onClick={startImport}>
        <FolderInput aria-hidden className="size-3.5" />
        {t('skills.importOne')}
      </Button>
      {actions}
    </div>
  )

  return (
    <div className="flex flex-col gap-3">
      <p className="text-muted-foreground">{t('skills.hint')}</p>
      {(importError ?? error) !== undefined && (
        <p className="text-primary">
          <ErrorMessage error={importError ?? error} />
        </p>
      )}
      {skills?.length === 0 && (
        <div className="flex flex-col items-start gap-2 rounded-md border border-dashed p-5">
          <Sparkles aria-hidden className="size-5 text-muted-foreground" />
          <p className="font-semibold">{t('skills.empty.title')}</p>
          <p className="text-muted-foreground">{t('skills.empty.body')}</p>
          {toolbar}
        </div>
      )}
      {skills !== undefined && skills.length > 0 && (
        <>
          {toolbar}
          <ul className="flex flex-col gap-3">
            {skills.map((s) => (
              <li key={s.name}>
                <SkillCard
                  skill={s}
                  onEnabled={(enabled) => {
                    setEnabled(s.name, enabled)
                  }}
                  onEdit={() => {
                    setEditing(s.name)
                  }}
                  onDelete={() => {
                    setPending(s)
                  }}
                />
              </li>
            ))}
          </ul>
        </>
      )}
      {review !== undefined && (
        <ImportReview
          review={review}
          onImport={() => {
            confirmImport(review.token)
          }}
          onCancel={() => {
            cancelImport(review.token)
          }}
        />
      )}
      {editing !== undefined && (
        <SkillEditor
          original={editing === '' ? undefined : editing}
          onSaved={() => {
            setEditing(undefined)
            reload()
          }}
          onCancel={() => {
            setEditing(undefined)
          }}
        />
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
  onEdit,
  onDelete,
}: {
  skill: Skill
  onEnabled: (enabled: boolean) => void
  onEdit: () => void
  onDelete: () => void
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
        <Button variant="ghost" size="icon-sm" aria-label={t('skills.editOne', { name: skill.name })} onClick={onEdit}>
          <Pencil aria-hidden className="size-3.5" />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('skills.deleteOne', { name: skill.name })}
          onClick={onDelete}
        >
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
