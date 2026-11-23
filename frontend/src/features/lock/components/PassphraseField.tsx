import { useId } from 'react'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'

export interface PassphraseFieldProps {
  label: string
  value: string
  onChange: (value: string) => void
  /** "current-password" for a passphrase to check, "new-password" otherwise. */
  autoComplete: 'current-password' | 'new-password'
  autoFocus?: boolean
}

/** A labelled passphrase entry. */
export function PassphraseField({ label, value, onChange, autoComplete, autoFocus = false }: PassphraseFieldProps) {
  const id = useId()
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="password"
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
