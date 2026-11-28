import { FileText, Plus, X } from 'lucide-react'
import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { ErrorMessage, toAppError } from '@/shared/errors'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogTitle } from '@/shared/ui/dialog'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Textarea } from '@/shared/ui/textarea'
import { getSkill, saveSkill, type SkillFile } from '../api/skills'

/** The resource types a skill accepts (ADR 0017). */
const ACCEPT = '.md,.txt,.json,.yaml,.yml,.csv,.tsv'

type Field = 'name' | 'description' | 'instructions' | 'files' | 'form'

/** The field a refusal of the store is about, from its code and parameters. */
export function fieldOf(error: unknown): Field {
  const { code, params } = toAppError(error)
  switch (code) {
    case 'skills.invalid_name':
    case 'skills.duplicate':
      return 'name'
    case 'skills.invalid_manifest': {
      const field = params['field']
      return field === 'name' || field === 'description' || field === 'instructions' ? field : 'form'
    }
    case 'skills.too_large':
      return params['limit'] === 'instructions' ? 'instructions' : 'files'
    case 'skills.invalid_file':
      return 'files'
    default:
      return 'form'
  }
}

export interface SkillEditorProps {
  /** The skill to edit; undefined creates one. */
  original: string | undefined
  onSaved: () => void
  onCancel: () => void
}

/** The form that creates or edits a skill, in a dialog. */
export function SkillEditor({ original, onSaved, onCancel }: SkillEditorProps) {
  const { t } = useTranslation()
  const ids = useId()
  const picker = useRef<HTMLInputElement>(null)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [version, setVersion] = useState('')
  const [instructions, setInstructions] = useState('')
  const [files, setFiles] = useState<SkillFile[]>([])
  const [error, setError] = useState<unknown>(undefined)
  const [loading, setLoading] = useState(original !== undefined)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (original === undefined) {
      return
    }
    getSkill(original)
      .then((c) => {
        setName(c.skill.name)
        setDescription(c.skill.description)
        setVersion(c.skill.version)
        setInstructions(c.instructions)
        setFiles(c.files)
      })
      .catch(setError)
      .finally(() => {
        setLoading(false)
      })
  }, [original])

  const at = error === undefined ? undefined : fieldOf(error)
  const errorFor = (field: Field): ReactNode =>
    at === field ? (
      <p className="text-[12px] text-primary">
        <ErrorMessage error={error} />
      </p>
    ) : null

  const addFiles = async (list: FileList | null) => {
    const added: SkillFile[] = []
    for (const f of Array.from(list ?? [])) {
      added.push({ path: f.name, content: await f.text() })
    }
    setFiles((current) => [...current.filter((c) => !added.some((a) => a.path === c.path)), ...added])
  }

  const save = () => {
    setSaving(true)
    saveSkill(original ?? '', { name, description, version, instructions, files })
      .then(() => {
        onSaved()
      })
      .catch((err: unknown) => {
        setError(err)
      })
      .finally(() => {
        setSaving(false)
      })
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) {
          onCancel()
        }
      }}
    >
      <DialogContent className="max-h-[90vh] gap-3 overflow-y-auto p-5 sm:max-w-2xl">
        <DialogTitle>
          {original === undefined ? t('skills.editor.createTitle') : t('skills.editor.editTitle')}
        </DialogTitle>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${ids}-name`}>{t('skills.editor.name')}</Label>
          <Input
            id={`${ids}-name`}
            value={name}
            disabled={loading}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
          <p className="text-[12px] text-muted-foreground">{t('skills.editor.nameHint')}</p>
          {errorFor('name')}
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${ids}-description`}>{t('skills.editor.description')}</Label>
          <Input
            id={`${ids}-description`}
            value={description}
            disabled={loading}
            onChange={(e) => {
              setDescription(e.target.value)
            }}
          />
          <p className="text-[12px] text-muted-foreground">{t('skills.editor.descriptionHint')}</p>
          {errorFor('description')}
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${ids}-version`}>{t('skills.editor.version')}</Label>
          <Input
            id={`${ids}-version`}
            value={version}
            disabled={loading}
            onChange={(e) => {
              setVersion(e.target.value)
            }}
          />
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${ids}-instructions`}>{t('skills.editor.instructions')}</Label>
          <Textarea
            id={`${ids}-instructions`}
            className="min-h-40 rounded-md border font-mono text-[13px]"
            value={instructions}
            disabled={loading}
            onChange={(e) => {
              setInstructions(e.target.value)
            }}
          />
          {errorFor('instructions')}
        </div>
        <div className="flex flex-col gap-1">
          <span className="text-[13px] font-medium">{t('skills.editor.files')}</span>
          {files.length === 0 && <p className="text-[12px] text-muted-foreground">{t('skills.editor.noFiles')}</p>}
          <ul className="flex flex-col gap-1">
            {files.map((f) => (
              <li key={f.path} className="flex items-center gap-2">
                <FileText aria-hidden className="size-3.5 text-muted-foreground" />
                <code className="truncate font-mono text-[12px]">{f.path}</code>
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('skills.editor.removeFile', { path: f.path })}
                  onClick={() => {
                    setFiles((current) => current.filter((c) => c.path !== f.path))
                  }}
                >
                  <X aria-hidden className="size-3.5" />
                </Button>
              </li>
            ))}
          </ul>
          <input
            ref={picker}
            type="file"
            multiple
            accept={ACCEPT}
            className="hidden"
            data-testid="skill-files"
            onChange={(e) => {
              void addFiles(e.target.files)
              e.target.value = ''
            }}
          />
          <div>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                picker.current?.click()
              }}
            >
              <Plus aria-hidden className="size-3.5" />
              {t('skills.editor.addFiles')}
            </Button>
          </div>
          {errorFor('files')}
        </div>
        {errorFor('form')}
        <DialogFooter>
          <Button onClick={onCancel}>{t('skills.editor.cancel')}</Button>
          <Button variant="primary" disabled={loading || saving} onClick={save}>
            {t('skills.editor.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
