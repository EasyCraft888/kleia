import { useTranslation } from "@/shared/i18n";
import { Label } from "@/shared/ui/label";
import { Switch } from "@/shared/ui/switch";
import type { IncognitoView } from "../api/settings";

const SWITCHES = ["auditLog", "history", "logs"] as const;

export interface IncognitoSectionProps {
  incognito: IncognitoView;
  onSave: (v: IncognitoView) => Promise<boolean>;
}

/** The three switches of the incognito mode (ADR 0030). */
export function IncognitoSection({ incognito, onSave }: IncognitoSectionProps) {
  const { t } = useTranslation();
  return (
    <div className="flex max-w-lg flex-col gap-4">
      <p className="text-muted-foreground">{t("settings.incognito.note")}</p>
      {SWITCHES.map((name) => (
        <div key={name} className="flex items-start gap-3">
          <div className="flex-1">
            <Label htmlFor={`settings-incognito-${name}`}>
              {t(`settings.incognito.${name}`)}
            </Label>
            <p
              id={`settings-incognito-${name}-hint`}
              className="text-[12px] text-muted-foreground"
            >
              {t(`settings.incognito.${name}Hint`)}
            </p>
          </div>
          <Switch
            id={`settings-incognito-${name}`}
            aria-describedby={`settings-incognito-${name}-hint`}
            checked={incognito[name]}
            onCheckedChange={(on) => {
              void onSave({ ...incognito, [name]: on });
            }}
          />
        </div>
      ))}
    </div>
  );
}
