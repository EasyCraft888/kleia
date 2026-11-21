import { useI18n } from "../shared/i18n";
import type { Messages } from "./i18n";

export function App() {
  const { t } = useI18n<Messages>();
  return <h1>{t("app.title")}</h1>;
}
