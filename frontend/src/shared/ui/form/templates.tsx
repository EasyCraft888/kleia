import type {
  ArrayFieldItemTemplateProps,
  ArrayFieldTemplateProps,
  FieldTemplateProps,
  ObjectFieldTemplateProps,
} from '@rjsf/utils'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '../button'
import { Label } from '../label'
import type { SchemaFormContext } from './context'

function typeKind(props: FieldTemplateProps): string {
  const s = props.schema
  if (s.format === 'password') {
    return 'secret'
  }
  if (s.enum !== undefined) {
    return 'choice'
  }
  if (s.type === 'array') {
    const items = typeof s.items === 'object' && !Array.isArray(s.items) ? s.items : {}
    return items.enum === undefined ? 'list' : 'choices'
  }
  return typeof s.type === 'string' && ['number', 'integer', 'boolean'].includes(s.type) ? s.type : 'text'
}

/** An array of objects: a repeated group of fields (ADR 0051). */
function isGroup(schema: FieldTemplateProps['schema']): boolean {
  const items = schema.items
  return schema.type === 'array' && typeof items === 'object' && !Array.isArray(items) && items.type === 'object'
}

/** One row per field: label and type on the left, control on the right. */
export function FieldTemplate(props: FieldTemplateProps) {
  const { t } = useTranslation()
  const tr = t as unknown as (key: string, params?: Record<string, string>) => string
  if (props.hidden) {
    return <div className="hidden">{props.children}</div>
  }
  // The root object, sections and repeated groups render their own frame.
  if (props.schema.type === 'object' || isGroup(props.schema)) {
    return <>{props.children}</>
  }
  const context = props.registry.formContext as SchemaFormContext | undefined
  const name = props.fieldPathId.path.at(-1)
  const label = context?.label(String(name ?? ''), props.label) ?? props.label
  const help = context?.help?.(String(name ?? ''))
  const unit: unknown = props.uiSchema?.['ui:options']?.['unit']
  const kind = tr(`form.type.${typeKind(props)}`)
  const hint =
    typeof unit === 'string'
      ? t('form.type.unit', { type: kind, unit })
      : props.required
        ? t('form.type.required', { type: kind })
        : kind
  const errors = props.rawErrors ?? []
  return (
    <div className="grid grid-cols-[220px_1fr] gap-x-6 gap-y-1 border-b py-3 last:border-b-0">
      <div className="flex flex-col">
        <Label id={`${props.id}__label`} htmlFor={props.id}>
          {label}
        </Label>
        <span className="text-[12px] text-muted-foreground">{hint}</span>
      </div>
      <div className="flex min-w-0 flex-col gap-1">
        {props.children}
        {props.schema.type !== 'boolean' && typeof props.schema.description === 'string' && (
          <span id={`${props.id}__description`} className="text-[12px] text-muted-foreground">
            {props.schema.description}
          </span>
        )}
        {help !== undefined && (
          <span id={`${props.id}__help`} className="text-[12px] text-muted-foreground">
            {help}
          </span>
        )}
        <div id={`${props.id}__error`}>
          {errors.map((e, i) => (
            <p key={i} role="alert" className="text-[12px] text-primary">
              {e}
            </p>
          ))}
        </div>
      </div>
    </div>
  )
}

/** Errors are shown by the field template. */
export function FieldErrorTemplate() {
  return null
}

/** The root object, and sections (one level of nesting). */
export function ObjectFieldTemplate(props: ObjectFieldTemplateProps) {
  const context = props.registry.formContext as SchemaFormContext | undefined
  const nested = props.fieldPathId.path.length > 0
  const content = <div className="flex flex-col">{props.properties.map((p) => p.content)}</div>
  if (!nested) {
    return content
  }
  const last = props.fieldPathId.path.at(-1)
  // An item of a repeated group: its frame is the item template's.
  if (typeof last === 'number') {
    return content
  }
  const name = last ?? ''
  return (
    <fieldset className="mt-3 rounded-md border px-4 pt-1">
      <legend className="px-1 text-[13px] font-semibold">{context?.label(name, props.title) ?? props.title}</legend>
      {content}
    </fieldset>
  )
}

/** A repeated group: its items, then "Add". */
export function ArrayFieldTemplate(props: ArrayFieldTemplateProps) {
  const { t } = useTranslation()
  const context = props.registry.formContext as SchemaFormContext | undefined
  const name = String(props.fieldPathId.path.at(-1) ?? '')
  const errors = props.rawErrors ?? []
  return (
    <fieldset id={props.fieldPathId.$id} className="mt-3 flex flex-col gap-2 rounded-md border px-4 pt-1 pb-3">
      <legend className="px-1 text-[13px] font-semibold">{context?.label(name, props.title) ?? props.title}</legend>
      {typeof props.schema.description === 'string' && (
        <span className="text-[12px] text-muted-foreground">{props.schema.description}</span>
      )}
      {props.items}
      {errors.map((e, i) => (
        <p key={i} role="alert" className="text-[12px] text-primary">
          {e}
        </p>
      ))}
      {props.canAdd === true && (
        <Button
          size="sm"
          className="self-start"
          disabled={props.disabled === true || props.readonly === true}
          onClick={props.onAddClick}
        >
          <Plus aria-hidden className="size-3.5" />
          {t('form.group.add')}
        </Button>
      )}
    </fieldset>
  )
}

/** One item of a repeated group, numbered, with "Remove". */
export function ArrayFieldItemTemplate(props: ArrayFieldItemTemplateProps) {
  const { t } = useTranslation()
  const n = String(props.index + 1)
  const label = t('form.group.item', { n })
  return (
    <section aria-label={label} className="rounded-md border px-3 pb-1">
      <div className="flex items-center justify-between pt-2">
        <span className="text-[12px] font-medium text-muted-foreground">{label}</span>
        {props.buttonsProps.hasRemove && (
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={t('form.group.remove', { n })}
            disabled={props.disabled === true || props.readonly === true}
            onClick={props.buttonsProps.onRemoveItem}
          >
            <Trash2 aria-hidden className="size-3.5" />
          </Button>
        )}
      </div>
      {props.children}
    </section>
  )
}

/** No error list on top: each field shows its errors. */
export function ErrorListTemplate() {
  return null
}
