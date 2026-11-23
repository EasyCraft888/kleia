import { useId } from 'react'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'

export interface CodeFieldProps {
  label: string
  value: string
  onChange: (value: string) => void
  /** "one-time-code" for a TOTP code; "off" for a recovery code. */
  autoComplete: 'one-time-code' | 'off'
  autoFocus?: boolean
}

/** A labelled entry for a code of the second factor. */
export function CodeField({ label, value, onChange, autoComplete, autoFocus = false }: CodeFieldProps) {
  const id = useId()
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="text"
        className="font-mono"
        spellCheck={false}
        inputMode={autoComplete === 'one-time-code' ? 'numeric' : 'text'}
        autoComplete={autoComplete}
        autoFocus={autoFocus}
        value={value}
        onChange={(event) => {
          onChange(event.target.value)
        }}
      />
    </div>
  )
}
