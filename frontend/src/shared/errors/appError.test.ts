import { describe, expect, it, vi } from 'vitest'
import { createI18n } from '@/shared/i18n'
import { errorMessage, toAppError, untyped } from './appError'

describe('toAppError', () => {
  it('reads the cause of a failed binding call', () => {
    const error = new Error('agent.turn_limit max=3', { cause: { code: 'agent.turn_limit', params: { max: '3' } } })
    expect(toAppError(error)).toEqual({ code: 'agent.turn_limit', params: { max: '3' } })
  })

  it('reads a payload from an event', () => {
    expect(toAppError({ code: 'cancelled' })).toEqual({ code: 'cancelled', params: {} })
  })

  it('treats anything else as internal', () => {
    expect(toAppError(new Error('boom'))).toEqual({ code: 'internal', params: {} })
    expect(toAppError('text')).toEqual({ code: 'internal', params: {} })
  })
})

describe('errorMessage', () => {
  const i18n = createI18n('fr')
  const translator = {
    t: (key: string, params: Record<string, string | number>) => untyped(i18n.t)(key, params),
    exists: (key: string) => i18n.exists(key),
    locale: 'fr',
  }

  it('interpolates the parameters in the active locale', () => {
    expect(errorMessage(translator, { code: 'agent.turn_limit', params: { max: '3' } })).toBe(
      "L'assistant s'est arrêté après 3 étapes sans réponse finale.",
    )
  })

  it('shows an attachment kind through its locale key, never its code', () => {
    expect(
      errorMessage(translator, {
        code: 'attachment.kind_not_supported',
        params: { kind: 'office', name: 'plan.docx' },
      }),
    ).toBe(
      'Kleia ne peut pas encore transmettre « plan.docx » au modèle (type de fichier : document bureautique). Retirez-le pour envoyer le message. Rien n’a été envoyé.',
    )
    // An unknown kind (a newer backend) is shown as it comes.
    expect(
      errorMessage(translator, { code: 'attachment.kind_not_supported', params: { kind: 'model3d', name: 'a' } }),
    ).toContain('type de fichier : model3d')
  })

  it('names the language a provider does not know only when it is known', () => {
    expect(errorMessage(translator, { code: 'transcription.language_unsupported', params: { language: 'xx' } })).toBe(
      'Le fournisseur de transcription ne connaît pas la langue « xx » des réglages.',
    )
    expect(errorMessage(translator, { code: 'transcription.language_unsupported', params: {} })).toBe(
      'Le fournisseur de transcription ne connaît pas la langue de cet enregistrement.',
    )
  })

  it('tells which constraint of a rule is invalid, never its raw kind (E27-2)', () => {
    expect(
      errorMessage(translator, {
        code: 'settings.invalid_constraint',
        params: { pattern: 'files.*', kind: 'folders' },
      }),
    ).toBe('La règle « files.* » a un dossier invalide : indiquez des dossiers absolus (ou ~/…).')
    expect(
      errorMessage(translator, { code: 'settings.invalid_constraint', params: { pattern: 'files.*', kind: 'level' } }),
    ).not.toContain('level')
    // A kind without a variant (a newer backend) reads the plain message.
    expect(
      errorMessage(translator, { code: 'settings.invalid_constraint', params: { pattern: 'files.*', kind: 'other' } }),
    ).toBe('Les contraintes de la règle « files.* » sont invalides.')
  })

  it('tells a part the transcription provider refused from a file too large to send', () => {
    expect(
      errorMessage(translator, { code: 'transcription.file_too_large', params: { limit: '25', source: 'provider' } }),
    ).toBe('Le fournisseur a refusé comme trop grande une partie de 25 Mio : baissez sa limite d’envoi.')
    expect(errorMessage(translator, { code: 'transcription.file_too_large', params: { limit: '25' } })).toContain(
      'dépasse les 25 Mio',
    )
    // A source without a variant (a newer backend) reads the plain message.
    expect(
      errorMessage(translator, { code: 'transcription.file_too_large', params: { limit: '25', source: 'proxy' } }),
    ).toContain('dépasse les 25 Mio')
  })

  it('words a recording the toolkit took too long on apart from a document', () => {
    expect(
      errorMessage(translator, {
        code: 'settings.provider_timeout',
        params: { id: 'kleia_toolkit', capability: 'transcription' },
      }),
    ).toContain('transcrire l’enregistrement')
    expect(
      errorMessage(translator, {
        code: 'settings.provider_timeout',
        params: { id: 'kleia_toolkit', capability: 'document_analysis' },
      }),
    ).toContain('lire le document')
  })

  it('names the unit of a document over a reader limit, never its raw code', () => {
    expect(
      errorMessage(translator, { code: 'document_analysis.too_large', params: { limit: '50', unit: 'mib' } }),
    ).toBe('Ce document dépasse les 50 Mio que ce lecteur accepte.')
    expect(
      errorMessage(translator, { code: 'document_analysis.too_large', params: { limit: '100', unit: 'pages' } }),
    ).toBe('Ce document dépasse les 100 pages que ce lecteur accepte.')
    expect(
      errorMessage(translator, { code: 'document_analysis.too_large', params: { limit: '64000', unit: 'tokens' } }),
    ).toContain('64000 jetons')
  })

  it('says a limit of one minute in the singular', () => {
    expect(errorMessage(translator, { code: 'dictation.too_long', params: { limit: '1' } })).toBe(
      'La dictée dure plus que la limite de 1 minute par enregistrement.',
    )
    expect(errorMessage(translator, { code: 'dictation.too_long', params: { limit: '60' } })).toBe(
      'La dictée dure plus que la limite de 60 minutes par enregistrement.',
    )
    const en = createI18n('en')
    const english = {
      t: (key: string, params: Record<string, string | number>) => untyped(en.t)(key, params),
      exists: (key: string) => en.exists(key),
      locale: 'en',
    }
    expect(errorMessage(english, { code: 'dictation.too_long', params: { limit: '1' } })).toBe(
      'The dictation lasts longer than the limit of 1 minute per recording.',
    )
    expect(errorMessage(english, { code: 'dictation.too_long', params: { limit: '15' } })).toBe(
      'The dictation lasts longer than the limit of 15 minutes per recording.',
    )
  })

  it('shows the sizes of the attachment limits in binary units', () => {
    expect(
      errorMessage(translator, {
        code: 'attachment.too_large',
        params: { name: 'a.mov', size: '40000000', limit: '33554432' },
      }),
    ).toBe('« a.mov » est trop volumineux pour être joint (limite : 32\u202fMo par fichier).')
    expect(errorMessage(translator, { code: 'attachment.message_too_large', params: { size: 'n/a', limit: '' } })).toBe(
      'Les pièces jointes de ce message sont trop volumineuses ensemble (limite : ).',
    )
  })

  it('shows a generic message with an unknown code, and logs it', () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    expect(errorMessage(translator, { code: 'plugin.exploded', params: {} })).toBe(
      'Erreur inattendue (plugin.exploded).',
    )
    expect(log).toHaveBeenCalledOnce()
    log.mockRestore()
  })
})
