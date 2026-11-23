import { Check, ChevronDown, Cpu } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from '@/shared/i18n'
import { Badge } from '@/shared/ui/badge'
import { Button } from '@/shared/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/shared/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/shared/ui/popover'
import type { ModelEntry } from '../api/models'
import { providerName } from '@/shared/lib/providers'

export interface ModelSelectorProps {
  models: readonly ModelEntry[]
  current: ModelEntry | null
  onChoose: (model: ModelEntry) => void
}

/**
 * "Remote", "Local · LM Studio" or the sandboxed marker (a third state, which
 * says no more than the process has no connection of its own): always visible
 * next to the model.
 */
export function useLocation(): (model: ModelEntry) => string {
  const { t } = useTranslation()
  return (model) => {
    if (model.sandboxed) {
      return t('models.sandboxed')
    }
    return model.local ? t('models.local', { provider: providerName(model.provider) }) : t('models.remote')
  }
}

function same(a: ModelEntry | null, b: ModelEntry): boolean {
  return a !== null && a.provider === b.provider && a.model === b.model
}

/** Compact secondary button opening a filterable list grouped by provider. */
export function ModelSelector({ models, current, onChoose }: ModelSelectorProps) {
  const { t } = useTranslation()
  const location = useLocation()
  const [open, setOpen] = useState(false)
  const providers = [...new Set(models.map((m) => m.provider))]
  const heading = (provider: string): string => {
    const first = models.find((m) => m.provider === provider)
    if (first?.sandboxed === true) {
      return t('settings.providers.sandboxed.title')
    }
    return first?.local === true
      ? t('models.notSandboxedGroup', { provider: providerName(provider) })
      : providerName(provider)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          size="sm"
          aria-label={
            current === null
              ? t('models.choose')
              : t('models.selector', { model: current.model, location: location(current) })
          }
          className="gap-[7px] px-2 text-[13px] font-semibold"
        >
          <Cpu aria-hidden className="size-4" />
          {current === null ? t('models.notConfigured') : current.model}
          {current !== null && (
            <Badge variant="default" className="px-1.5 text-[10px] font-medium">
              {location(current)}
            </Badge>
          )}
          <ChevronDown aria-hidden className="size-3.5" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-80">
        <Command>
          <CommandInput placeholder={t('models.filter')} />
          <CommandList>
            <CommandEmpty>{t('models.none')}</CommandEmpty>
            {providers.map((provider) => (
              <CommandGroup key={provider} heading={heading(provider)}>
                {models
                  .filter((m) => m.provider === provider)
                  .map((m) => (
                    <CommandItem
                      key={m.model}
                      value={`${provider} ${m.model}`}
                      onSelect={() => {
                        setOpen(false)
                        onChoose(m)
                      }}
                    >
                      <span className="min-w-0 flex-1 truncate">{m.model}</span>
                      <Badge variant="default" className="text-[10px]">
                        {location(m)}
                      </Badge>
                      <Check aria-hidden className={same(current, m) ? 'size-4' : 'invisible size-4'} />
                    </CommandItem>
                  ))}
              </CommandGroup>
            ))}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
