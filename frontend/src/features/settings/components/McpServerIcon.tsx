import { Clock, Globe, Plug } from 'lucide-react'
import { BrandIcon, mcpServerBrand } from '@/shared/ui/brand-icon'

/** Servers without a brand logo, by id: a generic icon of what they do. */
const GENERIC = { time: Clock, playwright: Globe } as const

/**
 * The decorative icon of an MCP server: its brand logo, a generic icon of
 * what it does, or a plug. The name next to it is what is read.
 */
export function McpServerIcon({ id, fallback = true }: { id: string; fallback?: boolean }) {
  const brand = mcpServerBrand(id)
  if (brand !== undefined) {
    return <BrandIcon brand={brand} />
  }
  const Icon = Object.hasOwn(GENERIC, id) ? GENERIC[id as keyof typeof GENERIC] : fallback ? Plug : undefined
  return Icon === undefined ? null : <Icon aria-hidden data-icon={id} className="size-4 shrink-0" />
}
