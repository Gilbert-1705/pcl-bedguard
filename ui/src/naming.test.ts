import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { Reference, SheetType } from './api.ts';
import { decide, freshName, suggestion, type Words } from './naming.ts';

const words: Words = { type: (t) => ({ textured: 'Textured', satin: 'Satin', smooth: 'Smooth', pp: 'PP', pa: 'PA' })[t], sheet: 'Sheet' };
const ref = (name: string, type?: SheetType): Reference => ({ id: '00000000', name, at: '', ...(type ? { type } : {}) });

test('the first sheet of a type gets the name of the type', () => {
  assert.deepEqual(decide({ type: 'textured', known: false }, [], '', words), { kind: 'store', name: 'Textured' });
  assert.deepEqual(decide({ type: 'satin', known: false }, [ref('Textured', 'textured')], '', words), {
    kind: 'store',
    name: 'Satin',
  });
});

test('a known sheet is not stored again', () => {
  assert.deepEqual(decide({ type: 'satin', known: true, sheet: 'Satin' }, [ref('Satin', 'satin')], '', words), {
    kind: 'known',
    name: 'Satin',
  });
});

test('the same type that looks different is asked about', () => {
  const refs = [ref('Textured', 'textured'), ref('Textured', 'textured'), ref('Satin', 'satin')];
  assert.deepEqual(decide({ type: 'textured', known: false }, refs, '', words), {
    kind: 'ask',
    same: ['Textured'],
    fresh: 'Textured 2',
  });
});

test('a sheet that cannot be read is numbered, or one of the others', () => {
  assert.deepEqual(decide({ known: false }, [], '', words), { kind: 'store', name: 'Sheet 1' });
  assert.deepEqual(decide({ known: false }, [ref('Satin', 'satin'), ref('Sheet 1')], '', words), {
    kind: 'ask',
    same: ['Satin', 'Sheet 1'],
    fresh: 'Sheet 2',
  });
});

test('a typed name wins', () => {
  assert.deepEqual(decide({ type: 'satin', known: true, sheet: 'Satin' }, [ref('Satin', 'satin')], ' Mine ', words), {
    kind: 'store',
    name: 'Mine',
  });
});

test('numbers are not used twice', () => {
  assert.equal(freshName([ref('textured'), ref('Textured 2')], 'textured', words), 'Textured 3');
});

test('only a name without a meaning gets a suggestion', () => {
  const refs = [ref('Sheet 1', 'textured'), ref('', 'satin'), ref('My sheet', 'pp'), ref('Sheet 2')];
  assert.deepEqual(refs.map((r) => suggestion(r, refs, words)), ['Textured', 'Satin', undefined, undefined]);
});
