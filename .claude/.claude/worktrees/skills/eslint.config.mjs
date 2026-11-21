// Garde-fou n°1 du repo : la règle des dépendances de `.context/10-monorepo-structure.md` §2,
// outillée. Une règle d'architecture non lintée meurt à la troisième tranche.
//
// Deux familles de contraintes, toutes deux portées par `boundaries/dependencies` :
//   1. le graphe interne — qui a le droit d'importer quel `@qualicontrol/*` ;
//   2. les libs d'infrastructure — drizzle, bullmq, ai, aws, anydoc n'entrent que
//      par `packages/infra` (invariant d'architecture, cf. CLAUDE.md §Architecture).
//
// Les violations sont vérifiées mécaniquement par `scripts/lint-guard.mjs`
// (fixtures `*.lint-fixture.ts(x)`, exclues du lint courant et du typecheck).

import js from "@eslint/js";
import boundaries from "eslint-plugin-boundaries";
import react from "eslint-plugin-react";
import globals from "globals";
import tseslint from "typescript-eslint";

/**
 * Motif micromatch désignant tout paquet interne SAUF ceux passés en argument.
 * L'extglob `!(a|b)` est la seule forme d'exclusion fiable ici : dans un tableau,
 * micromatch traite les motifs en OU, donc `["@qualicontrol/*", "!@qualicontrol/x"]`
 * matcherait tout et n'importe quoi.
 * @param {string[]} allowed noms courts des paquets autorisés (`domain`, `ports`, …)
 */
function internalExcept(allowed) {
  return allowed.length === 0
    ? "@qualicontrol/*"
    : `@qualicontrol/!(${allowed.join("|")})`;
}

/**
 * Une arête du graphe interne, à lire « <from> n'importe, parmi les paquets du
 * monorepo, que <allowed> ».
 * @param {string | string[]} from type(s) d'élément soumis à la règle
 * @param {string[]} allowed noms courts des paquets internes autorisés
 * @param {string} message ce qu'on veut que le dev lise quand il se cogne à la règle
 */
function internalGraphPolicy(from, allowed, message) {
  return {
    from: { element: { type: from } },
    disallow: {
      to: { module: { origin: "external", source: internalExcept(allowed) } },
    },
    message,
  };
}

/** Libs d'infrastructure : `packages/infra` est leur unique point d'entrée. */
const INFRA_ONLY_PACKAGES = [
  "drizzle-orm",
  "drizzle-kit",
  "bullmq",
  "ioredis",
  "ai",
  "@ai-sdk/*",
  "@aws-sdk/*",
  "@firecrawl/anydoc",
  "pg",
  "postgres",
];

/** Paquets purs : ni framework applicatif, ni IO. */
const PURE_PACKAGES = ["domain", "ports", "template-schema", "contracts"];

/**
 * Ponctuation et symboles tolérés en dur dans le JSX (D-9).
 * `allowedStrings` ne compare qu'à l'identique : il n'existe pas de motif pour
 * « un nombre ». C'est sans regret — un nombre affiché se formate selon la locale
 * (1 234,5 en fr, 1,234.5 en en) et doit donc passer par une expression, jamais
 * par du texte JSX en dur.
 */
const ALLOWED_JSX_STRINGS = [
  "·",
  "—",
  "–",
  "-",
  "…",
  ":",
  "/",
  "|",
  "+",
  "%",
  "(",
  ")",
  "[",
  "]",
  ",",
  ".",
  "×",
  "→",
  "←",
  "«",
  "»",
];

/**
 * Un élément = un paquet du monorepo, dans son entier. Le motif désigne le dossier
 * `src` et `partialMatch` (défaut) fait le reste : tout fichier dessous appartient à
 * l'élément, y compris `src/index.ts` — sinon les points d'entrée, justement ceux qui
 * importent, sortiraient du champ de la règle.
 * @param {string} pkg @param {string} dir
 */
const element = (pkg, dir) => ({ type: pkg, pattern: `${dir}/src` });

