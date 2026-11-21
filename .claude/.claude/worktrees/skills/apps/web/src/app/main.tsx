import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { I18nProvider } from "../shared/i18n";
import { App } from "./App";
import { catalogs } from "./i18n";

const root = document.getElementById("root");
if (!root) {
  throw new Error("élément #root introuvable");
}

createRoot(root).render(
  <StrictMode>
    <I18nProvider catalogs={catalogs}>
      <App />
    </I18nProvider>
  </StrictMode>,
);
