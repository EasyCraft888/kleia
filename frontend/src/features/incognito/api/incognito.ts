import { Events } from "@wailsio/runtime";
import * as IncognitoService from "@/bindings/github.com/easycraft/kleia/internal/adapters/wails/incognitoservice";
import { setSilenced } from "@/shared/logging";

const CHANGED_EVENT = "incognito:changed";

/**
 * Whether a state, as the backend sends it, silences the logger: incognito is
 * on and the Logs switch is in effect. The switches are the ones frozen at
 * activation, so a later change of the settings has no effect until the next
 * activation. Anything malformed keeps the logger on.
 */
export function silencesLogs(state: unknown): boolean {
  if (typeof state !== "object" || state === null) {
    return false;
  }
  const { Active: active, Switches: switches } = state as Record<
    string,
    unknown
  >;
  if (active !== true || typeof switches !== "object" || switches === null) {
    return false;
  }
  return (switches as Record<string, unknown>)["Logs"] === true;
}

/**
 * Keeps the shared logger in step with incognito: reads the current state,
 * then follows `incognito:changed`. Returns the function that stops it.
 */
export function followIncognitoLogs(): () => void {
  const off = Events.On(CHANGED_EVENT, (event) => {
    setSilenced(silencesLogs(event.data));
  });
  IncognitoService.State()
    .then((state) => {
      setSilenced(silencesLogs(state));
    })
    .catch(() => undefined);
  return off;
}

/** The incognito state, as the interface uses it. */
export interface IncognitoState {
  active: boolean;
  /** The switches in effect: the ones frozen at activation. */
  switches: { auditLog: boolean; history: boolean; logs: boolean };
}

export const INACTIVE: IncognitoState = {
  active: false,
  switches: { auditLog: false, history: false, logs: false },
};

/** Reads a state as the backend sends it; anything malformed is "off". */
export function parseState(state: unknown): IncognitoState {
  if (typeof state !== "object" || state === null) {
    return INACTIVE;
  }
  const { Active: active, Switches: raw } = state as Record<string, unknown>;
  if (active !== true || typeof raw !== "object" || raw === null) {
    return INACTIVE;
  }
  const switches = raw as Record<string, unknown>;
  return {
    active: true,
    switches: {
      auditLog: switches["AuditLog"] === true,
      history: switches["History"] === true,
      logs: switches["Logs"] === true,
    },
  };
}

/** The state of the mode now. */
export async function readIncognito(): Promise<IncognitoState> {
  return parseState(await IncognitoService.State());
}

/** Calls listener with every new state; returns the function that stops it. */
export function onIncognitoChanged(
  listener: (state: IncognitoState) => void,
): () => void {
  return Events.On(CHANGED_EVENT, (event) => {
    listener(parseState(event.data));
  });
}

/**
 * Calls listener with the id of the conversation the backend opened when the
 * mode was turned on or off; returns the function that stops it.
 */
export function onCurrentConversation(
  listener: (id: string) => void,
): () => void {
  return Events.On("conversation:current", (event) => {
    if (typeof event.data === "string") {
      listener(event.data);
    }
  });
}

export async function setIncognito(on: boolean): Promise<void> {
  await (on ? IncognitoService.Activate() : IncognitoService.Deactivate());
}
