import { describe, expect, it } from "vitest";

import { loadEnv } from "./env.js";

/**
 * Fail-fast de forme (D-12). Le loader ne joint aucun service : il valide la
 * présence et la forme, puis rend la main. La disponibilité de Postgres ou de
 * Redis se constate au premier accès réel, tranche par tranche.
 */
const complet = {
  NODE_ENV: "development",
  DATABASE_URL: "postgres://qualicontrol:qualicontrol@localhost:5432/qualicontrol",
  REDIS_URL: "redis://localhost:6379",
  API_PORT: "3000",
};

/** Retire des clés sans destructuration, que la règle no-unused-vars refuse. */
function sans(source: Record<string, string>, ...cles: string[]): Record<string, string> {
  const copie = { ...source };
  for (const cle of cles) {
    delete copie[cle];
  }
  return copie;
}

describe("loadEnv", () => {
  it("accepte un environnement complet et coerce le port en nombre", () => {
    const env = loadEnv(complet);

    expect(env).toEqual({
      NODE_ENV: "development",
      DATABASE_URL: complet.DATABASE_URL,
      REDIS_URL: complet.REDIS_URL,
      API_PORT: 3000,
    });
  });

  it("nomme TOUTES les variables fautives d'un coup, pas seulement la première", () => {
    // Le cas qui motive la DoD : quatre oublis ne doivent pas coûter quatre
    // redémarrages. On retire les deux variables sans valeur par défaut.
    const incomplet = sans(complet, "DATABASE_URL", "REDIS_URL");

    expect(() => loadEnv(incomplet)).toThrowError(
      /DATABASE_URL[\s\S]*REDIS_URL|REDIS_URL[\s\S]*DATABASE_URL/,
    );
  });

  it("rejette une URL malformée en nommant la variable", () => {
    expect(() => loadEnv({ ...complet, DATABASE_URL: "pas-une-url" })).toThrowError(
      /DATABASE_URL/,
    );
  });

  it("applique les valeurs par défaut de NODE_ENV et API_PORT", () => {
    const env = loadEnv(sans(complet, "NODE_ENV", "API_PORT"));

    expect(env.NODE_ENV).toBe("development");
    expect(env.API_PORT).toBe(3000);
  });

  it("refuse un NODE_ENV hors de l'énumération", () => {
    expect(() => loadEnv({ ...complet, NODE_ENV: "staging" })).toThrowError(/NODE_ENV/);
  });
});
