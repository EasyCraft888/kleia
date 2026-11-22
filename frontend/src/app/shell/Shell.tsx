import { PanelRight } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "@/shared/i18n";
import { Button } from "@/shared/ui/button";
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@/shared/ui/resizable";

export interface ShellProps {
  sidebar: ReactNode;
  /** Conversation header content (title, model selector, usage). */
  header?: ReactNode;
  /** Central area. */
  children: ReactNode;
  /** Right panel, or undefined when it is closed. */
  panel?: ReactNode;
  onOpenPanel: () => void;
  /** Shown above everything, on every screen (the incognito indicator). */
  banner?: ReactNode;
}

/**
 * Application frame: sidebar, central area, resizable right panel (not a
 * Sheet: it never covers the conversation). Column headers are 52px.
 */
export function Shell({
  sidebar,
  header,
  children,
  panel,
  onOpenPanel,
  banner,
}: ShellProps) {
  const { t } = useTranslation();
  const open = panel !== undefined;
  return (
    <div className="flex h-full min-h-0 flex-col bg-background text-foreground">
      {banner}
      <div className="flex min-h-0 flex-1">
        {sidebar}
        <ResizablePanelGroup
          orientation="horizontal"
          className="min-w-0 flex-1"
        >
          <ResizablePanel id="conversation" minSize={360}>
            <main className="flex h-full min-w-0 flex-col">
              <div className="flex h-[52px] flex-none items-center gap-3 border-b pr-3 pl-5">
                {header}
                {!open && (
                  <Button
                    variant="ghost"
                    size="icon"
                    aria-label={t("shell.sidePanel")}
                    className="text-primary"
                    onClick={onOpenPanel}
                  >
                    <PanelRight aria-hidden className="size-4" />
                  </Button>
                )}
              </div>
              <div className="min-h-0 flex-1">{children}</div>
            </main>
          </ResizablePanel>
          {open && (
            <>
              <ResizableHandle aria-label={t("shell.resizePanel")} />
              <ResizablePanel
                id="side-panel"
                defaultSize={360}
                minSize={280}
                maxSize={640}
              >
                {panel}
              </ResizablePanel>
            </>
          )}
        </ResizablePanelGroup>
      </div>
    </div>
  );
}
