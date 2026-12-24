// Brings the bed to the height at which a print start is checked, before a
// reference is taken. The commands go out from the browser under the name and
// the rights of the person who pressed the button; the module's own process
// moves nothing.
//
// The start G-code Prusa ships for the CORE One homes all axes (G28) and then
// waits for the bed temperature at Z 40, with the head where G28 left it. The
// same two steps put the camera's view where a print start will have it.
//
// The core has only a relative Z move and does not say whether an axis is
// homed. So this homes first, and after that moves the bed only down, away
// from the nozzle, and never further than the target height. Whatever height
// the printer reports, no move from here can press the bed against the head.

/** Bed height at which the CORE One waits while the bed heats up, in mm. */
export const CHECK_HEIGHT_MM = 40;

const HOME = 'core.command.home';
const MOVE_Z = 'core.command.move_z';
/** The feedrate the core's own controls use for Z, in mm/min. */
const Z_FEEDRATE = 600;

/** The same tolerance as the module's check (height.go), in mm. */
const TOLERANCE_MM = 1;
/** Readings this close to each other count as standing still, in mm. */
const STILL_MM = 0.05;
const POLL_MS = 1_000;
/** How long the height has to stay the same. */
const STEADY_MS = 5_000;
/** After this long a height that never changed is taken as the homed one. */
const UNCHANGED_MS = 45_000;
const HOMING_LIMIT_MS = 4 * 60_000;
const MOVE_LIMIT_MS = 60_000;
const MAX_MOVES = 3;

/** The states with nothing running on the printer, as in the core's controls. */
const RESTING: ReadonlySet<string> = new Set(['IDLE', 'READY', 'FINISHED', 'STOPPED']);

export interface Reading {
  state: string | undefined;
  /** Bed height, when the printer reports one. */
  z: number | undefined;
}

export interface Answer {
  ok: boolean;
  machine_reason?: string | undefined;
  fault_code?: string | undefined;
}

export interface Machine {
  read: (signal: AbortSignal) => Promise<Reading>;
  send: (verb: string, args: Record<string, string> | undefined, signal: AbortSignal) => Promise<Answer>;
  now: () => number;
  sleep: (ms: number, signal: AbortSignal) => Promise<void>;
}

export type Phase = 'homing' | 'moving';
export type PositionProblem = 'notResting' | 'refused' | 'interrupted' | 'homingTimeout' | 'moveTimeout';

export class PositionError extends Error {
  readonly problem: PositionProblem;

  constructor(problem: PositionProblem, detail = '') {
    super(detail);
    this.name = 'PositionError';
    this.problem = problem;
  }
}

/**
 * Whether the automatic drive is offered: the CORE One only. Other models wait
 * at another height or with the head elsewhere (CORE One L: Z 20).
 */
export const drivesItself = (model: string): boolean => {
  const name = model.toLowerCase().replace(/[^a-z0-9]/g, '');

  return name === 'coreone' || name === 'prusacoreone';
};

const isResting = (state: string | undefined): boolean => state !== undefined && RESTING.has(state);

const send = async (
  machine: Machine,
  signal: AbortSignal,
  verb: string,
  args?: Record<string, string>,
): Promise<void> => {
  signal.throwIfAborted();
  const answer = await machine.send(verb, args, signal);
  if (!answer.ok) throw new PositionError('refused', answer.machine_reason ?? answer.fault_code ?? '');
};

/** Waits until the printer rests with the bed standing still where accept takes it. */
const settle = async (
  machine: Machine,
  signal: AbortSignal,
  limit: number,
  problem: PositionProblem,
  accept: (z: number, waited: number) => boolean,
): Promise<number> => {
  const start = machine.now();
  let held: { z: number; since: number } | undefined;

  for (;;) {
    await machine.sleep(POLL_MS, signal);
    signal.throwIfAborted();
    const { state, z } = await machine.read(signal);
    const now = machine.now();

    // BUSY is the printer at work on the command. Anything else, such as a
    // print somebody started or a question on the display, ends the drive.
    if (state !== 'BUSY' && !isResting(state)) throw new PositionError('interrupted', state ?? '');

    if (state === 'BUSY' || z === undefined || !accept(z, now - start)) {
      held = undefined;
    } else if (held === undefined || Math.abs(held.z - z) > STILL_MM) {
      held = { z, since: now };
    } else if (now - held.since >= STEADY_MS) {
      return z;
    }

    if (now - start > limit) throw new PositionError(problem);
  }
};

/** Homes the printer and lowers the bed to CHECK_HEIGHT_MM. Answers the height reached. */
export const driveToCheckHeight = async (
  machine: Machine,
  signal: AbortSignal,
  onPhase: (phase: Phase) => void,
): Promise<number> => {
  const before = await machine.read(signal);
  if (!isResting(before.state)) throw new PositionError('notResting', before.state ?? '');

  onPhase('homing');
  await send(machine, signal, HOME);

  // The first readings can still be from before the command. A height above
  // the target is never the homed one; one that did not change is believed
  // only after a while.
  let z = await settle(
    machine,
    signal,
    HOMING_LIMIT_MS,
    'homingTimeout',
    (now, waited) =>
      now >= 0 &&
      now <= CHECK_HEIGHT_MM &&
      (before.z === undefined || Math.abs(now - before.z) > TOLERANCE_MM || waited >= UNCHANGED_MS),
  );

  onPhase('moving');
  for (let moves = 0; Math.abs(z - CHECK_HEIGHT_MM) > TOLERANCE_MM; moves += 1) {
    const distance = CHECK_HEIGHT_MM - z;
    // Only down, and only a few times.
    if (distance <= 0 || moves >= MAX_MOVES) throw new PositionError('moveTimeout');

    await send(machine, signal, MOVE_Z, {
      feedrate: String(Z_FEEDRATE),
      distance: distance.toFixed(3),
    });
    const from = z;
    z = await settle(machine, signal, MOVE_LIMIT_MS, 'moveTimeout', (now) => Math.abs(now - from) > STILL_MM);
  }

  return z;
};
