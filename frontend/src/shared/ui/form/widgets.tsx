import type { WidgetProps } from '@rjsf/utils'
import { X } from 'lucide-react'
import { useState, type KeyboardEvent } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '../badge'
import { Button } from '../button'
import { Checkbox } from '../checkbox'
import { Input } from '../input'
import { Label } from '../label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../select'
import { Switch } from '../switch'
import { Textarea } from '../textarea'
import type { SchemaFormContext } from './context'

function invalid(props: WidgetProps): boolean {
  return (props.rawErrors ?? []).length > 0
}

/**
 * The ids that describe a control, in reading order: the schema description
 * (rendered by the field template, or by the switch), the locale help when
 * the field has one, then the errors.
 */
function described(props: WidgetProps): string {
  const context = props.registry.formContext as SchemaFormContext | undefined
  const ids: string[] = []
  if (typeof props.schema.description === 'string') {
    ids.push(`${props.id}__description`)
  }
  if (context?.help?.(props.name) !== undefined) {
    ids.push(`${props.id}__help`)
  }
  ids.push(`${props.id}__error`)
  return ids.join(' ')
}

/** Text, email, URL and date fields. */
export function TextWidget(props: WidgetProps) {
  const schema = props.schema
  const type =
    schema.format === 'email'
      ? 'email'
      : schema.format === 'uri'
        ? 'url'
        : schema.format === 'date'
          ? 'date'
          : schema.format === 'date-time'
            ? 'datetime-local'
            : 'text'
  const value = typeof props.value === 'string' ? props.value : ''
  const placeholder = typeof props.placeholder === 'string' ? props.placeholder : ''
  return (
    <Input
      id={props.id}
      type={type}
      value={value}
      placeholder={placeholder}
      disabled={props.disabled === true || props.readonly === true}
      aria-invalid={invalid(props)}
      aria-describedby={described(props)}
      onChange={(e) => {
        props.onChange(e.target.value === '' ? undefined : e.target.value)
      }}
      onBlur={() => {
        props.onBlur(props.id, value)
      }}
    />
  )
}

/** Long free text (uiSchema widget "TextareaWidget"). */
export function TextareaWidget(props: WidgetProps) {
  const value = typeof props.value === 'string' ? props.value : ''
  const placeholder = typeof props.placeholder === 'string' ? props.placeholder : ''
  return (
    <Textarea
      id={props.id}
      rows={3}
      className="min-h-20 rounded-md border border-input bg-background px-2.5 py-2 text-[13px] aria-invalid:border-primary"
      value={value}
      placeholder={placeholder}
      disabled={props.disabled === true || props.readonly === true}
      aria-invalid={invalid(props)}
      aria-describedby={described(props)}
      onChange={(e) => {
        props.onChange(e.target.value === '' ? undefined : e.target.value)
      }}
      onBlur={() => {
        props.onBlur(props.id, value)
      }}
    />
  )
}

/** Choice among the enum values, all shown at once (uiSchema widget "RadioWidget"). */
export function RadioWidget(props: WidgetProps) {
  const context = props.registry.formContext as SchemaFormContext | undefined
  const choices: unknown[] = Array.isArray(props.schema.enum) ? props.schema.enum : []
  const disabled = props.disabled === true || props.readonly === true
  return (
    <div
      id={props.id}
      role="radiogroup"
      aria-labelledby={`${props.id}__label`}
      aria-invalid={invalid(props)}
      aria-describedby={described(props)}
      className="flex flex-col gap-1.5"
    >
      {choices.map((choice, i) => {
        const id = `${props.id}-${String(i)}`
        return (
          <div key={id} className="flex items-center gap-2">
            <input
              id={id}
              type="radio"
              name={props.id}
              className="size-4 cursor-pointer accent-primary"
              checked={props.value === choice}
              disabled={disabled}
              onChange={() => {
                props.onChange(choice)
              }}
            />
            <Label htmlFor={id} className="font-normal">
              {context?.option?.(props.name, String(choice), String(choice)) ?? String(choice)}
            </Label>
          </div>
        )
      })}
    </div>
  )
}

/** Number with an optional unit (uiSchema option "unit"). */
export function NumberWidget(props: WidgetProps) {
  const unit = typeof props.options['unit'] === 'string' ? props.options['unit'] : undefined
  const value = typeof props.value === 'number' ? String(props.value) : ''
  const placeholder = typeof props.placeholder === 'string' ? props.placeholder : ''
  return (
    <div className="flex items-center gap-2">
      <Input
        id={props.id}
        type="number"
        className="w-32"
        value={value}
        placeholder={placeholder}
        step={props.schema.type === 'integer' ? 1 : 'any'}
        disabled={props.disabled === true || props.readonly === true}
        aria-invalid={invalid(props)}
        aria-describedby={described(props)}
        onChange={(e) => {
          props.onChange(e.target.value === '' ? undefined : Number(e.target.value))
        }}
      />
      {unit !== undefined && <span className="text-muted-foreground">{unit}</span>}
    </div>
  )
}

/** Boolean: a switch with the field description next to it. */
export function SwitchWidget(props: WidgetProps) {
  return (
    <div className="flex items-center gap-2.5">
      <Switch
        id={props.id}
        checked={props.value === true}
        disabled={props.disabled === true || props.readonly === true}
        aria-describedby={described(props)}
        onCheckedChange={(checked) => {
          props.onChange(checked)
        }}
      />
      {typeof props.schema.description === 'string' && (
        <span id={`${props.id}__description`} className="text-[12px] text-muted-foreground">
          {props.schema.description}
        </span>
      )}
    </div>
  )
}

