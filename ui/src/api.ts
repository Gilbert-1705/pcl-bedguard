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
  /** Only the sheet was compared, not the whole region. */
  on_sheet?: boolean;
  pass: boolean;
}

/** The sheets whose print the module reads. */
export type SheetType = 'smooth' | 'textured' | 'satin' | 'pp' | 'pa';

/** Where a purge line was found: its ends in percent of the picture. */
export interface PurgeMark {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
}

/** A part of something small on the sheet, in percent of the picture. */
export type ScrapMark = Region;

/** One picture that may become a reference. */
export interface Look {
  at: string;
  z?: number;
  type?: SheetType;
  /** The bed matches a reference already; sheet is its name. */
  known: boolean;
  sheet?: string;
  /** Something that looks like the purge line of an earlier print. */
  purge?: PurgeMark;
  /** Something small that no reference shows. */
  scraps?: ScrapMark[];
}

/** One stored reference picture. */
export interface Reference {
  id: string;
  /** The sheet it shows; empty for one taken before 0.1.1. */
  name: string;
  /** Bed height it was taken at, when the printer reported one. */
  z?: number;
  at: string;
  /** What the print of the sheet says; absent when it cannot be read. */
  type?: SheetType;
}

/** What the material check of a print start found. */
export interface MaterialCheck {
  verdict: 'risk' | 'some' | 'fine' | 'unknown';
  sheet?: SheetType;
  materials?: string[];
  problem?: string;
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
  /** The sheet that matched; sheet_sure is absent when another looks alike. */
  sheet?: string;
  sheet_sure?: boolean;
  /** What the print of the sheet says, also when nothing matched. */
  type?: SheetType;
  /** The purge line of an earlier print lies on the sheet. */
  purge?: PurgeMark;
  /** Something small that no reference shows lies on the sheet. */
  scraps?: ScrapMark[];
  /** Only at a print start, and only when the setting is on. */
  material?: MaterialCheck;
  done: 'nothing' | 'warned' | 'paused';
  message?: string;
}

/** What GET /status answers for one printer. */
export interface Status {
  configured: boolean;
  watched: boolean;
  action: 'off' | 'warn' | 'pause';
  region: Region;
  /** Outline of the sheet, in percent of the picture; absent when nothing is compared only there. */
  sheet?: [number, number][][];
  /** Ids of the references that are compared only on the sheet. */
  on_sheet?: string[];
  tolerance: number;
  material_check: boolean;
  references: Reference[];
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

const ask = async (
  path: string,
  deviceId: string,
  method = 'GET',
  signal?: AbortSignal,
  extra = '',
): Promise<Response> => {
  const response = await fetch(route(path, deviceId, extra), {
    method,
    credentials: 'same-origin',
    signal: signal ?? null,
  });
  if (!response.ok) throw await failure(response);

  return response;
};

export const readStatus = async (deviceId: string, signal?: AbortSignal): Promise<Status> =>
  (await (await ask('/status', deviceId, 'GET', signal)).json()) as Status;

/** Takes a picture now and says what is on it; nothing becomes a reference yet. */
export const look = async (deviceId: string): Promise<Look> =>
  (await (await ask('/look', deviceId, 'POST')).json()) as Look;

/** Gives all pictures of the sheet `from` the name `to`. */
export const renameSheet = async (deviceId: string, from: string, to: string): Promise<Status> =>
  (await (
    await ask(
      '/rename',
      deviceId,
      'POST',
      undefined,
      `&from=${encodeURIComponent(from)}&to=${encodeURIComponent(to)}`,
    )
  ).json()) as Status;

/** Stores the picture of the look or check seen at `at` as a reference of the sheet name. */
export const keepPicture = async (deviceId: string, name: string, at: string): Promise<Status> =>
  (await (
    await ask(
      '/reference',
      deviceId,
      'POST',
      undefined,
      `&name=${encodeURIComponent(name)}&check=${encodeURIComponent(at)}`,
    )
  ).json()) as Status;

export const removeReference = async (deviceId: string, id: string): Promise<Status> =>
  (await (
    await ask('/reference', deviceId, 'DELETE', undefined, `&id=${encodeURIComponent(id)}`)
  ).json()) as Status;

export const testNow = async (deviceId: string): Promise<Check> =>
  (await (await ask('/test', deviceId, 'POST')).json()) as Check;

/** The address of the last checked frame, or of the last look; stamp keeps the browser from caching it. */
export const pictureUrl = (deviceId: string, which: 'last' | 'next', stamp: number | string): string =>
  route('/picture', deviceId, `&which=${which}&t=${encodeURIComponent(stamp)}`);

/** The address of a reference picture. */
export const referencePictureUrl = (deviceId: string, id: string): string =>
  route('/picture', deviceId, `&which=reference&id=${encodeURIComponent(id)}`);
