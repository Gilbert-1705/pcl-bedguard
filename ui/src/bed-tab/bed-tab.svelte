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
    acceptCheck,
    type Check,
    lastPictureUrl,
    readStatus,
    type Reference,
    referencePictureUrl,
    removeReference,
    type Status,
    takeReference,
    testNow,
  } from '../api';
  import { allowPause, disallowPause, mayAllow } from '../grants';
  import { heldHost } from '../host';
  import { machineOf } from '../machine';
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
  /** The sheet the next reference shows, as typed; empty takes a suggestion. */
  let typed = $state('');
  let confirming = $state(false);
  let phase = $state<Phase | undefined>(undefined);
  /** This printer can be brought to the height of the check from here. */
  let drives = $state(false);

  const left = new AbortController();

  const names = $derived([...new Set((status?.references ?? []).map((r) => r.name).filter((n) => n !== ''))]);
  const sheet = $derived(typed.trim() === '' ? (names[0] ?? t('tab.sheetDefault')) : typed.trim());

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

  const act = async (work: () => Promise<void>, done: string, failedKey: string): Promise<void> => {
    busy = true;
    message = '';
    failed = false;
    try {
      await work();
      message = t(done);
    } catch (error) {
      fail(failedKey, error);
    } finally {
      busy = false;
    }
  };

  /** Takes the reference where the bed stands now. */
  const reference = (): Promise<void> =>
    act(async () => take(await takeReference(deviceId, sheet)), 'tab.referenceTaken', 'tab.referenceFailed');

  /** Homes the printer, lowers the bed to the height of the check, then takes it. */
  const driveAndTake = async (): Promise<void> => {
    const name = sheet;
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
        take(await takeReference(deviceId, name));
      },
      'tab.referenceTaken',
      'tab.referenceFailed',
    );
  };

  const accept = (at: string): Promise<void> =>
    act(async () => take(await acceptCheck(deviceId, sheet, at)), 'tab.accepted', 'tab.referenceFailed');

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

  const outcomeClass = (c: Check): string =>
    c.outcome === 'pass'
      ? 'text-success-text'
      : c.outcome === 'skipped' || c.outcome === 'waiting'
        ? 'text-muted-foreground'
        : 'text-destructive';
</script>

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
      {/if}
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
                <div
                  class="absolute border-2 border-dashed border-primary"
                  style={`left:${status.region.x}%;top:${status.region.y}%;width:${status.region.w}%;height:${status.region.h}%`}
                ></div>
              </div>
              <span class="font-medium break-words">{r.name || t('tab.unnamed')}</span>
              <span class="text-xs text-muted-foreground">
                {formatDateTime(r.at)}{r.z === undefined ? '' : ` · Z ${r.z.toFixed(1)} mm`}
              </span>
              {#if wrongHeight(r)}
                <span class="text-xs text-destructive">{t('tab.wrongHeight', { z: CHECK_HEIGHT_MM })}</span>
              {/if}
              <div>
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
          placeholder={sheet}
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
        <p class={outcomeClass(check)}>
          {t(`tab.outcome.${check.outcome}`, {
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
            <img class="block w-full rounded-sm" src={lastPictureUrl(deviceId, stamp)} alt={t('tab.lastAlt')} />
            {#each boxes as b, i (i)}
              <div
                class="absolute bg-destructive/40 outline outline-1 outline-destructive"
                style={`left:${b.left}%;top:${b.top}%;width:${b.width}%;height:${b.height}%`}
              ></div>
            {/each}
          </div>
          {#if check.outcome === 'fail'}
            <p class="text-xs text-muted-foreground">{t('tab.acceptHint')}</p>
            <div>
              <Button
                type="button"
                size="md"
                variant="secondary"
                disabled={busy}
                onclick={() => check && void accept(check.at)}
              >
                {t('tab.accept', { name: sheet })}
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
