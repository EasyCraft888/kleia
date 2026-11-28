import type { CSSProperties } from 'react'
import airtable from '@/shared/assets/brands/airtable.svg'
import appleMail from '@/shared/assets/brands/apple-mail.svg'
import asana from '@/shared/assets/brands/asana.svg'
import atlassian from '@/shared/assets/brands/atlassian.svg'
import calendly from '@/shared/assets/brands/calendly.svg'
import claude from '@/shared/assets/brands/claude.svg'
import clickup from '@/shared/assets/brands/clickup.svg'
import github from '@/shared/assets/brands/github.svg'
import gmail from '@/shared/assets/brands/gmail.svg'
import hubspot from '@/shared/assets/brands/hubspot.svg'
import intercom from '@/shared/assets/brands/intercom.svg'
import linear from '@/shared/assets/brands/linear.svg'
import lmstudio from '@/shared/assets/brands/lmstudio.svg'
import miro from '@/shared/assets/brands/miro.svg'
import n8n from '@/shared/assets/brands/n8n.svg'
import notion from '@/shared/assets/brands/notion.svg'
import ollama from '@/shared/assets/brands/ollama.svg'
import openai from '@/shared/assets/brands/openai.svg'
import openrouter from '@/shared/assets/brands/openrouter.svg'
import outlook from '@/shared/assets/brands/outlook.svg'
import paypal from '@/shared/assets/brands/paypal.svg'
import slack from '@/shared/assets/brands/slack.svg'
import stripe from '@/shared/assets/brands/stripe.svg'
import { cn } from '@/shared/lib/cn'
import { providerName } from '@/shared/lib/providers'

/**
 * How a logo is painted, in its brand's own colours so it is recognised at
 * a glance (sources, licenses and colours in shared/assets/brands/README.md):
 * - "image": a full-colour file, shown as it is;
 * - a hex colour: a one-colour mark, painted with the brand's colour;
 * - "text": a black mark (OpenAI, GitHub…), painted with the text colour so
 *   it stays visible on a dark theme.
 */
type Paint = 'image' | 'text' | `#${string}`

export type Brand =
  | 'anthropic'
  | 'openai'
  | 'openrouter'
  | 'lmstudio'
  | 'ollama'
  | 'gmail'
  | 'outlook'
  | 'appleMail'
  | 'notion'
  | 'github'
  | 'linear'
  | 'hubspot'
  | 'airtable'
  | 'stripe'
  | 'atlassian'
  | 'clickup'
  | 'asana'
  | 'miro'
  | 'calendly'
  | 'intercom'
  | 'paypal'
  | 'n8n'
  | 'slack'

const BRANDS: Record<Brand, { src: string; paint: Paint }> = {
  anthropic: { src: claude, paint: 'image' },
  openai: { src: openai, paint: 'text' },
  openrouter: { src: openrouter, paint: 'text' },
  lmstudio: { src: lmstudio, paint: 'text' },
  ollama: { src: ollama, paint: 'text' },
  gmail: { src: gmail, paint: 'image' },
  outlook: { src: outlook, paint: 'image' },
  appleMail: { src: appleMail, paint: 'image' },
  notion: { src: notion, paint: 'text' },
  github: { src: github, paint: 'text' },
  linear: { src: linear, paint: 'image' },
  hubspot: { src: hubspot, paint: '#FF7A59' },
  airtable: { src: airtable, paint: '#18BFFF' },
  stripe: { src: stripe, paint: 'image' },
  atlassian: { src: atlassian, paint: 'image' },
  clickup: { src: clickup, paint: 'image' },
  asana: { src: asana, paint: 'image' },
  miro: { src: miro, paint: 'text' },
  calendly: { src: calendly, paint: '#006BFF' },
  intercom: { src: intercom, paint: '#1F8DED' },
  paypal: { src: paypal, paint: 'image' },
  n8n: { src: n8n, paint: '#EA4B71' },
  slack: { src: slack, paint: 'image' },
}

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
  github_token: 'github',
  n8n: 'n8n',
  n8n_token: 'n8n',
  linear: 'linear',
  hubspot: 'hubspot',
  slack: 'slack',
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
  const { src, paint } = BRANDS[brand]
  const classes = cn('inline-block size-4 shrink-0', className)
  if (paint === 'image') {
    return <img src={src} alt="" aria-hidden data-brand={brand} className={cn(classes, 'object-contain')} />
  }
  const mask = `url("${src}") center / contain no-repeat`
  const style: CSSProperties = { mask, WebkitMask: mask, ...(paint === 'text' ? {} : { backgroundColor: paint }) }
  return <span aria-hidden data-brand={brand} className={cn(classes, paint === 'text' && 'bg-current')} style={style} />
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
