import { Plus, ShieldAlert, Trash2 } from 'lucide-react'
import { Fragment, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { ConstraintsEditor, ConstraintsToggle, kindsOf, type Constraints } from '@/shared/permissions'
import { Button } from '@/shared/ui/button'
import { Input } from '@/shared/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/shared/ui/table'
import { ContaminatedGrants } from '@/shared/ui/contaminated-grants'
import { ToggleGroup, ToggleGroupItem } from '@/shared/ui/toggle-group'
import type { GrantView, PermissionView } from '../api/settings'
import { actionKey, groupOf, GROUPS } from '../model/permissions'

const LEVELS = ['auto', 'confirm', 'forbidden'] as const

export interface PermissionsSectionProps {
  rules: readonly PermissionView[]
  onSave: (rules: PermissionView[]) => Promise<boolean>
  /** The configured email accounts, for an account constraint. */
  accounts?: readonly string[]
  /** Opens the native folder picker, for a folder constraint: "" when cancelled. */
  pickFolder?: () => Promise<string>
  /** Shows a failure outside a save (the folder picker). */
  onError?: (error: unknown) => void
  /** The dedicated permissions of contaminated conversations (ADR 0079), apart from the rules. */
  grants?: readonly GrantView[]
  /** The registered tools a dedicated permission may name. */
  tools?: readonly string[]
  onSaveGrants?: (grants: GrantView[]) => Promise<boolean>
}

const NO_ACCOUNTS: readonly string[] = []
const NO_PICKER = () => Promise.resolve('')
const NO_ERROR = () => undefined
const NO_GRANTS: readonly GrantView[] = []
const NO_TOOLS: readonly string[] = []

/**
 * Permissions (screen 2b): the only place to change them. A rule whose
 * tools declare what they touch may carry constraints (ADR 0079); a
 * forbidden rule takes none.
 */
export function PermissionsSection({
  rules,
  onSave,
  accounts = NO_ACCOUNTS,
  pickFolder = NO_PICKER,
  onError = NO_ERROR,
  grants = NO_GRANTS,
  tools = NO_TOOLS,
  onSaveGrants,
}: PermissionsSectionProps) {
  const { t, i18n } = useTranslation()
  const [adding, setAdding] = useState(false)
  const [pattern, setPattern] = useState('')
  // The rule whose constraints are shown.
  const [open, setOpen] = useState<string | undefined>(undefined)

  const setLevel = (target: string, level: string) => {
    // A forbidden rule takes no constraint.
    void onSave(
      rules.map((r) =>
        r.pattern === target ? (level === 'forbidden' ? { pattern: r.pattern, level } : { ...r, level }) : r,
      ),
    )
  }
  const setConstraints = (target: string, constraints: Constraints | null) =>
    onSave(
      rules.map((r) => {
        if (r.pattern !== target) {
          return r
        }
        return constraints === null ? { pattern: r.pattern, level: r.level } : { ...r, constraints }
      }),
    )
  const remove = (target: string) => {
    void onSave(rules.filter((r) => r.pattern !== target))
  }
  const add = () => {
    void onSave([...rules, { pattern: pattern.trim(), level: 'confirm' }]).then((ok) => {
      if (ok) {
        setPattern('')
        setAdding(false)
      }
    })
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-start gap-3">
        <p className="flex-1 text-muted-foreground">{t('settings.permissions.description')}</p>
        <Button
          onClick={() => {
            setAdding(true)
          }}
        >
          <Plus aria-hidden className="size-4" />
          {t('settings.permissions.addPattern')}
        </Button>
      </div>
      <p className="flex items-center gap-2 rounded-md bg-brand-100 px-3 py-2 text-brand-800">
        <ShieldAlert aria-hidden className="size-4 flex-none" />
        {t('settings.permissions.reminder')}
      </p>
      <p className="text-[13px] text-muted-foreground">{t('settings.permissions.conversationsNotice')}</p>
      {adding && (
        <form
          className="flex items-center gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            add()
          }}
        >
          <Input
            autoFocus
            aria-label={t('settings.permissions.newPattern')}
            placeholder={t('settings.permissions.newPattern')}
            className="max-w-xs font-mono"
            value={pattern}
            onChange={(e) => {
              setPattern(e.target.value)
            }}
          />
          <Button type="submit" variant="primary" disabled={pattern.trim() === ''}>
            {t('settings.permissions.add')}
          </Button>
        </form>
      )}
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('settings.permissions.pattern')}</TableHead>
            <TableHead>{t('settings.permissions.action')}</TableHead>
            <TableHead>{t('settings.permissions.rule')}</TableHead>
            <TableHead />
            <TableHead />
          </TableRow>
        </TableHeader>
        {GROUPS.map((group) => {
          const rows = rules.filter((r) => groupOf(r.pattern) === group)
          if (rows.length === 0) {
            return null
          }
          return (
            <TableBody key={group}>
              <TableRow className="border-b-0">
                <TableHead colSpan={5} scope="colgroup" className="pt-3">
                  {t(`settings.permissions.group.${group}`)}
                </TableHead>
              </TableRow>
              {rows.map((r) => {
                const constrainable = r.level !== 'forbidden' && kindsOf(r.kinds).length > 0
                return (
                  <Fragment key={r.pattern}>
                    <TableRow>
                      <TableCell className="font-mono text-[12px]">{r.pattern}</TableCell>
                      <TableCell>
                        {i18n.exists(actionKey(r.pattern))
                          ? (t as unknown as (k: string) => string)(actionKey(r.pattern))
                          : ''}
                      </TableCell>
                      <TableCell>
                        <ToggleGroup
                          type="single"
                          aria-label={`${t('settings.permissions.rule')} ${r.pattern}`}
                          value={r.level}
                          onValueChange={(level) => {
                            if (level !== '') {
                              setLevel(r.pattern, level)
                            }
                          }}
                        >
                          {LEVELS.map((level) => (
                            <ToggleGroupItem key={level} value={level}>
                              {t(`settings.permissions.${level}`)}
                            </ToggleGroupItem>
                          ))}
                        </ToggleGroup>
                      </TableCell>
                      <TableCell>
                        {constrainable && (
                          <ConstraintsToggle
                            pattern={r.pattern}
                            kinds={r.kinds}
                            value={r.constraints}
                            open={open === r.pattern}
                            onToggle={() => {
                              setOpen(open === r.pattern ? undefined : r.pattern)
                            }}
                          />
                        )}
                      </TableCell>
                      <TableCell className="w-8">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label={t('settings.permissions.remove', {
                            pattern: r.pattern,
                          })}
                          onClick={() => {
                            remove(r.pattern)
                          }}
                        >
                          <Trash2 aria-hidden className="size-3.5" />
                        </Button>
                      </TableCell>
                    </TableRow>
                    {constrainable && open === r.pattern && (
                      <TableRow>
                        <TableCell colSpan={5}>
                          <ConstraintsEditor
                            pattern={r.pattern}
                            level={r.level}
                            kinds={r.kinds}
                            partial={r.partialKinds}
                            value={r.constraints}
                            accounts={accounts}
                            pickFolder={pickFolder}
                            onChange={(next) => setConstraints(r.pattern, next)}
                            onError={onError}
                          />
                        </TableCell>
                      </TableRow>
                    )}
                  </Fragment>
                )
              })}
            </TableBody>
          )
        })}
      </Table>
      {onSaveGrants !== undefined && (
        <ContaminatedGrants
          grants={grants}
          tools={tools}
          onChange={onSaveGrants}
          description={t('settings.permissions.contaminatedGrants')}
        />
      )}
    </div>
  )
}
