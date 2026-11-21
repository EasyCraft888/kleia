import {
  createContext,
  useContext,
  useMemo,
  type ReactNode,
} from "react";
import {
  type Locale,
  readStoredLocale,
  resolveLocale,
} from "./locale";
import { lookup, type NestedKeyOf } from "./t";

type I18nValue<C> = {
  locale: Locale;
  t: (key: NestedKeyOf<C>) => string;
};

const I18nContext = createContext<I18nValue<Record<string, unknown>> | null>(
  null,
);

export function I18nProvider<C extends Record<string, unknown>>({
  catalogs,
  children,
}: {
  catalogs: { fr: C; en: C };
  children: ReactNode;
}) {
  const value = useMemo(() => {
    const stored = readStoredLocale(
      typeof localStorage === "undefined" ? undefined : localStorage,
    );
    const navigatorLanguage =
      typeof navigator === "undefined" ? undefined : navigator.language;
    const locale = resolveLocale({ stored, navigatorLanguage });
    const dict = catalogs[locale];
    return {
      locale,
      t: (key: NestedKeyOf<C>) => lookup(dict, key),
    };
  }, [catalogs]);

  return (
    <I18nContext.Provider value={value as I18nValue<Record<string, unknown>>}>
      {children}
    </I18nContext.Provider>
  );
}

export function useI18n<
  C extends Record<string, unknown> = Record<string, unknown>,
>(): I18nValue<C> {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    throw new Error("useI18n doit être utilisé sous I18nProvider");
  }
  return ctx as I18nValue<C>;
}
