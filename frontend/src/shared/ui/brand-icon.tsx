import type { CSSProperties } from 'react'
import anthropic from '@/shared/assets/brands/anthropic.svg'
import appleMail from '@/shared/assets/brands/apple-mail.svg'
import gmail from '@/shared/assets/brands/gmail.svg'
import lmstudio from '@/shared/assets/brands/lmstudio.svg'
import ollama from '@/shared/assets/brands/ollama.svg'
import openai from '@/shared/assets/brands/openai.svg'
import openrouter from '@/shared/assets/brands/openrouter.svg'
import outlook from '@/shared/assets/brands/outlook.svg'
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
} as const

export type Brand = keyof typeof BRANDS

const isBrand = (id: string): id is Brand => Object.hasOwn(BRANDS, id)

/** The logo of an LLM provider id from the settings, if it has one. */
export function providerBrand(id: string): Brand | undefined {
  return isBrand(id) && BRANDS[id].mono ? id : undefined
}

const ACCOUNT_KINDS: Record<string, Brand> = {
  gmail: 'gmail',
  outlook: 'outlook',
  outlook_classic: 'outlook',
  apple_mail: 'appleMail',
}

/** The logo of an account kind (email module), if it has one. */
export function accountKindBrand(kind: string): Brand | undefined {
  return Object.hasOwn(ACCOUNT_KINDS, kind) ? ACCOUNT_KINDS[kind] : undefined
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
