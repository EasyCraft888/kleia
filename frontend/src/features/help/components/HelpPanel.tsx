import { useEffect, useRef, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Markdown } from '@/shared/ui/markdown'
import { openExternal } from '../api/openExternal'
import { findPage, guideLocale, HOME, pagesFor, resolveHelpLink, resolveSection, type HelpTarget } from '../model/pages'
import './help.css'

export interface HelpPanelProps {
  /**
   * Page opened on mount. To open another page from outside (contextual
   * help), remount the panel with a new `key`. A section is an anchor of
   * the English source; it is mapped to the active language.
   */
  initialTarget?: HelpTarget
}

/** User guide in the interface language (English as a fallback): contents and current page. */
export function HelpPanel({ initialTarget = { page: HOME } }: HelpPanelProps) {
  const { t, i18n } = useTranslation()
  const locale = guideLocale(i18n.language)
  const pages = pagesFor(locale)
  const [target, setTarget] = useState<HelpTarget>(initialTarget)
  const contentRef = useRef<HTMLElement>(null)
  const page = findPage(target.page, locale) ?? findPage(HOME, locale)

  useEffect(() => {
    const container = contentRef.current
    if (container === null) {
      return
    }
    const id = target.section === undefined || page === undefined ? undefined : resolveSection(page, target.section)
    const section = id === undefined ? null : container.querySelector(`#${CSS.escape(id)}`)
    if (section === null) {
      container.scrollTop = 0
    } else {
      section.scrollIntoView({ block: 'start' })
    }
  }, [target, page])

  if (page === undefined) {
    return null
  }

  const openLink = (href: string) => {
    const link = resolveHelpLink(page.slug, href, locale)
    switch (link.kind) {
      case 'page':
        setTarget(link.target)
        break
      case 'external':
        openExternal(link.url)
        break
      case 'unknown':
        break
    }
  }

  return (
    <div className="help-container">
      <div className="help">
        <nav className="help-nav" aria-label={t('help.toc')}>
          <ul>
            {pages.map((entry) => (
              <li key={entry.slug}>
                <button
                  type="button"
                  aria-current={entry.slug === page.slug ? 'page' : undefined}
                  onClick={() => {
                    setTarget({ page: entry.slug })
                  }}
                >
                  {entry.title}
                </button>
              </li>
            ))}
          </ul>
        </nav>
        <article className="help-content" ref={contentRef}>
          <Markdown headingIds onOpenLink={openLink}>
            {page.content}
          </Markdown>
        </article>
      </div>
    </div>
  )
}
