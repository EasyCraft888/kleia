// Fixture de lint : domain -> template-schema est AUTORISE : ce fichier doit rester sans erreur.
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import type { ResolvedTemplate } from "@qualicontrol/template-schema";

export type Allowed = ResolvedTemplate;
