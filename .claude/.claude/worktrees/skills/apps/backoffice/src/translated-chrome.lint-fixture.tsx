// Fixture de lint : chrome passé par t() : AUTORISE, ce fichier doit rester sans erreur.
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import { useI18n } from "./shared/i18n";

export function TranslatedChrome() {
  const { t } = useI18n();
  return <button type="button">{t("app.title")}</button>;
}
