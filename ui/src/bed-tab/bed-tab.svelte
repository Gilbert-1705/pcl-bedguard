<!--
  The Bed Guard tab of one printer: the reference pictures of the empty bed,
  one or more for each sheet, the last check with the sheet it recognised and
  the cells that differed, a test, and the switch that lets the extension
  pause prints on this printer. A person who may not
  observe the printer gets the module's 403 and sees only that.
-->
<script lang="ts">
  import { formatDateTime } from '@prusa/connect-ui/i18n';
  import { Button, ConfirmDialog } from '@prusa/connect-ui/primitives';
  import { onMount } from 'svelte';

  import {
    type Check,
    type Look,
    keepPicture,
    look,
    pictureUrl,
    type PurgeMark,
    readStatus,
    type Reference,
    referencePictureUrl,
    renameSheet,
    type ScrapMark,
    type SheetType,
    removeReference,
    type Status,
    testNow,
  } from '../api';
  import { allowPause, disallowPause, mayAllow } from '../grants';
  import { heldHost } from '../host';
  import { machineOf } from '../machine';
  import { decide, type Seen, suggestion, type Words } from '../naming';
  import { CHECK_HEIGHT_MM, drivesItself, driveToCheckHeight, type Phase, PositionError } from '../position';

  interface Props {
    deviceId: string;
  }

  let { deviceId }: Props = $props();

  const host = heldHost();
  const t = host.t;

  let status = $state.raw<Status | undefined>(undefined);
  let check = $state.raw<Check | undefined>(undefined);
  let mayGrant = $state(false);
  let busy = $state(false);
  let message = $state('');
  let failed = $state(false);
  let stamp = $state(Date.now());
  /** The sheet the next reference shows, as typed; empty finds a name. */
  let typed = $state('');
  let confirming = $state(false);
  /** A picture whose sheet only the person can tell. */
  let question = $state.raw<
    { at: string; which: 'last' | 'next'; type: SheetType | undefined; same: string[]; fresh: string; scraps: ScrapMark[] } | undefined
  >(undefined);
  /** A picture with what looks like a purge line; the person decides. */
  let purgeSeen = $state.raw<Look | undefined>(undefined);
  let phase = $state<Phase | undefined>(undefined);
  /** This printer can be brought to the height of the check from here. */
  let drives = $state(false);

  const left = new AbortController();

  const names = $derived([...new Set((status?.references ?? []).map((r) => r.name).filter((n) => n !== ''))]);
  const words: Words = { type: (type) => t(`tab.type.${type}`), sheet: t('tab.sheet') };

  const fail = (key: string, error: unknown): void => {
    failed = true;
    message = t(key, { error: (error as Error).message ?? String(error) });
  };

  const take = (next: Status): void => {
    status = next;
    check = next.last;
    stamp = Date.now();
  };

  const reload = async (signal?: AbortSignal): Promise<void> => {
    try {
      take(await readStatus(deviceId, signal));
    } catch (error) {
      if (!signal?.aborted) fail('tab.readFailed', error);
    }
  };

  onMount(() => {
    const stop = new AbortController();
    void reload(stop.signal);
    void host.client
      .getDevice({ path: { device_id: deviceId } })
      .then((device) => (drives = drivesItself(device.model) && (device.actions?.includes('operate') ?? false)))
      .catch(() => (drives = false));
    void mayAllow(host, deviceId)
      .then((may) => (mayGrant = may))
      .catch(() => (mayGrant = false));

    // A print that starts while the tab is open shows its check.
    const timer = setInterval(() => void reload(stop.signal), 10_000);

    return () => {
      clearInterval(timer);
      stop.abort();
      // Leaving the page sends nothing more to the printer.
      left.abort();
    };
  });

  /** Runs work and shows done, or the text work answers instead. */
  const act = async (work: () => Promise<string | void>, done: string, failedKey: string): Promise<void> => {
    busy = true;
    message = '';
    failed = false;
    try {
      message = (await work()) ?? t(done);
    } catch (error) {
      fail(failedKey, error);
    } finally {
      busy = false;
    }
  };

  /** Keeps a picture under the typed or a found name, or asks which sheet it is. */
  const settle = async (
    seen: Seen & { scraps?: ScrapMark[] | undefined },
    at: string,
    which: 'last' | 'next',
  ): Promise<string | void> => {
    const next = decide(seen, status?.references ?? [], typed, words);
    if (next.kind === 'known') return t('tab.knownSheet', { name: next.name });
    if (next.kind === 'ask') {
      question = { at, which, type: seen.type, same: next.same, fresh: next.fresh, scraps: seen.scraps ?? [] };

      return t('tab.asking');
    }

    return keep(next.name, at);
  };

  const keep = async (name: string, at: string): Promise<string> => {
    take(await keepPicture(deviceId, name, at));
    question = undefined;
    purgeSeen = undefined;
    typed = '';

    return t('tab.referenceTaken', { name });
  };

  const lookAndSettle = async (): Promise<string | void> => {
    const seen = await look(deviceId);
    if (seen.purge) {
      purgeSeen = seen;

      return t('tab.purgeAsking');
    }

    return settle(seen, seen.at, 'next');
  };

  /** The person says the line belongs to the sheet. */
  const keepWithLine = (): Promise<void> => {
    const seen = purgeSeen;
    purgeSeen = undefined;

    return act(
      async () => (seen ? settle({ ...seen, known: false }, seen.at, 'next') : undefined),
      'tab.reading',
      'tab.referenceFailed',
    );
  };

  const answer = (name: string): Promise<void> => {
    const at = question?.at ?? '';

    return act(() => keep(name, at), 'tab.reading', 'tab.referenceFailed');
  };

  /** Takes the reference where the bed stands now. */
  const reference = (): Promise<void> => {
    question = undefined;
    purgeSeen = undefined;

    return act(lookAndSettle, 'tab.reading', 'tab.referenceFailed');
  };

  /** Homes the printer, lowers the bed to the height of the check, then takes it. */
  const driveAndTake = async (): Promise<void> => {
    question = undefined;
    purgeSeen = undefined;
    await act(
      async () => {
        try {
          await driveToCheckHeight(machineOf(host.client, deviceId), left.signal, (next) => (phase = next));
        } catch (error) {
          if (error instanceof PositionError) {
            throw new Error(t(`tab.drive.${error.problem}`, { detail: error.message }));
          }
          throw error;
        } finally {
          phase = undefined;
        }

        return lookAndSettle();
      },
      'tab.reading',
      'tab.referenceFailed',
    );
  };

  /** The person says a failed check was a false alarm. */
  const accept = (c: Check): Promise<void> =>
    act(() => settle({ type: c.type, known: false, scraps: c.scraps }, c.at, 'last'), 'tab.reading', 'tab.referenceFailed');

  const rename = (from: string, to: string): Promise<void> =>
    act(
      async () => {
        take(await renameSheet(deviceId, from, to));
        typed = '';
      },
      'tab.renamed',
      'tab.referenceFailed',
    );

  /** The name a reference can take: the typed one, or its type for a bare number. */
  const renameTo = (r: Reference): string | undefined => {
    const wanted = typed.trim();
    if (wanted !== '') return wanted === r.name ? undefined : wanted;

    return suggestion(r, status?.references ?? [], words);
  };

  const forget = (id: string): Promise<void> =>
    act(async () => take(await removeReference(deviceId, id)), 'tab.referenceRemoved', 'tab.referenceFailed');

  /** A height at which this printer never waits, so a print start skips it. */
  const wrongHeight = (r: Reference): boolean =>
    drives && r.z !== undefined && Math.abs(r.z - CHECK_HEIGHT_MM) > 1;

  const test = (): Promise<void> =>
    act(
      async () => {
        check = await testNow(deviceId);
        stamp = Date.now();
      },
      'tab.tested',
      'tab.testFailed',
    );

  const setPause = (on: boolean): Promise<void> =>
    act(
      async () => {
        await (on ? allowPause(host, deviceId) : disallowPause(host, deviceId));
        await reload();
      },
      on ? 'tab.pauseAllowed' : 'tab.pauseWithdrawn',
      'tab.grantFailed',
    );

  /** The differing cells as boxes in percent of the whole picture. */
  const boxes = $derived.by(() => {
    const r = check?.result;
    const region = status?.region;
    if (!r || !region) return [];

    const out: { left: number; top: number; width: number; height: number }[] = [];
    const w = region.w / r.grid_w;
    const h = region.h / r.grid_h;
    r.cells.forEach((on, i) => {
      if (!on) return;
      out.push({
        left: region.x + (i % r.grid_w) * w,
        top: region.y + Math.floor(i / r.grid_w) * h,
        width: w,
        height: h,
      });
    });

    return out;
  });

  /** Cuts the marked cells to the sheet, so nothing beside it looks like a finding. */
  const onSheetOnly = $derived.by(() => {
    // One polygon through both parts, back and forth over the same line between them.
    const points = (status?.sheet ?? []).flatMap((area) => [...area, ...area.slice(0, 1)]);

    return points.length === 0 ? '' : `clip-path:polygon(${points.map(([x, y]) => `${x}% ${y}%`).join(',')})`;
  });

  /** The cells alone match; the purge line or something small failed the check. */
  const otherwise = $derived(
    check?.result?.pass === true &&
      (check.purge !== undefined || check.scraps !== undefined || check.material?.verdict === 'risk'),
  );

  const outcomeClass = (c: Check): string =>
    c.outcome === 'pass'
      ? 'text-success-text'
      : c.outcome === 'skipped' || c.outcome === 'waiting'
        ? 'text-muted-foreground'
        : 'text-destructive';
