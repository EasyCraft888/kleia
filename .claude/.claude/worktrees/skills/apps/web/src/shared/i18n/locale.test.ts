import { describe, expect, it } from "vitest";
import { resolveLocale } from "./locale";

describe("resolveLocale", () => {
  it("préfère la valeur persistée", () => {
    expect(
      resolveLocale({ stored: "en", navigatorLanguage: "fr-FR" }),
    ).toBe("en");
  });

  it("utilise navigator.language si rien n'est persisté", () => {
    expect(
      resolveLocale({ stored: null, navigatorLanguage: "en-GB" }),
    ).toBe("en");
  });

  it("retombe sur fr par défaut", () => {
    expect(
      resolveLocale({ stored: null, navigatorLanguage: "de-DE" }),
    ).toBe("fr");
  });
});
