// Display names of the known providers (brand names, not translated); any
// other provider shows its id from the settings.
const NAMES: Record<string, string> = {
  anthropic: 'Anthropic',
  openrouter: 'OpenRouter',
  lmstudio: 'LM Studio',
  openai: 'OpenAI',
}

export function providerName(id: string): string {
  return NAMES[id] ?? id
}
