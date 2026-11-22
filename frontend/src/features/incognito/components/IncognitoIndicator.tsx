import { Ghost } from "lucide-react";
import { useEffect } from "react";
import { useTranslation } from "@/shared/i18n";
import { useIncognito } from "../model/useIncognito";

const SWITCHES = ["auditLog", "history", "logs"] as const;

/**
 * The window chrome of incognito: marks the document while the mode is on and
 * shows the switches in effect. It renders nothing when incognito is off.
 */
export function IncognitoIndicator() {
  const { t } = useTranslation();
  const { active, switches } = useIncognito();
  useEffect(() => {
    if (!active) {
      return undefined;
    }
    document.documentElement.classList.add("incognito");
    return () => {
      document.documentElement.classList.remove("incognito");
    };
  }, [active]);
  if (!active) {
    return null;
  }
  const inEffect = SWITCHES.filter((s) => switches[s]);
  return (
    <section
      aria-label={t("incognito.indicator")}
      className="flex flex-none items-center gap-3 bg-incognito px-4 py-1 text-[12px] text-incognito-foreground"
    >
      <Ghost aria-hidden className="size-3.5" />
      <p className="font-semibold">{t("incognito.on")}</p>
      <ul className="flex flex-wrap gap-x-3">
        {inEffect.map((s) => (
          <li key={s}>{t(`incognito.switch.${s}`)}</li>
        ))}
      </ul>
    </section>
  );
}
