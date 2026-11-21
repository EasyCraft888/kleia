export const LOCALES = ["fr", "en"] as const;
export type Locale = (typeof LOCALES)[number];
export const DEFAULT_LOCALE: Locale = "fr";
export const LOCALE_STORAGE_KEY = "qualicontrol.locale";

export function isLocale(value: string | null | undefined): value is Locale {
  return value === "fr" || value === "en";
}

export function resolveLocale(input: {
  stored: string | null;
  navigatorLanguage: string | undefined;
}): Locale {
  if (isLocale(input.stored)) {
    return input.stored;
  }
  const base = input.navigatorLanguage?.split("-")[0];
  if (isLocale(base)) {
    return base;
  }
  return DEFAULT_LOCALE;
}

export function readStoredLocale(
  storage: Pick<Storage, "getItem"> | undefined,
): string | null {
  if (!storage) {
    return null;
  }
  try {
    return storage.getItem(LOCALE_STORAGE_KEY);
  } catch {
    return null;
  }
}