</script>

{#snippet line(mark: PurgeMark | undefined)}
  {#if mark}
    <svg
      class="pointer-events-none absolute inset-0 h-full w-full text-destructive"
      viewBox="0 0 100 100"
      preserveAspectRatio="none"
      aria-hidden="true"
      data-part="purge-line"
    >
      <line
        x1={mark.x1}
        y1={mark.y1}
        x2={mark.x2}
        y2={mark.y2}
        stroke="currentColor"
        stroke-width="12"
        stroke-opacity="0.45"
        stroke-linecap="round"
        vector-effect="non-scaling-stroke"
      />
    </svg>
  {/if}
{/snippet}

{#snippet scraps(marks: ScrapMark[] | undefined)}
  {#each marks ?? [] as m, i (i)}
    <div
      class="absolute bg-destructive/60"
      style={`left:${m.x}%;top:${m.y}%;width:${m.w}%;height:${m.h}%`}
      data-part="scrap"
    ></div>
  {/each}
{/snippet}

{#snippet sheetFrame()}
  {#if status?.sheet}
    <!-- The part of the sheet inside region: the inner svg cuts off the rest. -->
    <svg
      class="pointer-events-none absolute inset-0 h-full w-full text-primary"
      viewBox="0 0 100 100"
      preserveAspectRatio="none"
      aria-hidden="true"
      data-part="sheet-frame"
    >
      <svg
        x={status.region.x}
        y={status.region.y}
        width={status.region.w}
        height={status.region.h}
        viewBox={`${status.region.x} ${status.region.y} ${status.region.w} ${status.region.h}`}
        preserveAspectRatio="none"
      >
        {#each status.sheet as area, i (i)}
          <polygon
            points={area.map((p) => p.join()).join(' ')}
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-dasharray="6 4"
            vector-effect="non-scaling-stroke"
          />
        {/each}
      </svg>
    </svg>
  {/if}
{/snippet}

<div class="flex flex-col gap-4 text-sm" data-part="bedguard">
  {#if status === undefined && !failed}
    <p class="text-muted-foreground">{t('tab.reading')}</p>
  {:else if status && !status.configured}
    <p>{t('tab.noCamera')}</p>
  {:else if status && !status.watched}
    <p class="text-muted-foreground">{t('tab.notWatched')}</p>
  {:else if status}
    {#if status.problem}
      <p class="text-destructive" data-part="problem">{status.problem}</p>
    {/if}

    <p class="text-muted-foreground">
      {t(`tab.action.${status.action}`)}
      {#if status.action === 'pause' && !status.can_pause}
        <span class="text-destructive">{t('tab.pauseMissing')}</span>
      {:else if status.action === 'warn' && status.can_pause}
        <span class="text-foreground" data-part="only-warns">{t('tab.onlyWarns')}</span>
      {/if}
      {t(status.material_check ? 'tab.materialOn' : 'tab.materialOff')}
    </p>

    <section class="flex flex-col gap-2">
      <h3 class="font-medium">{t('tab.referenceTitle')}</h3>
      {#if status.references.length === 0}
        <p>{t('tab.noReference')}</p>
      {:else}
        <ul class="flex flex-wrap gap-3">
          {#each status.references as r (r.id)}
            <li class="flex w-64 flex-col gap-1" data-part="reference">
              <div class="relative">
                <img
                  class="block w-full rounded-sm"
                  src={referencePictureUrl(deviceId, r.id)}
                  alt={t('tab.referenceAlt', { name: r.name || t('tab.unnamed') })}
                />
                {#if status.on_sheet?.includes(r.id)}
                  {@render sheetFrame()}
                {:else}
                  <div
                    class="absolute border-2 border-dashed border-primary"
                    style={`left:${status.region.x}%;top:${status.region.y}%;width:${status.region.w}%;height:${status.region.h}%`}
                  ></div>
                {/if}
              </div>
              <span class="font-medium break-words">{r.name || t('tab.unnamed')}</span>
              {#if r.type}
                <span class="text-xs text-muted-foreground">{t('tab.readType', { type: t(`tab.type.${r.type}`) })}</span>
              {/if}
              <span class="text-xs text-muted-foreground">
                {formatDateTime(r.at)}{r.z === undefined ? '' : ` · Z ${r.z.toFixed(1)} mm`}
              </span>
              {#if wrongHeight(r)}
                <span class="text-xs text-destructive">{t('tab.wrongHeight', { z: CHECK_HEIGHT_MM })}</span>
              {/if}
              <div class="flex flex-wrap gap-1">
                {#if renameTo(r)}
                  <Button
                    type="button"
                    size="md"
                    variant="secondary"
                    disabled={busy}
                    onclick={() => void rename(r.name, renameTo(r) ?? '')}
                  >
                    {t('tab.renameTo', { name: renameTo(r) ?? '' })}
                  </Button>
                {/if}
                <Button type="button" size="md" variant="ghost" disabled={busy} onclick={() => void forget(r.id)}>
                  {t('tab.remove')}
                </Button>
              </div>
            </li>
          {/each}
        </ul>
      {/if}

      <label class="flex max-w-xs flex-col gap-1">
        <span>{t('tab.sheet')}</span>
        <input
          class="rounded-sm border border-border bg-surface px-3 py-2 text-foreground"
          type="text"
          maxlength="40"
          list={`bedguard-sheets-${deviceId}`}
          placeholder={t('tab.sheetAuto')}
          disabled={busy}
          bind:value={typed}
        />
        <datalist id={`bedguard-sheets-${deviceId}`}>
          {#each names as n (n)}<option value={n}></option>{/each}
        </datalist>
      </label>
      <p class="text-xs text-muted-foreground">{t('tab.sheetHint')}</p>
      <p class="text-xs text-muted-foreground">
        {t(drives ? 'tab.driveHint' : 'tab.referenceHint', { z: CHECK_HEIGHT_MM })}
      </p>
      <div class="flex flex-wrap gap-2">
        {#if drives}
          <Button type="button" size="md" disabled={busy} onclick={() => (confirming = true)}>
            {t('tab.driveAndTake')}
          </Button>
        {/if}
        <Button
          type="button"
          size="md"
          variant={drives ? 'secondary' : 'default'}
          disabled={busy}
          onclick={() => void reference()}
        >
          {t(drives ? 'tab.takeHere' : 'tab.take')}
        </Button>
        {#if status.references.length > 0}
          <Button type="button" size="md" variant="secondary" disabled={busy} onclick={() => void test()}>
            {t('tab.test')}
          </Button>
        {/if}
      </div>
      {#if purgeSeen}
        <div class="flex flex-col gap-2 rounded-sm border border-primary p-3" data-part="purge-question">
          <p class="font-medium text-destructive">{t('tab.purgeFound')}</p>
          <div class="relative w-full max-w-md">
            <img
              class="block w-full rounded-sm"
              src={pictureUrl(deviceId, 'next', purgeSeen.at)}
              alt={t('tab.nextAlt')}
            />
            {@render line(purgeSeen.purge)}
          </div>
          <p class="text-xs text-muted-foreground">{t('tab.purgeAskHint')}</p>
          <div class="flex flex-wrap gap-2">
            <Button type="button" size="md" variant="secondary" disabled={busy} onclick={() => (purgeSeen = undefined)}>
              {t('tab.askNothing')}
            </Button>
            <Button type="button" size="md" variant="ghost" disabled={busy} onclick={() => void keepWithLine()}>
              {t('tab.purgeKeep')}
            </Button>
          </div>
        </div>
      {/if}
      {#if question}
        <div class="flex flex-col gap-2 rounded-sm border border-primary p-3" data-part="question">
          <p class="font-medium">
            {question.type
              ? t('tab.askType', { type: t(`tab.type.${question.type}`) })
              : t('tab.askUnread')}
          </p>
          {#if question.scraps.length > 0}
            <p class="text-destructive">{t('tab.scrapsAsk')}</p>
          {/if}
          <div class="relative w-full max-w-md">
            <img
              class="block w-full rounded-sm"
              src={pictureUrl(deviceId, question.which, question.at)}
              alt={t('tab.nextAlt')}
            />
            {@render scraps(question.scraps)}
          </div>
          <p class="text-xs text-muted-foreground">{t('tab.askHint')}</p>
          <div class="flex flex-wrap gap-2">
            {#each question.same as name (name)}
              <Button type="button" size="md" variant="secondary" disabled={busy} onclick={() => void answer(name)}>
                {t('tab.askSame', { name })}
              </Button>
            {/each}
            <Button type="button" size="md" variant="secondary" disabled={busy} onclick={() => void answer(question?.fresh ?? '')}>
              {t('tab.askNew', { name: question.fresh })}
            </Button>
            <Button type="button" size="md" variant="ghost" disabled={busy} onclick={() => (question = undefined)}>
              {t('tab.askNothing')}
            </Button>
          </div>
        </div>
      {/if}
      {#if phase}
        <p role="status">{t(`tab.phase.${phase}`, { z: CHECK_HEIGHT_MM })}</p>
      {/if}
      <ConfirmDialog
        bind:open={confirming}
        title={t('tab.confirmTitle')}
        description={t('tab.confirmText', { z: CHECK_HEIGHT_MM })}
        confirmLabel={t('tab.confirmLabel')}
        onConfirm={() => {
          confirming = false;
          void driveAndTake();
        }}
      />
    </section>

    {#if check}
      <section class="flex flex-col gap-2" data-part="last-check">
        <h3 class="font-medium">{t(check.trigger === 'test' ? 'tab.lastTest' : 'tab.lastPrint')}</h3>
        {#if check.material}
          <p
            class={check.material.verdict === 'risk' || check.material.verdict === 'some'
              ? 'font-medium text-destructive'
              : 'text-muted-foreground'}
            data-part="material"
          >
            {t(`tab.material.${check.material.verdict}`, {
              material: (check.material.materials ?? []).join(', '),
              sheet: check.material.sheet ? t(`tab.type.${check.material.sheet}`) : '',
              problem: check.material.problem ?? '',
            })}
          </p>
        {/if}
        {#if check.purge}
          <p class="font-medium text-destructive" data-part="purge">{t('tab.purgeFound')}</p>
        {/if}
        {#if check.scraps}
          <p class="font-medium text-destructive" data-part="scraps">{t('tab.scrapsFound')}</p>
        {/if}
        <p class={otherwise ? 'text-muted-foreground' : outcomeClass(check)}>
          {t(`tab.outcome.${otherwise ? 'otherwise' : check.outcome}`, {
            changed: check.result?.changed ?? 0,
            tolerance: status.tolerance,
          })}
          {#if check.done === 'paused'}{t('tab.done.paused')}{/if}
        </p>
        {#if check.sheet}
          <p class="font-medium" data-part="sheet">
            {t(check.sheet_sure ? 'tab.sheetFound' : 'tab.sheetUnsure', { name: check.sheet })}
          </p>
        {/if}
        {#if !check.sheet && check.type}
          <p class="font-medium" data-part="type">
            {t(check.outcome === 'fail' ? 'tab.typeNoMatch' : 'tab.readType', { type: t(`tab.type.${check.type}`) })}
          </p>
        {/if}
        <p class="text-xs text-muted-foreground">
          {formatDateTime(check.at)}{check.file ? ` · ${check.file}` : ''}{check.z !== undefined
            ? ` · Z ${check.z.toFixed(1)} mm`
            : ''}
        </p>
        {#if check.message}
          <p class="text-xs text-muted-foreground">{check.message}</p>
        {/if}
        {#if check.result}
          <div class="relative w-full max-w-xl">
            <img class="block w-full rounded-sm" src={pictureUrl(deviceId, 'last', stamp)} alt={t('tab.lastAlt')} />
            <div class="absolute inset-0" style={check.result.on_sheet ? onSheetOnly : ''} data-part="cells">
              {#each boxes as b, i (i)}
                <div
                  class="absolute bg-destructive/40 outline outline-1 outline-destructive"
                  style={`left:${b.left}%;top:${b.top}%;width:${b.width}%;height:${b.height}%`}
                ></div>
              {/each}
            </div>
            {#if check.result.on_sheet}
              {@render sheetFrame()}
            {/if}
            {@render line(check.purge)}
            {@render scraps(check.scraps)}
          </div>
          {#if check.outcome === 'fail' && !(check.result.pass && !check.purge && !check.scraps)}
            <p class="text-xs text-muted-foreground">{t(check.purge ? 'tab.purgeAskHint' : 'tab.acceptHint')}</p>
            <div>
              <Button
                type="button"
                size="md"
                variant="secondary"
                disabled={busy}
                onclick={() => check && void accept(check)}
              >
                {t(check.purge ? 'tab.purgeKeep' : 'tab.accept')}
              </Button>
            </div>
          {/if}
        {/if}
      </section>
    {/if}

    {#if mayGrant}
      <section class="flex flex-col gap-2" data-part="pause-grant">
        <h3 class="font-medium">{t('tab.grantTitle')}</h3>
        <p class="text-xs text-muted-foreground">{t('tab.grantHint')}</p>
        <div>
          {#if status.can_pause}
            <Button type="button" size="md" variant="secondary" disabled={busy} onclick={() => void setPause(false)}>
              {t('tab.withdraw')}
            </Button>
          {:else}
            <Button type="button" size="md" disabled={busy} onclick={() => void setPause(true)}>
              {t('tab.allow')}
            </Button>
          {/if}
        </div>
      </section>
    {/if}
  {/if}

  {#if message}
    <p class={failed ? 'text-destructive' : 'text-muted-foreground'} role="status">{message}</p>
  {/if}
</div>
