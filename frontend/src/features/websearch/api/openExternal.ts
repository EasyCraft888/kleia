import { Browser } from '@wailsio/runtime'

/** Opens a result's page in the system browser, never inside Kleia. */
export async function openExternal(url: string): Promise<void> {
  await Browser.OpenURL(url)
}
