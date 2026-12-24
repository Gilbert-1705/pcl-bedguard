<!--
  The Bed Guard tab of one printer: the reference picture of the empty bed,
  the last check with the cells that differed, a test, and the switch that
  lets the extension pause prints on this printer. A person who may not
  observe the printer gets the module's 403 and sees only that.
-->
<script lang="ts">
  import { formatDateTime } from '@prusa/connect-ui/i18n';
  import { Button } from '@prusa/connect-ui/primitives';
  import { onMount } from 'svelte';

  import {
    type Check,
    pictureUrl,
    readStatus,
    removeReference,
    type Status,
    takeReference,
    testNow,
  } from '../api';
  import { allowPause, disallowPause, mayAllow } from '../grants';
  import { heldHost } from '../host';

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
    void mayAllow(host, deviceId)
      .then((may) => (mayGrant = may))
      .catch(() => (mayGrant = false));

    // A print that starts while the tab is open shows its check.
    const timer = setInterval(() => void reload(stop.signal), 10_000);

    return () => {
      clearInterval(timer);
      stop.abort();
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

  const reference = (): Promise<void> =>
    act(async () => take(await takeReference(deviceId)), 'tab.referenceTaken', 'tab.referenceFailed');

  const forget = (): Promise<void> =>
    act(async () => take(await removeReference(deviceId)), 'tab.referenceRemoved', 'tab.referenceFailed');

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
      {#if status.reference}
        <div class="relative w-full max-w-xl">
          <img
            class="block w-full rounded-sm"
            src={pictureUrl(deviceId, 'reference', stamp)}
            alt={t('tab.referenceAlt')}
          />
          <div
            class="absolute border-2 border-dashed border-primary"
            style={`left:${status.region.x}%;top:${status.region.y}%;width:${status.region.w}%;height:${status.region.h}%`}
          ></div>
        </div>
      {:else}
        <p>{t('tab.noReference')}</p>
      {/if}
      {#if status.reference}
        <p class="text-xs text-muted-foreground">
          {status.reference_z === undefined
            ? t('tab.referenceNoHeight')
            : t('tab.referenceHeight', { z: status.reference_z.toFixed(1) })}
        </p>
      {/if}
      <p class="text-xs text-muted-foreground">{t('tab.referenceHint')}</p>
      <div class="flex flex-wrap gap-2">
        <Button type="button" size="md" disabled={busy} onclick={() => void reference()}>
          {t(status.reference ? 'tab.retake' : 'tab.take')}
        </Button>
        {#if status.reference}
          <Button type="button" size="md" variant="secondary" disabled={busy} onclick={() => void test()}>
            {t('tab.test')}
          </Button>
          <Button type="button" size="md" variant="ghost" disabled={busy} onclick={() => void forget()}>
            {t('tab.remove')}
          </Button>
        {/if}
      </div>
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
            {#each boxes as b, i (i)}
              <div
                class="absolute bg-destructive/40 outline outline-1 outline-destructive"
                style={`left:${b.left}%;top:${b.top}%;width:${b.width}%;height:${b.height}%`}
              ></div>
            {/each}
          </div>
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
