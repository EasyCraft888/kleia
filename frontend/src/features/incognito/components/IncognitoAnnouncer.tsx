import { useEffect, useState } from "react";
import { useTranslation } from "@/shared/i18n";
import { onIncognitoChanged } from "../api/incognito";

/**
 * A polite live region, always mounted so screen readers hear every change:
 * "Incognito is on/off. A new conversation started."
 */
export function IncognitoAnnouncer() {
  const { t } = useTranslation();
  const [active, setActive] = useState<boolean | undefined>(undefined);
  useEffect(
    () =>
      onIncognitoChanged((state) => {
        setActive(state.active);
      }),
    [],
  );
  let message = "";
  if (active !== undefined) {
    message = t(active ? "incognito.announceOn" : "incognito.announceOff");
  }
  return (
    <div
      role="status"
      aria-live="polite"
      aria-label={t("incognito.announcements")}
      className="sr-only"
    >
      {message}
    </div>
  );
}
