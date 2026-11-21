import 'i18next'
import type en from './locales/en.json'

// Translation keys are typed from the source locale: an unknown key fails
// the typecheck.
declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'translation'
    resources: { translation: typeof en }
    returnNull: false
    // Error codes use underscores (agent.turn_limit): "_" is not a context
    // separator.
    contextSeparator: '§'
  }
}
