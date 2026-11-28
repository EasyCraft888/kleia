import { TableProperties } from 'lucide-react'
import { useTranslation } from '@/shared/i18n'
import type { SheetCut } from '../model/thread'

/**
 * The sheets of a spreadsheet the model reads the first rows of only
 * (E17-11), one line each, on its chip and its card. A notice, not a
 * warning: the file can be sent as it is.
 */
export function SheetNotes({ sheets }: { sheets: readonly SheetCut[] | undefined }) {
  const { t, i18n } = useTranslation()
  if (sheets === undefined || sheets.length === 0) {
    return null
  }
  const number = new Intl.NumberFormat(i18n.language)
  return (
    <span className="flex flex-col text-[12px] text-muted-foreground">
      {sheets.map((s) => (
        <span key={s.sheet} className="flex items-center gap-1">
          <TableProperties aria-hidden className="size-3 flex-none" />
          {t('chat.attachments.sheetTruncated', {
            sheet: s.sheet,
            shown: number.format(s.shown),
            total: number.format(s.total),
          })}
        </span>
      ))}
    </span>
  )
}
