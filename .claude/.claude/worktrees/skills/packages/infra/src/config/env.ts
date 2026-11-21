import { z } from "zod";

/**
 * Configuration d'environnement (D-12).
 *
 * Le schéma valide la **forme**, jamais la disponibilité : aucun ping Postgres
 * ni Redis au démarrage, ce qui fabriquerait des clients d'infra qu'aucun
 * adapter n'utilise encore (`10-monorepo-structure.md` §9). Chaque tranche
 * ajoute ses propres clés — R2 en T1-2, LLM en T3-4.
 *
 * `DATABASE_URL` et `REDIS_URL` n'ont volontairement pas de valeur par défaut :
 * une valeur de repli rendrait invérifiable la DoD « une variable manquante
 * fait échouer le boot », précisément sur les deux variables qui comptent.
 */
export const envSchema = z.object({
  NODE_ENV: z.enum(["development", "test", "production"]).default("development"),
  DATABASE_URL: z.string().url(),
  REDIS_URL: z.string().url(),
  API_PORT: z.coerce.number().int().positive().default(3000),
});

export type AppEnv = z.infer<typeof envSchema>;

/** Erreur de configuration : porte la liste complète des variables fautives. */
export class EnvValidationError extends Error {
  constructor(readonly issues: readonly z.ZodIssue[]) {
    super(formatIssues(issues));
    this.name = "EnvValidationError";
  }
}

/**
 * Charge et valide l'environnement. Fonction pure : elle prend sa source en
 * paramètre et n'attend aucun conteneur d'injection, ce qui la rend testable
 * sans NestJS. Les bootstraps l'appellent AVANT `NestFactory`.
 *
 * @throws {EnvValidationError} en nommant **toutes** les variables fautives
 * d'un coup — sinon quatre oublis coûtent quatre redémarrages.
 */
export function loadEnv(source: NodeJS.ProcessEnv = process.env): AppEnv {
  const result = envSchema.safeParse(source);

  if (!result.success) {
    throw new EnvValidationError(result.error.issues);
  }

  return result.data;
}

function formatIssues(issues: readonly z.ZodIssue[]): string {
  const lignes = issues.map((issue) => {
    const variable = issue.path.join(".") || "(racine)";
    return `  - ${variable} : ${issue.message}`;
  });

  return [
    "Configuration d'environnement invalide — le démarrage est refusé.",
    ...lignes,
    "",
    "Renseignez ces variables dans votre fichier .env (voir .env.example).",
  ].join("\n");
}
