/** One printer's strip, as the module stores it (internal/store). */
export interface Strip {
  device_id: string;
  /** Number of the controller option, controller_1 to controller_8. */
  controller: number;
  leds: number;
  /** Index of the printer's first LED on its controller, from 0. */
  first: number;
  /** Dark LEDs between two slots. */
  gap: number;
  /** Slot 1 sits at the far end of the strip. */
  reverse: boolean;
}

/** What GET /setup answers. */
export interface Setup {
  /** Controllers set in the options. Their addresses stay on the server. */
  controllers: number[];
  /**
   * Controllers whose address in the options is not usable, with why. Their
   * strips stay dark until the option is fixed; the others keep working.
   */
  refused: Refused[];
  slots: number;
  /** Strips of the printers this person may observe. */
  printers: Strip[];
  /** Strips of printers removed from Prusa Connect. */
  orphans: number;
}

/** Why a controller address is not usable (internal/wled Problem). */
export type Problem = 'not_address' | 'scheme' | 'user' | 'host' | 'port' | 'path' | 'query';

/** A controller whose address in the options is not usable. */
export interface Refused {
  controller: number;
  problem: Problem;
}

/** The problem of controller n, when its address is not usable. */
export const refusedOf = (setup: Setup, n: number): Problem | undefined =>
  (setup.refused ?? []).find((r) => r.controller === n)?.problem;

/** What a strip did last, from GET /printers. */
export interface StripStatus {
  reachable: boolean;
  error?: string;
  active: number;
  busy: boolean;
}

/** A printer this person may observe, from GET /printers. */
export interface Printer {
  id: string;
  name: string;
  model?: string;
  connected: boolean;
  mmu: boolean;
  active: number;
  busy: boolean;
  strip?: StripStatus;
}

// The app loads this bundle from /api/v1/modules/<namespace>/ui/ui/index.js and
// the module's routes are under /api/v1/modules/<namespace>/.
const moduleBase = ((): string => {
  const path = new URL(import.meta.url).pathname;
  const cut = path.indexOf('/ui/');

  return cut > 0 ? path.slice(0, cut) : path.replace(/\/[^/]*$/, '');
})();

/** A refusal from the module, with its own message when it sent one. */
export class RouteError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

const ask = async (
  path: string,
  init: RequestInit = {},
): Promise<Response> => {
  const response = await fetch(`${moduleBase}${path}`, {
    credentials: 'same-origin',
    ...init,
    headers: init.body ? { 'Content-Type': 'application/json' } : {},
  });
  if (response.ok) return response;

  let message = `HTTP ${response.status}`;
  try {
    const body = (await response.json()) as { error?: unknown };
    if (typeof body.error === 'string' && body.error !== '') message = body.error;
  } catch {
    // No JSON body: keep the status.
  }
  throw new RouteError(response.status, message);
};

export const readSetup = async (signal?: AbortSignal): Promise<Setup> =>
  (await (await ask('/setup', { signal: signal ?? null })).json()) as Setup;

export const readPrinters = async (signal?: AbortSignal): Promise<Printer[]> =>
  (await (await ask('/printers', { signal: signal ?? null })).json()) as Printer[];

/** Sets the strip of one printer. */
export const saveStrip = async (strip: Strip): Promise<Setup> =>
  (await (
    await ask(`/printers/${encodeURIComponent(strip.device_id)}`, {
      method: 'PUT',
      body: JSON.stringify(strip),
    })
  ).json()) as Setup;

/** Removes the strip of one printer; it goes dark. */
export const removeStrip = async (deviceId: string): Promise<Setup> =>
  (await (
    await ask(`/printers/${encodeURIComponent(deviceId)}`, { method: 'DELETE' })
  ).json()) as Setup;

/** Removes the strips of printers removed from Prusa Connect. */
export const removeOrphans = async (): Promise<Setup> =>
  (await (await ask('/orphans', { method: 'DELETE' })).json()) as Setup;

/** Lights one slot of a saved strip for a few seconds. */
export const testSlot = async (deviceId: string, slot: number): Promise<void> => {
  await ask('/test', {
    method: 'POST',
    body: JSON.stringify({ device_id: deviceId, slot }),
  });
};

/** A ready layout for a common strip. */
export interface Preset {
  key: string;
  leds: number;
  gap: number;
}

/** 144 LEDs per metre, the strips in docs/hardware.md. */
export const presets: Preset[] = [
  { key: 'preset.cm42', leds: 60, gap: 0 },
  { key: 'preset.cm52', leds: 75, gap: 0 },
  { key: 'preset.cm42gap', leds: 60, gap: 2 },
];

/** One stretch of the strip, in the order it runs from the controller. */
export interface Segment {
  /** Slot number, 1 to slots, or 0 for a dark gap. */
  slot: number;
  width: number;
}

/**
 * The strip as the module cuts it (internal/layout): the lit LEDs shared out
 * among the slots, the first slots one LED wider when they do not divide
 * evenly, a dark gap between two slots, and slot 1 at the far end when
 * reversed. Undefined when the layout is invalid.
 */
export const cut = (
  strip: Pick<Strip, 'leds' | 'gap' | 'reverse'>,
  slots: number,
): Segment[] | undefined => {
  const { leds, gap } = strip;
  if (!Number.isInteger(leds) || !Number.isInteger(gap)) return undefined;
  if (leds < 1 || leds > 1000 || gap < 0) return undefined;
  const lit = leds - gap * (slots - 1);
  if (lit < slots) return undefined;

  const each = Math.floor(lit / slots);
  const extra = lit % slots;
  const out: Segment[] = [];
  for (let i = 0; i < slots; i++) {
    if (i > 0 && gap > 0) out.push({ slot: 0, width: gap });
    out.push({
      slot: strip.reverse ? slots - i : i + 1,
      width: each + (i < extra ? 1 : 0),
    });
  }

  return out;
};
