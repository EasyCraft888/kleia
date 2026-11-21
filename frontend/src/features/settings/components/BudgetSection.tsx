import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Label } from '@/shared/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select'
import type { BudgetView } from '../api/settings'

const CURRENCIES = ['EUR', 'USD', 'GBP', 'CHF', 'CAD'] as const

export interface BudgetSectionProps {
  budget: BudgetView
  onSave: (b: BudgetView) => Promise<boolean>
}

/** Monthly budget: 0 removes it. */
export function BudgetSection({ budget, onSave }: BudgetSectionProps) {
  const { t } = useTranslation()
  const [limit, setLimit] = useState(budget.monthlyLimit === 0 ? '' : String(budget.monthlyLimit))
  const [currency, setCurrency] = useState(budget.currency)
  return (
    <form
      className="flex max-w-md flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault()
        void onSave({ monthlyLimit: limit.trim() === '' ? 0 : Number(limit), currency })
      }}
    >
      <p className="text-muted-foreground">{t('settings.budget.description')}</p>
      <div className="flex items-end gap-3">
        <div className="flex flex-1 flex-col gap-1.5">
          <Label htmlFor="settings-budget">{t('settings.budget.limit')}</Label>
          <Input
            id="settings-budget"
            type="number"
            min={0}
            step="0.01"
            placeholder={t('settings.budget.none')}
            value={limit}
            onChange={(e) => {
              setLimit(e.target.value)
            }}
          />
        </div>
        <div className="flex w-28 flex-col gap-1.5">
          <Label htmlFor="settings-currency">{t('settings.budget.currency')}</Label>
          <Select value={currency} onValueChange={setCurrency}>
            <SelectTrigger id="settings-currency">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {CURRENCIES.map((c) => (
                <SelectItem key={c} value={c}>
                  {c}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      <Button type="submit" variant="primary" className="self-start">
        {t('settings.budget.save')}
      </Button>
    </form>
  )
}