/** Choice among the enum values. */
export function SelectWidget(props: WidgetProps) {
  const context = props.registry.formContext as SchemaFormContext | undefined
  const options = ((props.options.enumOptions ?? []) as { label: string; value: unknown }[]).map((o) => ({
    ...o,
    label: context?.option?.(props.name, String(o.value), o.label) ?? o.label,
  }))
  const index = options.findIndex((o) => o.value === props.value)
  return (
    <Select
      value={index < 0 ? '' : String(index)}
      disabled={props.disabled === true || props.readonly === true}
      onValueChange={(i) => {
        props.onChange(options[Number(i)]?.value)
      }}
    >
      <SelectTrigger id={props.id} className="w-56" aria-invalid={invalid(props)} aria-describedby={described(props)}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {options.map((o, i) => (
          <SelectItem key={i} value={String(i)}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

/** Secret ("format": "password"): masked, stored in the keychain. */
export function SecretWidget(props: WidgetProps) {
  const { t } = useTranslation()
  const context = props.registry.formContext as SchemaFormContext | undefined
  const path = `/${props.id
    .replace(/^root_/, '')
    .split('_')
    .join('/')}`
  const stored = context?.secrets[path] === true
  const [replacing, setReplacing] = useState(false)
  if (stored && !replacing) {
    return (
      <div className="flex items-center gap-2">
        <code className="font-mono text-[12px]">••••••••</code>
        <span className="text-[12px] text-muted-foreground">{t('form.secretStored')}</span>
        <Button
          size="sm"
          onClick={() => {
            setReplacing(true)
          }}
        >
          {t('form.replace')}
        </Button>
      </div>
    )
  }
  return (
    <Input
      id={props.id}
      type="password"
      autoComplete="off"
      value={typeof props.value === 'string' ? props.value : ''}
      disabled={props.disabled === true || props.readonly === true}
      aria-invalid={invalid(props)}
      aria-describedby={described(props)}
      onChange={(e) => {
        props.onChange(e.target.value === '' ? undefined : e.target.value)
      }}
    />
  )
}

/** Array of primitives: tags with "Add…". */
export function TagsWidget(props: WidgetProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState('')
  const values = Array.isArray(props.value) ? (props.value as unknown[]).map(String) : []
  const itemType =
    typeof props.schema.items === 'object' && !Array.isArray(props.schema.items) ? props.schema.items.type : 'string'
  const add = () => {
    const v = draft.trim()
    if (v === '') {
      return
    }
    props.onChange([...values, itemType === 'number' || itemType === 'integer' ? Number(v) : v])
    setDraft('')
  }
  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') {
      event.preventDefault()
      add()
    }
  }
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {values.map((v, i) => (
        <Badge key={`${v}-${String(i)}`} variant="outline" className="gap-1 font-mono">
          {v}
          <button
            type="button"
            aria-label={t('form.removeItem', { value: v })}
            className="cursor-pointer"
            onClick={() => {
              props.onChange(values.filter((_, j) => j !== i))
            }}
          >
            <X aria-hidden className="size-3" />
          </button>
        </Badge>
      ))}
      <Input
        id={props.id}
        className="h-7 w-40"
        placeholder={t('form.add')}
        value={draft}
        aria-describedby={described(props)}
        onChange={(e) => {
          setDraft(e.target.value)
        }}
        onKeyDown={onKeyDown}
        onBlur={add}
      />
    </div>
  )
}

/** Array of enum values: one checkbox per value (multi-select). */
export function CheckboxesWidget(props: WidgetProps) {
  const context = props.registry.formContext as SchemaFormContext | undefined
  const items = typeof props.schema.items === 'object' && !Array.isArray(props.schema.items) ? props.schema.items : {}
  const choices: unknown[] = Array.isArray(items.enum) ? items.enum : []
  const values: unknown[] = Array.isArray(props.value) ? (props.value as unknown[]) : []
  const disabled = props.disabled === true || props.readonly === true
  const toggle = (choice: unknown, checked: boolean) => {
    // Keep the order of the schema, whatever the order of the clicks.
    props.onChange(choices.filter((c) => (c === choice ? checked : values.includes(c))))
  }
  return (
    <div
      id={props.id}
      role="group"
      aria-labelledby={`${props.id}__label`}
      aria-invalid={invalid(props)}
      aria-describedby={described(props)}
      className="flex flex-col gap-1.5"
    >
      {choices.map((choice, i) => {
        const id = `${props.id}-${String(i)}`
        return (
          <div key={id} className="flex items-center gap-2">
            <Checkbox
              id={id}
              checked={values.includes(choice)}
              disabled={disabled}
              onCheckedChange={(checked) => {
                toggle(choice, checked === true)
              }}
            />
            <Label htmlFor={id} className="font-normal">
              {context?.option?.(props.name, String(choice), String(choice)) ?? String(choice)}
            </Label>
          </div>
        )
      })}
    </div>
  )
}

export const widgets = {
  TextWidget,
  EmailWidget: TextWidget,
  URLWidget: TextWidget,
  DateWidget: TextWidget,
  DateTimeWidget: TextWidget,
  UpDownWidget: NumberWidget,
  NumberWidget,
  CheckboxWidget: SwitchWidget,
  SelectWidget,
  PasswordWidget: SecretWidget,
  TagsWidget,
  CheckboxesWidget,
  TextareaWidget,
  RadioWidget,
}
