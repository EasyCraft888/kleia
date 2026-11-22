import { Ghost } from "lucide-react";
import { useTranslation } from "@/shared/i18n";
import { Button } from "@/shared/ui/button";
import { cn } from "@/shared/lib/cn";
import { useIncognito } from "../model/useIncognito";

/** Turns incognito on or off from the conversation header. */
export function IncognitoControl() {
  const { t } = useTranslation();
  const { active, activate, deactivate } = useIncognito();
  return (
    <>
      <Button
        variant="ghost"
        size="icon"
        aria-label={t("incognito.control")}
        aria-pressed={active}
        aria-describedby="incognito-control-hint"
        className={cn("text-primary", active && "bg-selected")}
        onClick={active ? deactivate : activate}
      >
        <Ghost aria-hidden className="size-4" />
      </Button>
      <span id="incognito-control-hint" className="sr-only">
        {t("incognito.controlHint")}
      </span>
    </>
  );
}
