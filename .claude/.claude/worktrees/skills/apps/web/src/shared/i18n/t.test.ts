import { describe, expect, it } from "vitest";
import { en } from "../../app/locales/en";
import { fr } from "../../app/locales/fr";
import { t } from "./t";

describe("t", () => {
  it("retourne app.title en FR", () => {
    expect(t(fr, "app.title")).toBe("QualiControl");
  });

  it("retourne app.title en EN", () => {
    expect(t(en, "app.title")).toBe("QualiControl");
  });
});
