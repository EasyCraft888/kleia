import type { CSSProperties } from 'react'
import airtable from '@/shared/assets/brands/airtable.svg'
import anthropic from '@/shared/assets/brands/anthropic.svg'
import appleMail from '@/shared/assets/brands/apple-mail.svg'
import asana from '@/shared/assets/brands/asana.svg'
import atlassian from '@/shared/assets/brands/atlassian.svg'
import calendly from '@/shared/assets/brands/calendly.svg'
import clickup from '@/shared/assets/brands/clickup.svg'
import github from '@/shared/assets/brands/github.svg'
import gmail from '@/shared/assets/brands/gmail.svg'
import hubspot from '@/shared/assets/brands/hubspot.svg'
import intercom from '@/shared/assets/brands/intercom.svg'
import linear from '@/shared/assets/brands/linear.svg'
import lmstudio from '@/shared/assets/brands/lmstudio.svg'
import miro from '@/shared/assets/brands/miro.svg'
import notion from '@/shared/assets/brands/notion.svg'
import ollama from '@/shared/assets/brands/ollama.svg'
import openai from '@/shared/assets/brands/openai.svg'
import openrouter from '@/shared/assets/brands/openrouter.svg'
import outlook from '@/shared/assets/brands/outlook.svg'
import paypal from '@/shared/assets/brands/paypal.svg'
import stripe from '@/shared/assets/brands/stripe.svg'
import { cn } from '@/shared/lib/cn'
import { providerName } from '@/shared/lib/providers'

/**
 * A brand logo (sources and licenses in shared/assets/brands/README.md).
 * Monochrome marks are painted with the text colour, so they follow the
 * theme; coloured marks keep their colours.
 */
const BRANDS = {
  anthropic: { src: anthropic, mono: true },
  openai: { src: openai, mono: true },
  openrouter: { src: openrouter, mono: true },
  lmstudio: { src: lmstudio, mono: true },
  ollama: { src: ollama, mono: true },
  gmail: { src: gmail, mono: false },
  outlook: { src: outlook, mono: false },
  appleMail: { src: appleMail, mono: false },
  notion: { src: notion, mono: true },
  github: { src: github, mono: true },
  linear: { src: linear, mono: true },
  hubspot: { src: hubspot, mono: true },
  airtable: { src: airtable, mono: true },
  stripe: { src: stripe, mono: true },
  atlassian: { src: atlassian, mono: true },
  clickup: { src: clickup, mono: true },
  asana: { src: asana, mono: true },
  miro: { src: miro, mono: true },
  calendly: { src: calendly, mono: true },
  intercom: { src: intercom, mono: true },
  paypal: { src: paypal, mono: true },
} as const

export type Brand = keyof typeof BRANDS

const lookup = (table: Record<string, Brand>, id: string): Brand | undefined =>
  Object.hasOwn(table, id) ? table[id] : undefined

const PROVIDERS: Record<string, Brand> = {
  anthropic: 'anthropic',
  openai: 'openai',
  openrouter: 'openrouter',
  lmstudio: 'lmstudio',
  ollama: 'ollama',
}

/** The logo of an LLM provider id from the settings, if it has one. */
export function providerBrand(id: string): Brand | undefined {
  return lookup(PROVIDERS, id)
}

const MCP_SERVERS: Record<string, Brand> = {
  notion: 'notion',
  notion_local: 'notion',
  atlassian: 'atlassian',
  clickup: 'clickup',
  asana: 'asana',
  miro: 'miro',
  calendly: 'calendly',
  intercom: 'intercom',
  paypal: 'paypal',
  github: 'github',
  linear: 'linear',
  hubspot: 'hubspot',
  airtable: 'airtable',
  stripe: 'stripe',
}

/** The logo of an MCP server, by its id (a preset of the catalog), if it has one. */
export function mcpServerBrand(id: string): Brand | undefined {
  return lookup(MCP_SERVERS, id)
}

const ACCOUNT_KINDS: Record<string, Brand> = {
  gmail: 'gmail',
  outlook: 'outlook',
  outlook_classic: 'outlook',
  apple_mail: 'appleMail',
}

/** The logo of an account kind (email module), if it has one. */
export function accountKindBrand(kind: string): Brand | undefined {
  return lookup(ACCOUNT_KINDS, kind)
}

export interface BrandIconProps {
  brand: Brand
  className?: string
}

/** A decorative 16px brand logo: the name next to it is what is read. */
export function BrandIcon({ brand, className }: BrandIconProps) {
  const { src, mono } = BRANDS[brand]
  const classes = cn('inline-block size-4 shrink-0', className)
  if (!mono) {
    return <img src={src} alt="" aria-hidden data-brand={brand} className={cn(classes, 'object-contain')} />
  }
  const mask = `url("${src}") center / contain no-repeat`
  const style: CSSProperties = { mask, WebkitMask: mask }
  return <span aria-hidden data-brand={brand} className={cn(classes, 'bg-current')} style={style} />
}

/** A provider's display name, preceded by its logo when it has one. */
export function ProviderName({ id, className }: { id: string; className?: string }) {
  const brand = providerBrand(id)
  return (
    <span className={cn('inline-flex min-w-0 items-center gap-1.5', className)}>
      {brand !== undefined && <BrandIcon brand={brand} />}
      <span className="truncate">{providerName(id)}</span>
    </span>
  )
}
