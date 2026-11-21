// Test de la règle de frontières elle-même.
//
// La DoD de T0-2 dit : « un import interdit ajouté volontairement fait échouer
// `pnpm lint` ». Ce script l'exécute au lieu de le raconter — il relit les fixtures
// `*.lint-fixture.ts(x)` avec la config ESLint du repo et vérifie que chacune
// produit (ou non) l'erreur attendue. Une règle désactivée par mégarde, un motif
// micromatch cassé, un `boundaries/elements` mal réglé : la garde vire au rouge.
//
// Elles sont exclues de `pnpm lint` (`--ignore-pattern`) et de `pnpm typecheck`
// (`exclude` des tsconfig) : ce sont des violations volontaires, pas de la dette.

import { ESLint } from "eslint";

/** @typedef {{ file: string, rule: string | null, why: string }} Case */

/** @type {Case[]} */
const CASES = [
  {
    file: "packages/domain/src/imports-ports.lint-fixture.ts",
    rule: "boundaries/dependencies",
    why: "domain ne dépend que de template-schema",
  },
  {
    file: "packages/domain/src/imports-nestjs.lint-fixture.ts",
    rule: "boundaries/dependencies",
    why: "aucun framework applicatif dans un paquet pur",
  },
  {
    file: "packages/ports/src/imports-drizzle.lint-fixture.ts",
    rule: "boundaries/dependencies",
    why: "drizzle n'entre que par packages/infra",
  },
  {
    file: "apps/web/src/features/imports-infra.lint-fixture.ts",
    rule: "boundaries/dependencies",
    why: "un front ne touche pas l'infra",
  },
  {
    file: "apps/web/src/features/hardcoded-chrome.lint-fixture.tsx",
    rule: "react/jsx-no-literals",
    why: "chrome en dur dans apps/web (D-9)",
  },
  {
    file: "apps/backoffice/src/features/hardcoded-chrome.lint-fixture.tsx",
    rule: "react/jsx-no-literals",
    why: "chrome en dur dans apps/backoffice (D-9)",
  },
  {
    file: "packages/domain/src/imports-template-schema.lint-fixture.ts",
    rule: null,
    why: "dépendance légitime de domain",
  },
  {
    file: "packages/infra/src/imports-drizzle.lint-fixture.ts",
    rule: null,
    why: "drizzle est chez lui dans packages/infra",
  },
  {
    file: "apps/web/src/translated-chrome.lint-fixture.tsx",
    rule: null,
    why: "chrome passé par t()",
  },
  {
    file: "apps/backoffice/src/translated-chrome.lint-fixture.tsx",
    rule: null,
    why: "chrome passé par t()",
  },
];

const eslint = new ESLint();
/** @type {string[]} */
const failures = [];

for (const testCase of CASES) {
  const [result] = await eslint.lintFiles([testCase.file]);
  const errors = (result?.messages ?? []).filter(
    (message) => message.severity === 2,
  );
  const rules = errors.map((message) => message.ruleId);

  if (testCase.rule === null) {
    if (errors.length > 0) {
      failures.push(
        `${testCase.file}\n    attendu : aucune erreur (${testCase.why})\n    obtenu  : ${describe(errors)}`,
      );
    }
    continue;
  }

  if (!rules.includes(testCase.rule)) {
    failures.push(
      `${testCase.file}\n    attendu : ${testCase.rule} (${testCase.why})\n    obtenu  : ${errors.length === 0 ? "aucune erreur" : describe(errors)}`,
    );
  }
}

/** @param {{ ruleId: string | null, message: string }[]} errors */
function describe(errors) {
  return errors
    .map((error) => `${error.ruleId ?? "(sans règle)"} — ${error.message}`)
    .join("\n              ");
}

if (failures.length > 0) {
  console.error(
    `lint-guard : ${failures.length} garde-fou(s) en défaut\n\n  ${failures.join("\n\n  ")}\n`,
  );
  process.exit(1);
}

console.log(`lint-guard : ${CASES.length} garde-fous vérifiés`);
