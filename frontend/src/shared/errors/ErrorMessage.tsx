import { useTranslation } from '@/shared/i18n'
import { Button } from '@/shared/ui/button'
import { toAppError } from './appError'
import { CODE_LINKS, useErrorLinks } from './errorLinks'
import { useErrorMessage } from './useErrorMessage'

const LINK = 'h-auto p-0 text-[inherit]'

/**
 * The links an error or notice code offers (CODE_LINKS), when the app
 * provides them: each a button after the message.
 */
export function CodeLinkButtons({ code }: { code: string }) {
  const { t } = useTranslation()
  const { openSettings, openGuide } = useErrorLinks()
  const links = CODE_LINKS[code]
  const settings = links?.settings
  const guide = links?.guide
  return (
    <>
      {settings !== undefined && openSettings !== undefined && (
        <>
          {' '}
          <Button
            variant="link"
            size="sm"
            className={LINK}
            onClick={() => {
              openSettings(settings.section)
            }}
          >
            {t(settings.label)}
          </Button>
        </>
      )}
      {guide !== undefined && openGuide !== undefined && (
        <>
          {' '}
          <Button
            variant="link"
            size="sm"
            className={LINK}
            onClick={() => {
              openGuide(guide.target)
            }}
          >
            {t(guide.label)}
          </Button>
        </>
      )}
    </>
  )
}

/**
 * Shows an error from its backend code, in the active locale, followed by
 * the links its code offers (CODE_LINKS) when the app provides them.
 */
export function ErrorMessage({ error }: { error: unknown }) {
  const message = useErrorMessage()
  return (
    <>
      <span role="alert">{message(error)}</span>
      <CodeLinkButtons code={toAppError(error).code} />
    </>
  )
}
