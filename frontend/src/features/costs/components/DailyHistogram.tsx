import { Bar, BarChart, XAxis, type BarShapeProps } from 'recharts'
import { useTranslation } from '@/shared/i18n'
import { ChartContainer, type ChartConfig } from '@/shared/ui/chart'
import type { CostDay } from '../api/costs'
import { formatDay } from '../model/month'

// Neutral bars (text at 22 %), the current day in the accent.
const config = {
  cost: { color: 'color-mix(in srgb, var(--color-text) 22%, transparent)' },
  today: { color: 'var(--primary)' },
} satisfies ChartConfig

export interface DailyHistogramProps {
  days: readonly CostDay[]
  today: string
  money: (amount: number) => string
}

/** One bar per day of the month; each bar is labelled for screen readers. */
export function DailyHistogram({ days, today, money }: DailyHistogramProps) {
  const { t, i18n } = useTranslation()
  const data = days.map((d) => ({ ...d }))
  const label = (d: CostDay) => t('costs.day', { day: formatDay(d.day, i18n.language), cost: money(d.cost) })
  const shape = ({ x, y, width, height, index }: BarShapeProps) => {
    const day = days[index]
    if (day === undefined) {
      return <g />
    }
    const isToday = day.day === today
    return (
      <rect
        x={x}
        y={y}
        width={width}
        height={height}
        rx={1.5}
        role="img"
        aria-label={label(day)}
        aria-current={isToday ? 'date' : undefined}
        fill={isToday ? 'var(--color-today)' : 'var(--color-cost)'}
      >
        <title>{label(day)}</title>
      </rect>
    )
  }
  return (
    <figure aria-label={t('costs.daily')} className="m-0">
      <ChartContainer
        config={config}
        className="aspect-auto h-28 w-full"
        initialDimension={{ width: 320, height: 112 }}
      >
        <BarChart data={data} accessibilityLayer={false} margin={{ top: 4, right: 0, bottom: 0, left: 0 }}>
          <XAxis dataKey="day" hide />
          <Bar dataKey="cost" minPointSize={2} isAnimationActive={false} shape={shape} />
        </BarChart>
      </ChartContainer>
    </figure>
  )
}
