import { memo, type MouseEvent } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { useTranslation } from '@/shared/i18n'
import { rehypeHeadingIds } from './headingIds'
import './markdown.css'

export interface MarkdownProps {
  /** Markdown text (GFM). It may come from the model: it is never trusted. */
  children: string
  /**
   * Called on every link click, in place of navigation: a link must never
   * load a page in the application's WebView.
   */
  onOpenLink: (href: string) => void
  /**
   * Returns the URL to display for a trusted image (bundled resource), or
   * undefined to block it. Without a resolver no image is loaded: a remote
   * image can exfiltrate data through its URL.
   */
  resolveImage?: (src: string) => string | undefined
  /** Adds VitePress-style identifiers (anchors) to headings. */
  headingIds?: boolean
}

/**
 * Shared Markdown reader (model answers, help, notes). Safe by default:
 * no raw HTML, dangerous URLs neutralised, no remote image, no link
 * navigates on its own. See ADR 0006.
 */
export const Markdown = memo(function Markdown({
  children,
  onOpenLink,
  resolveImage,
  headingIds = false,
}: MarkdownProps) {
  const { t } = useTranslation()
  const components: Components = {
    a({ href, children: label }) {
      if (href === undefined || href === '') {
        return <span>{label}</span>
      }
      const open = (event: MouseEvent<HTMLAnchorElement>) => {
        event.preventDefault()
        onOpenLink(href)
      }
      return (
        <a href={href} onClick={open}>
          {label}
        </a>
      )
    },
    img({ src, alt }) {
      const url = typeof src === 'string' ? resolveImage?.(src) : undefined
      if (url === undefined) {
        return (
          <span className="md-image-blocked" title={typeof src === 'string' ? src : undefined}>
            {alt ? t('markdown.imageBlockedWithAlt', { alt }) : t('markdown.imageBlocked')}
          </span>
        )
      }
      return <img src={url} alt={alt ?? ''} />
    },
    table({ children: rows }) {
      return (
        <div className="md-table">
          <table>{rows}</table>
        </div>
      )
    },
  }

  return (
    <div className="md">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={headingIds ? [rehypeHeadingIds] : []}
        components={components}
      >
        {children}
      </ReactMarkdown>
    </div>
  )
})
