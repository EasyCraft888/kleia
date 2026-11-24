import type { FieldTemplateProps, ObjectFieldTemplateProps } from '@rjsf/utils'
import { useTranslation } from '@/shared/i18n'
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

/** One row per field: label and type on the left, control on the right. */
export function FieldTemplate(props: FieldTemplateProps) {
  const { t } = useTranslation()
  const tr = t as unknown as (key: string, params?: Record<string, string>) => string
  if (props.hidden) {
    return <div className="hidden">{props.children}</div>
  }
  // The root object and sections render their own frame.
  if (props.schema.type === 'object') {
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
  const name = String(props.fieldPathId.path.at(-1) ?? '')
  return (
    <fieldset className="mt-3 rounded-md border px-4 pt-1">
      <legend className="px-1 text-[13px] font-semibold">{context?.label(name, props.title) ?? props.title}</legend>
      {content}
    </fieldset>
  )
}

/** No error list on top: each field shows its errors. */
export function ErrorListTemplate() {
  return null
}
