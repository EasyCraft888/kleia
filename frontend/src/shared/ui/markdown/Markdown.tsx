import { memo, type MouseEvent } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { useTranslation } from '@/shared/i18n'
import { rehypeHeadingIds } from './headingIds'
import './markdown.css'

export interface MarkdownProps {
  /** Texte Markdown (GFM). Il peut venir du modèle : il n'est jamais fiable. */
  children: string
  /**
   * Appelé à chaque clic sur un lien, à la place de la navigation : un lien
   * ne doit jamais charger une page dans le WebView de l'application.
   */
  onOpenLink: (href: string) => void
  /**
   * Renvoie l'URL à afficher pour une image de confiance (ressource
   * embarquée), ou undefined pour la bloquer. Sans résolveur, aucune image
   * n'est chargée : une image distante peut exfiltrer des données par son URL.
   */
  resolveImage?: (src: string) => string | undefined
  /** Ajoute aux titres des identifiants au format VitePress (ancres). */
  headingIds?: boolean
}

/**
 * Lecteur Markdown commun (réponses du modèle, aide, notes). Sûr par défaut :
 * pas de HTML brut, URL dangereuses neutralisées, pas d'image distante,
 * aucun lien ne navigue tout seul. Voir l'ADR 0006.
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
