import {
  useEffect,
  useId,
  useRef,
  useState,
  type ComponentProps,
  type ComponentType,
  type ReactNode,
} from 'react'
import { ResponsiveContainer } from 'recharts'
import { cn } from '@/shared/lib/cn'

// shadcn/ui Chart (recharts), trimmed to the container and its colour
// config: the tooltip and legend parts are copied in when a chart needs
// them. ChartContainer measures itself and keeps an initial size until it
// has a non-empty one, so the chart renders before the first layout (and in
// jsdom, which does no layout).

const THEMES = { light: '', dark: '.dark' } as const

export type ChartConfig = Record<
  string,
  { label?: ReactNode; icon?: ComponentType } & (
    | { color?: string; theme?: never }
    | { color?: never; theme: Record<keyof typeof THEMES, string> }
  )
>

export function ChartContainer({
  id,
  className,
  children,
  config,
  initialDimension = { width: 320, height: 160 },
  ...props
}: ComponentProps<'div'> & {
  config: ChartConfig
  children: ComponentProps<typeof ResponsiveContainer>['children']
  initialDimension?: { width: number; height: number }
}) {
  const uniqueId = useId()
  const chartId = `chart-${id ?? uniqueId.replace(/:/g, '')}`
  const ref = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState(initialDimension)
  useEffect(() => {
    const el = ref.current
    if (el === null) {
      return undefined
    }
    const observer = new ResizeObserver(([entry]) => {
      const box = entry?.contentRect
      if (box !== undefined && box.width > 0 && box.height > 0) {
        setSize({ width: box.width, height: box.height })
      }
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
    }
  }, [])
  return (
    <div
      data-slot="chart"
      data-chart={chartId}
      ref={ref}
      className={cn(
        "flex aspect-video justify-center text-xs [&_.recharts-cartesian-axis-tick_text]:fill-muted-foreground [&_.recharts-surface]:outline-hidden",
        className,
      )}
      {...props}
    >
      <ChartStyle id={chartId} config={config} />
      <ResponsiveContainer width={size.width} height={size.height}>
        {children}
      </ResponsiveContainer>
    </div>
  )
}

export function ChartStyle({ id, config }: { id: string; config: ChartConfig }) {
  const colorConfig = Object.entries(config).filter(([, c]) => c.theme !== undefined || c.color !== undefined)
  if (colorConfig.length === 0) {
    return null
  }
  const css = Object.entries(THEMES)
    .map(([theme, prefix]) => {
      const vars = colorConfig
        .map(([key, item]) => {
          const color = item.theme?.[theme as keyof typeof THEMES] ?? item.color
          return color === undefined ? null : `  --color-${key}: ${color};`
        })
        .filter((line) => line !== null)
        .join('\n')
      return `${prefix} [data-chart=${id}] {\n${vars}\n}`
    })
    .join('\n')
  return <style dangerouslySetInnerHTML={{ __html: css }} />
}
