// What the settings page reads from the extension's own instance and writes
// back. The write replaces the whole declaration, so everything the page does
// not show is sent back as it was read: a credential comes as a marker that
// the core reads as "keep the stored one". The core checks who may write.

export type Action = 'off' | 'warn' | 'pause';

export const ACTIONS: readonly Action[] = ['off', 'warn', 'pause'];

/** The limits of the numbers, as settings.go refuses anything beyond them. */
export const LIMITS = {
  tolerance: { min: 0, max: 50, fallback: 2 },
  sensitivity: { min: 1, max: 100, fallback: 50 },
  frames: { min: 1, max: 10, fallback: 4 },
} as const;

export type NumberKey = keyof typeof LIMITS;

export interface Draft {
  action: Action;
  /** The setting as stored: a name, an id or empty. */
  printer: string;
  material_check: boolean;
  tolerance: number;
  sensitivity: number;
  frames: number;
}

/** The parts of a printer the page needs. */
export interface Printer {
  id: string;
  name: string;
}

type Config = Readonly<Record<string, unknown>>;

const DEFAULTS: Draft = {
  action: 'warn',
  printer: '',
  material_check: true,
  tolerance: LIMITS.tolerance.fallback,
  sensitivity: LIMITS.sensitivity.fallback,
  frames: LIMITS.frames.fallback,
};

const numberOf = (config: Config, key: NumberKey): number => {
  const value = config[key];

  return typeof value === 'number' && Number.isInteger(value) ? value : LIMITS[key].fallback;
};

/** What the page shows for a stored configuration; a missing key is its default. */
export const draftOf = (config: Config): Draft => {
  const action = String(config['action'] ?? '').trim().toLowerCase();

  return {
    action: ACTIONS.find((a) => a === action) ?? DEFAULTS.action,
    printer: typeof config['printer'] === 'string' ? config['printer'] : DEFAULTS.printer,
    material_check:
      typeof config['material_check'] === 'boolean' ? config['material_check'] : DEFAULTS.material_check,
    tolerance: numberOf(config, 'tolerance'),
    sensitivity: numberOf(config, 'sensitivity'),
    frames: numberOf(config, 'frames'),
  };
};

/** Whether every value of the draft is one the extension takes. */
export const valid = (draft: Draft): boolean =>
  ACTIONS.includes(draft.action) &&
  (Object.keys(LIMITS) as NumberKey[]).every(
    (key) =>
      Number.isInteger(draft[key]) && draft[key] >= LIMITS[key].min && draft[key] <= LIMITS[key].max,
  );

/**
 * The configuration to write: the stored one with only the changed settings
 * replaced. A setting that was never stored and is at its default stays out.
 */
export const configOf = (stored: Config, draft: Draft): Record<string, unknown> => {
  const before = draftOf(stored);
  const next: Record<string, unknown> = { ...stored };

  for (const key of Object.keys(DEFAULTS) as (keyof Draft)[]) {
    if (draft[key] !== before[key]) next[key] = draft[key];
  }

  return next;
};

/** Whether the draft changes anything. */
export const changed = (stored: Config, draft: Draft): boolean => {
  const before = draftOf(stored);

  return (Object.keys(DEFAULTS) as (keyof Draft)[]).some((key) => draft[key] !== before[key]);
};

/** The printer a stored setting names, the way guard.go finds it. */
export const printerOf = (setting: string, printers: readonly Printer[]): Printer | undefined => {
  const wanted = setting.trim();
  if (wanted === '') return printers.length === 1 ? printers[0] : undefined;

  // An exact ID comes before every name, which anyone may choose freely.
  const exact = printers.find((p) => p.id === wanted);
  if (exact) return exact;

  const found = printers.filter((p) => p.name.trim().toLowerCase() === wanted.toLowerCase());

  // Two printers of that name: the extension refuses to choose, too.
  return found.length === 1 ? found[0] : undefined;
};

/** The value of the choice "the only printer"; an empty one a select cannot hold. */
export const ONLY = 'only';

export interface Choice {
  value: string;
  /** The printer, or undefined for the only one and for one that is not there. */
  printer?: Printer;
}

/** The choices for the printer and the chosen one. */
export const printerChoices = (
  setting: string,
  printers: readonly Printer[],
): { choices: Choice[]; chosen: string } => {
  const choices: Choice[] = [
    { value: ONLY },
    ...printers.map((printer) => ({ value: printer.id, printer })),
  ];
  if (setting.trim() === '') return { choices, chosen: ONLY };

  const found = printerOf(setting, printers);
  if (found) return { choices, chosen: found.id };

  // A printer that is gone, or that this person may not see, stays chosen.
  return { choices: [...choices, { value: setting }], chosen: setting };
};
