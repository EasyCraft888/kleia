// Fixture de lint : chaîne de chrome en dur : INTERDITE (D-9).
// Vérifiée par `scripts/lint-guard.mjs` ; exclue de `pnpm lint` et de `pnpm typecheck`.

export function HardcodedChrome() {
  return <button type="button">Connexion</button>;
}
