// The module's routes, as the Bed Guard tab calls them. Every route asks
// for one printer (?device=); the module answers 403 for a person who may
// not observe it, or not operate it for a change.

/** A part of the picture in percent. */
export interface Region {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** What one comparison found. */
export interface Result {
  /** Share of the bed that differs, in percent. */
  changed: number;
  /** Differing cells row by row, grid_w × grid_h. */
  cells: boolean[];
  grid_w: number;
  grid_h: number;
  pass: boolean;
}

/** One check of the bed. */
export interface Check {
  at: string;
  trigger: 'print' | 'test';
  file?: string;
  result?: Result;
  outcome: 'pass' | 'fail' | 'skipped' | 'error' | 'waiting';
  /** Bed height when the frames were taken, and of the reference. */
  z?: number;
  ref_z?: number;
  done: 'nothing' | 'warned' | 'paused';
  message?: string;
}

/** What GET /status answers for one printer. */
export interface Status {
  configured: boolean;
  watched: boolean;
  action: 'off' | 'warn' | 'pause';
  region: Region;
  tolerance: number;
  reference: boolean;
  /** Bed height the reference was taken at, when the printer reported one. */
  reference_z?: number;
  last?: Check;
  can_pause: boolean;
  problem?: string;
}

// The app loads this bundle from /api/v1/modules/<namespace>/ui/ui/index.js
// and the module's routes are under /api/v1/modules/<namespace>/.
const moduleBase = ((): string => {
  const path = new URL(import.meta.url).pathname;
  const cut = path.indexOf('/ui/');

  return cut > 0 ? path.slice(0, cut) : path.replace(/\/[^/]*$/, '');
})();

const route = (path: string, deviceId: string, extra = ''): string =>
  `${moduleBase}${path}?device=${encodeURIComponent(deviceId)}${extra}`;

/** Reads the error text a route answers, or the status code. */
const failure = async (response: Response): Promise<Error> => {
  try {
    const body = (await response.json()) as { error?: string };
    if (body.error) return new Error(body.error);
  } catch {
    // Not JSON: fall through to the status code.
  }

  return new Error(`HTTP ${response.status}`);
};

const ask = async (path: string, deviceId: string, method = 'GET', signal?: AbortSignal): Promise<Response> => {
  const response = await fetch(route(path, deviceId), {
    method,
    credentials: 'same-origin',
    signal: signal ?? null,
  });
  if (!response.ok) throw await failure(response);

  return response;
};

export const readStatus = async (deviceId: string, signal?: AbortSignal): Promise<Status> =>
  (await (await ask('/status', deviceId, 'GET', signal)).json()) as Status;

export const takeReference = async (deviceId: string): Promise<Status> =>
  (await (await ask('/reference', deviceId, 'POST')).json()) as Status;

export const removeReference = async (deviceId: string): Promise<Status> =>
  (await (await ask('/reference', deviceId, 'DELETE')).json()) as Status;

export const testNow = async (deviceId: string): Promise<Check> =>
  (await (await ask('/test', deviceId, 'POST')).json()) as Check;

/** The address of a stored picture; stamp keeps the browser from caching it. */
export const pictureUrl = (deviceId: string, which: 'reference' | 'last', stamp: number): string =>
  route('/picture', deviceId, `&which=${which}&t=${stamp}`);