export default tseslint.config(
  {
    ignores: [
      "**/node_modules/**",
      "**/dist/**",
      "**/build/**",
      "**/coverage/**",
      ".pnpm-store/**",
      // Outillage de session : worktrees des autres tranches (une copie complète du
      // repo), skills, état local. Rien de tout ça n'est du code du produit.
      ".claude/**",
      // Artefacts de design : la source de vérité du modèle, pas du code compilé.
      "**/.context/**",
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["**/*.{ts,tsx,mts,js,mjs}"],
    languageOptions: {
      ecmaVersion: 2023,
      sourceType: "module",
      globals: globals.node,
    },
  },

  // --- Règle des dépendances (.context/10-monorepo-structure.md §2) ---
  {
    files: ["apps/*/src/**/*.{ts,tsx}", "packages/*/src/**/*.{ts,tsx}"],
    plugins: { boundaries },
    settings: {
      "boundaries/root-path": import.meta.dirname,
      "boundaries/dependency-nodes": [
        "import",
        "dynamic-import",
        "require",
        "export",
      ],
      // Tout import `@qualicontrol/*` est décrit comme un module externe, qu'il soit
      // résolvable ou non depuis le paquet courant. Sans ça, la classification
      // dépendrait des symlinks pnpm : une dépendance interdite est justement une
      // dépendance absente du package.json, donc non résolvable, donc invisible.
      "boundaries/flag-as-external": {
        customSourcePatterns: ["@qualicontrol/*"],
      },
      "boundaries/elements": [
        element("app-api", "apps/api"),
        element("app-worker", "apps/worker"),
        element("app-web", "apps/web"),
        element("app-backoffice", "apps/backoffice"),
        element("template-schema", "packages/template-schema"),
        element("domain", "packages/domain"),
        element("ports", "packages/ports"),
        element("infra", "packages/infra"),
        element("contracts", "packages/contracts"),
        element("prompts", "packages/prompts"),
        element("evals", "packages/evals"),
      ],
    },
    rules: {
      "boundaries/dependencies": [
        "error",
        {
          default: "allow",
          // Les dépendances internes sont décrites comme externes (cf. `flag-as-external`) :
          // sans cette option, la règle ne regarderait que les imports relatifs.
          checkAllOrigins: true,
          policies: [
            // — Le graphe interne, une arête par ligne.
            internalGraphPolicy(
              "template-schema",
              [],
              "`template-schema` est la racine du graphe : il ne dépend d'aucun autre paquet du monorepo.",
            ),
            internalGraphPolicy(
              "domain",
              ["template-schema"],
              "`domain` est pur (.context/10 §2) : template-schema et zod, rien d'autre.",
            ),
            internalGraphPolicy(
              "ports",
              ["domain", "template-schema"],
              "`ports` ne connaît que `domain` et `template-schema` — jamais une implémentation.",
            ),
            internalGraphPolicy(
              "contracts",
              ["template-schema"],
              "`contracts` est partagé avec les fronts : il ne tire ni domain, ni ports, ni infra.",
            ),
            internalGraphPolicy(
              "infra",
              ["ports", "domain", "template-schema"],
              "`infra` implémente `ports` : il ne remonte pas vers les apps ni vers `contracts`.",
            ),
            internalGraphPolicy(
              "prompts",
              ["template-schema"],
              "`prompts` porte des fichiers versionnés, pas de la logique applicative.",
            ),
            internalGraphPolicy(
              "evals",
              ["prompts", "domain", "ports", "infra", "template-schema"],
              "`evals` est un harnais hors-ligne : il ne dépend pas des apps.",
            ),
            internalGraphPolicy(
              ["app-web", "app-backoffice"],
              ["contracts", "domain", "template-schema"],
              "Un front parle `contracts` (DTO) et partage `domain` / `template-schema` (évaluateurs, schémas) — jamais `ports` ni `infra`.",
            ),
            internalGraphPolicy(
              ["app-api", "app-worker"],
              [
                "contracts",
                "domain",
                "ports",
                "infra",
                "prompts",
                "template-schema",
              ],
              "Une app serveur orchestre les paquets du monorepo — elle n'importe pas une autre app.",
            ),

            // — Les libs d'infrastructure et le framework applicatif.
            {
              from: { element: { type: "!infra" } },
              disallow: {
                to: {
                  module: { origin: "external", source: INFRA_ONLY_PACKAGES },
                },
              },
              message:
                "Cette lib d'infrastructure n'entre que par `packages/infra`, derrière un port (CLAUDE.md §Architecture).",
            },
            {
              from: { element: { type: PURE_PACKAGES } },
              disallow: {
                to: { module: { origin: "external", source: ["@nestjs/*"] } },
              },
              message:
                "Zéro NestJS hors des apps : ce paquet doit rester testable sans conteneur d'injection.",
            },
          ],
        },
      ],
    },
  },

  // --- Fronts : aucune chaîne de chrome en dur (D-9) ---
  {
    files: ["apps/{web,backoffice}/src/**/*.tsx"],
    plugins: { react },
    languageOptions: {
      globals: globals.browser,
      parserOptions: { ecmaFeatures: { jsx: true } },
    },
    settings: { react: { version: "detect" } },
    rules: {
      "react/jsx-no-literals": [
        "error",
        {
          noStrings: true,
          ignoreProps: true,
          allowedStrings: ALLOWED_JSX_STRINGS,
        },
      ],
    },
  },
);
