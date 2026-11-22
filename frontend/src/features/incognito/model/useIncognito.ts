import { useCallback, useEffect, useRef, useState } from "react";
import { logger } from "@/shared/logging";
import {
  INACTIVE,
  onCurrentConversation,
  onIncognitoChanged,
  readIncognito,
  setIncognito,
} from "../api/incognito";
import type { IncognitoState } from "../api/incognito";

export interface IncognitoControls extends IncognitoState {
  activate: () => void;
  deactivate: () => void;
}

/**
 * The incognito mode: reads its state, then follows `incognito:changed`.
 * The switches are the ones frozen at activation, never the settings.
 */
export function useIncognito(): IncognitoControls {
  const [state, setState] = useState<IncognitoState>(INACTIVE);
  useEffect(() => {
    let changed = false;
    const off = onIncognitoChanged((next) => {
      changed = true;
      setState(next);
    });
    readIncognito()
      .then((now) => {
        if (!changed) {
          setState(now);
        }
      })
      .catch(() => undefined);
    return off;
  }, []);
  const turn = useCallback((on: boolean) => {
    setIncognito(on).catch((error: unknown) => {
      logger.error("incognito:", error);
    });
  }, []);
  const activate = useCallback(() => {
    turn(true);
  }, [turn]);
  const deactivate = useCallback(() => {
    turn(false);
  }, [turn]);
  return { ...state, activate, deactivate };
}

/** Calls onChange with the conversation the backend made current. */
export function useFollowCurrentConversation(
  onChange: (id: string) => void,
): void {
  const latest = useRef(onChange);
  useEffect(() => {
    latest.current = onChange;
  });
  useEffect(
    () =>
      onCurrentConversation((id) => {
        latest.current(id);
      }),
    [],
  );
}
