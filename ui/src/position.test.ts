import assert from 'node:assert/strict';
import { test } from 'node:test';

import { type Answer, driveToCheckHeight, drivesItself, type Machine, PositionError, type Reading } from './position.ts';

/** A printer whose readings lag, homes in homeMs and then moves relatively. */
class Printer implements Machine {
  clock = 0;
  sent: { verb: string; args: Record<string, string> | undefined }[] = [];
  z: number;
  reported: number | undefined;
  state = 'FINISHED';
  busyWord = 'BUSY';
  homeMs = 30_000;
  homedZ = 2;
  moves = true;
  answer: Answer = { ok: true };
  events: { at: number; run: () => void }[] = [];

  constructor(z: number) {
    this.z = z;
    this.reported = z;
  }

  now = (): number => this.clock;

  sleep = (ms: number): Promise<void> => {
    this.clock += ms;
    const due = this.events.filter((e) => e.at <= this.clock);
    this.events = this.events.filter((e) => e.at > this.clock);
    for (const e of due) e.run();

    return Promise.resolve();
  };

  after = (ms: number, run: () => void): void => {
    this.events.push({ at: this.clock + ms, run });
  };

  read = (): Promise<Reading> => Promise.resolve({ state: this.state, z: this.reported });

  send = (verb: string, args: Record<string, string> | undefined): Promise<Answer> => {
    this.sent.push({ verb, args });
    if (!this.answer.ok) return Promise.resolve(this.answer);

    const finish = (z: number): void => {
      this.z = z;
      this.reported = z;
      this.state = 'IDLE';
    };
    // The state follows two seconds late, like the telemetry.
    this.after(2_000, () => (this.state = this.busyWord));
    if (verb === 'core.command.home') this.after(this.homeMs, () => finish(this.homedZ));
    else if (this.moves) this.after(4_000, () => finish(this.z + Number(args?.distance)));

    return Promise.resolve(this.answer);
  };
}

const drive = (p: Machine, signal = new AbortController().signal): Promise<number> =>
  driveToCheckHeight(p, signal, () => undefined);

const fails = (p: Machine, problem: string): Promise<void> =>
  assert.rejects(drive(p), (e) => e instanceof PositionError && e.problem === problem);

const distances = (p: Printer): number[] =>
  p.sent.filter((s) => s.verb === 'core.command.move_z').map((s) => Number(s.args?.distance));

test('homes, then lowers the bed to 40', async () => {
  const p = new Printer(225);
  assert.equal(await drive(p), 40);
  assert.deepEqual(
    p.sent.map((s) => s.verb),
    ['core.command.home', 'core.command.move_z'],
  );
  assert.deepEqual(distances(p), [38]);
});

test('homes also when the bed is said to stand at 40 already', async () => {
  const p = new Printer(40);
  assert.equal(await drive(p), 40);
  assert.equal(p.sent[0]?.verb, 'core.command.home');
});

test('a homed height equal to the old one is accepted after a while', async () => {
  const p = new Printer(2);
  assert.equal(await drive(p), 40);
  assert.ok(p.clock >= 45_000);
});

test('an old height is not taken for the homed one when the printer never says BUSY', async () => {
  const p = new Printer(225);
  p.busyWord = 'IDLE';
  assert.equal(await drive(p), 40);
  assert.deepEqual(distances(p), [38]);
});

test('never moves the bed up, whatever is reported', async () => {
  for (const z of [0, 10, 39, 40, 41, 72.2, 225]) {
    for (const homedZ of [0, 2, 15, 40, 60, 225]) {
      const p = new Printer(z);
      p.homedZ = homedZ;
      await drive(p).catch(() => undefined);
      for (const d of distances(p)) assert.ok(d > 0 && d <= 40, `z ${z}, homed ${homedZ}: moved ${d}`);
    }
  }
});

test('does nothing while a print runs', async () => {
  for (const state of ['PRINTING', 'PAUSED', 'ATTENTION', 'BUSY', 'ERROR']) {
    const p = new Printer(10);
    p.state = state;
    await fails(p, 'notResting');
    assert.equal(p.sent.length, 0);
  }
});

test('stops when a print starts or the printer asks something', async () => {
  for (const state of ['PRINTING', 'ATTENTION', 'ERROR']) {
    const p = new Printer(225);
    p.after(10_000, () => (p.state = state));
    await fails(p, 'interrupted');
    assert.deepEqual(distances(p), []);
  }
});

test('a refusal ends it', async () => {
  const p = new Printer(225);
  p.answer = { ok: false, machine_reason: 'no' };
  await fails(p, 'refused');
  assert.equal(p.sent.length, 1);
});

test('gives up when the homed height never comes', async () => {
  const p = new Printer(225);
  p.homeMs = 10 * 60_000;
  await fails(p, 'homingTimeout');
  assert.deepEqual(distances(p), []);
});

test('gives up when the bed does not move', async () => {
  const p = new Printer(225);
  p.moves = false;
  await fails(p, 'moveTimeout');
});

test('sends no move once the page is left', async () => {
  const p = new Printer(225);
  const stop = new AbortController();
  p.after(10_000, () => stop.abort());
  await assert.rejects(drive(p, stop.signal));
  assert.deepEqual(distances(p), []);
});

test('only the CORE One drives itself', () => {
  for (const m of ['COREONE', 'Core One', 'Prusa CORE One']) assert.ok(drivesItself(m), m);
  for (const m of ['COREONEL', 'CORE One L', 'COREONEINDX', 'MK4S', 'XL', '']) assert.ok(!drivesItself(m), m);
});
