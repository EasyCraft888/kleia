// Fixture de lint : drizzle DANS packages/infra est AUTORISE : ce fichier doit rester sans erreur.
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import { eq } from "drizzle-orm";

export const allowed = eq;
