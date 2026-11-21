import { Browser } from '@wailsio/runtime'

/** Ouvre une adresse dans le navigateur du système, jamais dans l'application. */
export function openExternal(url: string): void {
  void Browser.OpenURL(url)
}
