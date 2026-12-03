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

  it('names a model provider by its name, never its id (F1-2)', () => {
    expect(errorMessage(translator, { code: 'model.unauthorized', params: { provider: 'anthropic' } })).toBe(
      "Anthropic a refusé la clé d'API, ou aucune clé n'est enregistrée.",
    )
    expect(errorMessage(translator, { code: 'model.not_found', params: { provider: 'lmstudio' } })).toBe(
      'LM Studio ne connaît pas ce modèle, ou son adresse est fausse.',
    )
    // A provider the interface does not know is shown by its id.
    expect(errorMessage(translator, { code: 'model.unreachable', params: { provider: 'my-server' } })).toBe(
      'Impossible de joindre my-server : vérifiez votre connexion, ou que son serveur tourne.',
    )
  })

  it('says a provider did not answer in time apart from one out of reach (F1-3)', () => {
    expect(
      errorMessage(translator, { code: 'model.unreachable', params: { provider: 'lmstudio', reason: 'timeout' } }),
    ).toBe("LM Studio n'a pas répondu à temps : vérifiez votre connexion, ou que son serveur tourne, puis réessayez.")
    expect(errorMessage(translator, { code: 'model.unreachable', params: { provider: 'lmstudio' } })).toBe(
      'Impossible de joindre LM Studio : vérifiez votre connexion, ou que son serveur tourne.',
    )
    // A reason without a variant (a newer backend) reads the plain message.
    expect(
      errorMessage(translator, { code: 'model.unreachable', params: { provider: 'lmstudio', reason: 'dns' } }),
    ).toBe('Impossible de joindre LM Studio : vérifiez votre connexion, ou que son serveur tourne.')
  })

  it('says "the provider" when the backend could not name it, never the raw placeholder (F1-2)', () => {
    expect(errorMessage(translator, { code: 'model.unauthorized', params: {} })).toBe(
      "Le fournisseur a refusé la clé d'API, ou aucune clé n'est enregistrée.",
    )
    expect(errorMessage(translator, { code: 'model.unreachable', params: {} })).toBe(
      'Impossible de joindre le fournisseur : vérifiez votre connexion, ou que son serveur tourne.',
    )
    expect(errorMessage(translator, { code: 'model.context_too_long', params: {} })).toBe(
      'La conversation est trop longue pour ce modèle chez le fournisseur : retirez des pièces jointes, commencez une nouvelle conversation ou choisissez un modèle au contexte plus grand.',
    )
    const en = createI18n('en')
    const english = {
      t: (key: string, params: Record<string, string | number>) => untyped(en.t)(key, params),
      exists: (key: string) => en.exists(key),
      locale: 'en',
    }
    expect(errorMessage(english, { code: 'model.rate_limited', params: { retry_after: '30' } })).toBe(
      'The provider is limiting requests: it asked to wait 30 seconds.',
    )
    expect(errorMessage(english, { code: 'model.rate_limited', params: {} })).toBe(
      'The provider is limiting requests: wait a moment, then retry.',
    )
    expect(errorMessage(english, { code: 'model.not_found', params: {} })).toBe(
      'The provider does not know this model, or its address is wrong.',
    )
    expect(errorMessage(english, { code: 'model.context_too_long', params: {} })).toBe(
      'The conversation is too long for this model of the provider: remove attachments, start a new conversation or choose a model with a larger context.',
    )
    for (const code of ['model.unauthorized', 'model.unreachable', 'model.rate_limited', 'model.not_found']) {
      expect(errorMessage(english, { code, params: {} })).not.toContain('{{')
    }
  })

  it('says the delay a model provider asked for, in the singular for one second, or none when it sent none', () => {
    expect(
      errorMessage(translator, { code: 'model.rate_limited', params: { provider: 'openrouter', retry_after: '30' } }),
    ).toBe("OpenRouter limite les requêtes : il a demandé d'attendre 30 secondes.")
    expect(
      errorMessage(translator, { code: 'model.rate_limited', params: { provider: 'openrouter', retry_after: '1' } }),
    ).toBe("OpenRouter limite les requêtes : il a demandé d'attendre 1 seconde.")
    expect(errorMessage(translator, { code: 'model.rate_limited', params: { provider: 'openai' } })).toBe(
      'OpenAI limite les requêtes : attendez un moment, puis réessayez.',
    )
    const en = createI18n('en')
    const english = {
      t: (key: string, params: Record<string, string | number>) => untyped(en.t)(key, params),
      exists: (key: string) => en.exists(key),
      locale: 'en',
    }
    expect(
      errorMessage(english, { code: 'model.rate_limited', params: { provider: 'anthropic', retry_after: '1' } }),
    ).toBe('Anthropic is limiting requests: it asked to wait 1 second.')
    expect(
      errorMessage(english, { code: 'model.rate_limited', params: { provider: 'anthropic', retry_after: '45' } }),
    ).toBe('Anthropic is limiting requests: it asked to wait 45 seconds.')
    expect(errorMessage(english, { code: 'model.rate_limited', params: { provider: 'anthropic' } })).toBe(
      'Anthropic is limiting requests: wait a moment, then retry.',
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
    expect(errorMessage(translator, { code: 'module.exploded', params: {} })).toBe(
      'Erreur inattendue (module.exploded).',
    )
    expect(log).toHaveBeenCalledOnce()
    log.mockRestore()
  })
})
