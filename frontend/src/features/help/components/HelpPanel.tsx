import { useEffect, useRef, useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Markdown } from '@/shared/ui/markdown'
import { openExternal } from '../api/openExternal'
import { findPage, HOME, pages, resolveHelpLink, type HelpTarget } from '../model/pages'
import './help.css'

export interface HelpPanelProps {
  /**
   * Page ouverte au montage. Pour ouvrir une autre page depuis l'extérieur
   * (aide contextuelle), remonter le panneau avec une nouvelle `key`.
   */
  initialTarget?: HelpTarget
}

/** Guide utilisateur : sommaire et page courante. */
export function HelpPanel({ initialTarget = { page: HOME } }: HelpPanelProps) {
  const { t } = useTranslation()
  const [target, setTarget] = useState<HelpTarget>(initialTarget)
  const contentRef = useRef<HTMLElement>(null)
  const page = findPage(target.page) ?? findPage(HOME)

  useEffect(() => {
    const container = contentRef.current
    if (container === null) {
      return
    }
    const section = target.section === undefined ? null : container.querySelector(`#${CSS.escape(target.section)}`)
    if (section === null) {
      container.scrollTop = 0
    } else {
      section.scrollIntoView({ block: 'start' })
    }
  }, [target])

  if (page === undefined) {
    return null
  }

  const openLink = (href: string) => {
    const link = resolveHelpLink(page.slug, href)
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
