// How a new reference gets its name when the person typed none.
import type { Reference, SheetType } from './api';

/** What the module saw on the picture. */
export interface Seen {
  type?: SheetType | undefined;
  known: boolean;
  sheet?: string | undefined;
}

export type Decision =
  /** Nothing to store: the bed matches this sheet already. */
  | { kind: 'known'; name: string }
  | { kind: 'store'; name: string }
  /** The same sheet turned around and a second one alike look the same: ask. */
  | { kind: 'ask'; same: string[]; fresh: string };

export interface Words {
  /** The name of a type, such as Textured. */
  type: (type: SheetType) => string;
  /** The word before the number of a sheet that cannot be read. */
  sheet: string;
}

const taken = (references: readonly Reference[]): Set<string> => new Set(references.map((r) => r.name.toLowerCase()));

/** The first free name: Textured, Textured 2, … or Sheet 1, Sheet 2, … */
export const freshName = (references: readonly Reference[], type: SheetType | undefined, words: Words): string => {
  const used = taken(references);
  const base = type === undefined ? words.sheet : words.type(type);
  if (type !== undefined && !used.has(base.toLowerCase())) return base;

  let n = type === undefined ? 1 : 2;
  while (used.has(`${base} ${n}`.toLowerCase())) n += 1;

  return `${base} ${n}`;
};

export const decide = (
  seen: Seen,
  references: readonly Reference[],
  typed: string,
  words: Words,
): Decision => {
  const name = typed.trim();
  if (name !== '') return { kind: 'store', name };
  if (seen.known && seen.sheet) return { kind: 'known', name: seen.sheet };

  // A sheet that was read can only be one of the same type, or one whose
  // print could not be read when it was taken.
  const same = [
    ...new Set(
      references
        .filter((r) => r.name !== '' && (seen.type === undefined || r.type === undefined || r.type === seen.type))
        .map((r) => r.name),
    ),
  ];
  const fresh = freshName(references, seen.type, words);

  return same.length === 0 ? { kind: 'store', name: fresh } : { kind: 'ask', same, fresh };
};

/** A better name for a sheet that has none or only a number, when its print was read. */
export const suggestion = (
  reference: Reference,
  references: readonly Reference[],
  words: Words,
): string | undefined =>
  reference.type !== undefined && /^(|(sheet|blech) \d+)$/i.test(reference.name)
    ? freshName(references, reference.type, words)
    : undefined;
