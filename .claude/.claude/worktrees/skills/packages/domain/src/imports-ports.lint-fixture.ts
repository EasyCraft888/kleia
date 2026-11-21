// Fixture de lint : domain -> ports est INTERDIT (.context/10 §2).
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

import type { DocumentRepository } from "@qualicontrol/ports";

export type Forbidden = DocumentRepository;
