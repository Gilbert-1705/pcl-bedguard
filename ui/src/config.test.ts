import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

import { changed, configOf, draftOf, LIMITS, ONLY, printerChoices, printerOf, valid } from './config.ts';

const stored = {
  camera_url: 'http://camera:xxxxx@camera.example/still',
  camera_password: 'xxxxx',
  printer: 'Printer 2',
  action: 'warn',
  region: '17,0,60,100',
  written_by_hand: [1, 2],
};

test('a missing or unusable value is shown as its default', () => {
  const draft = draftOf({ action: ' PAUSE ', tolerance: '7', frames: 2.5, material_check: 'no' });

  assert.deepEqual(draft, {
    action: 'pause',
    printer: '',
    material_check: true,
    tolerance: 2,
    sensitivity: 50,
    frames: 4,
  });
  assert.equal(draftOf({ action: 'explode' }).action, 'warn');
});

test('the defaults and limits are those of the extension', () => {
  const manifest = readFileSync(new URL('../../module.yaml', import.meta.url), 'utf8');
  const go = readFileSync(new URL('../../settings.go', import.meta.url), 'utf8');
  const fallback = (key: string): string => {
    const option = manifest.split(`- key: ${key}\n`)[1] ?? '';

    return /^\s+type: \w+\n\s+default: "?([^"\n]*)"?/.exec(option)?.[1] ?? '?';
  };
  const draft = draftOf({});

  for (const key of ['action', 'printer', 'material_check', 'tolerance', 'sensitivity', 'frames'] as const) {
    assert.equal(String(draft[key]), fallback(key), key);
  }
  for (const [key, limit] of Object.entries(LIMITS)) {
    const field = `${key[0]?.toUpperCase()}${key.slice(1)}`;
    assert.ok(go.includes(`s.${field} < ${limit.min} || s.${field} > ${limit.max}`), key);
  }
});

test('only the changed settings are replaced', () => {
  const draft = { ...draftOf(stored), action: 'pause' as const };

  assert.deepEqual(configOf(stored, draft), { ...stored, action: 'pause' });
  assert.equal(changed(stored, draft), true);
  assert.equal(changed(stored, draftOf(stored)), false);
  assert.deepEqual(configOf(stored, draftOf(stored)), stored);
});

test('a value beyond the limits is not sent', () => {
  const good = draftOf(stored);

  assert.equal(valid(good), true);
  for (const bad of [{ tolerance: 51 }, { tolerance: -1 }, { sensitivity: 0 }, { frames: 11 }, { frames: 1.5 }, { frames: Number.NaN }]) {
    assert.equal(valid({ ...good, ...bad }), false, JSON.stringify(bad));
  }
  assert.equal(valid({ ...good, action: 'explode' as never }), false);
});

const printers = [
  { id: 'a', name: 'Printer 1' },
  { id: 'b', name: 'Printer 2' },
];

test('the stored printer is found by name or id', () => {
  assert.equal(printerOf(' printer 2 ', printers)?.id, 'b');
  assert.equal(printerOf('a', printers)?.id, 'a');
  assert.equal(printerOf('', printers), undefined);
  assert.equal(printerOf('', printers.slice(0, 1))?.id, 'a');
  assert.equal(printerOf('Printer 1', [...printers, { id: 'c', name: 'Printer 1' }]), undefined);
});

test('an exact id comes before a printer named like it', () => {
  const other = { id: 'c', name: 'b' };

  for (const list of [[...printers, other], [other, ...printers]]) {
    assert.equal(printerOf('b', list)?.id, 'b');
    assert.equal(printerChoices('b', list).chosen, 'b');
  }
});

test('a printer that is not there stays chosen', () => {
  assert.equal(printerChoices('', printers).chosen, ONLY);
  assert.equal(printerChoices('Printer 2', printers).chosen, 'b');

  const gone = printerChoices('Old one', printers);
  assert.equal(gone.chosen, 'Old one');
  assert.deepEqual(gone.choices.map((c) => c.value), [ONLY, 'a', 'b', 'Old one']);
});
