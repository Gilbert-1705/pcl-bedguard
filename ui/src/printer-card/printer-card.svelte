<!--
  The spool light of one printer, on its Printer tab: whether it has a strip,
  on which controller it hangs and how it is cut into slots, with a test per
  slot. The host draws the card and its title; this draws the content.
  A person who may not observe the printer is never shown it.
-->
<script lang="ts">
  import { Button, Checkbox, Label } from '@prusa/connect-ui/primitives';
  import { onMount } from 'svelte';

  import {
    type Printer,
    readPrinters,
    readSetup,
    refusedOf,
    removeStrip,
    saveStrip,
    type Setup,
    type Strip,
    testSlot,
  } from '../api';
  import { type Draft, draftOf, sameAs, stripOf } from '../draft';
  import { heldHost } from '../host';
  import { StripEditor } from '../strip-editor';

  interface Props {
    deviceId: string;
  }

  let { deviceId }: Props = $props();

  const t = heldHost().t;

  let setup = $state.raw<Setup | undefined>(undefined);
  let printer = $state.raw<Printer | undefined>(undefined);
  let saved = $state.raw<Strip | undefined>(undefined);
  let on = $state(false);
  let draft = $state<Draft>(draftOf(undefined, []));
  let busy = $state(false);
  let testing = $state(0);
  let message = $state('');
  let failed = $state(false);

  const take = (next: Setup): void => {
    setup = next;
    saved = next.printers.find((s) => s.device_id === deviceId);
    on = saved !== undefined;
    draft = draftOf(saved, next.controllers);
  };

  const fail = (key: string, error: unknown): void => {
    failed = true;
    message = t(key, { error: (error as Error).message ?? String(error) });
  };

  onMount(() => {
    void (async () => {
      try {
        const [next, printers] = await Promise.all([readSetup(), readPrinters()]);
        printer = printers.find((p) => p.id === deviceId);
        take(next);
      } catch (error) {
        fail('settings.readFailed', error);
      }
    })();
  });

  const save = async (): Promise<void> => {
    busy = true;
    message = '';
    failed = false;
    try {
      take(on ? await saveStrip(stripOf(deviceId, draft)) : await removeStrip(deviceId));
      message = t(on ? 'settings.saved' : 'card.removed');
    } catch (error) {
      fail('settings.saveFailed', error);
    } finally {
      busy = false;
    }
  };

  const test = async (slot: number): Promise<void> => {
    testing = slot;
    message = '';
    failed = false;
    try {
      await testSlot(deviceId, slot);
    } catch (error) {
      fail('settings.testFailed', error);
    } finally {
      testing = 0;
    }
  };

  const refusedHere = $derived(
    setup && saved ? refusedOf(setup, saved.controller) !== undefined : false,
  );

  const changed = $derived(
    on ? !sameAs(saved, deviceId, draft) : saved !== undefined,
  );
</script>

<div class="flex flex-col gap-3 text-sm" data-part="spool-lights">
  {#if setup === undefined && !failed}
    <p class="text-muted-foreground">{t('settings.reading')}</p>
  {:else if setup && setup.controllers.length === 0 && (setup.refused ?? []).length === 0}
    <p>{t('settings.noController')}</p>
  {:else if setup && setup.controllers.length === 0 && saved === undefined}
    {#each setup.refused as r (r.controller)}
      <p class="text-destructive" data-part="refused">
        {t('refused.note', { n: r.controller, problem: t(`problem.${r.problem}`) })}
      </p>
    {/each}
  {:else if setup && printer === undefined}
    <p class="text-muted-foreground">{t('card.notVisible')}</p>
  {:else if setup && printer}
    {#if !printer.mmu}
      <p class="text-muted-foreground">{t('card.noMmu')}</p>
    {/if}

    <div class="flex items-center gap-2">
      <Checkbox id={`on-${deviceId}`} bind:checked={on} disabled={busy} />
      <Label for={`on-${deviceId}`}>{t('card.hasStrip')}</Label>
    </div>

    {#if on}
      <StripEditor
        id={deviceId}
        bind:draft
        controllers={setup.controllers}
        refused={(setup.refused ?? []).map((r) => r.controller)}
        slots={setup.slots}
        {busy}
        saved={!changed && saved !== undefined}
        {testing}
        onTest={(slot) => void test(slot)}
      />
    {/if}

    {#if on && refusedHere && saved}
      <p class="text-xs text-destructive" data-part="refused">
        {t('refused.strip', { n: saved.controller })}
        {t(`problem.${refusedOf(setup, saved.controller)}`)}
      </p>
    {/if}

    {#if printer.strip && !printer.strip.reachable && printer.strip.error}
      <p class="text-xs text-destructive">
        {t('status.unreachable', { error: printer.strip.error })}
      </p>
    {/if}

    <div class="flex items-center gap-3">
      <Button type="button" size="md" disabled={busy || !changed} onclick={() => void save()}>
        {t('settings.save')}
      </Button>
    </div>
  {/if}

  {#if message}
    <p class={failed ? 'text-destructive' : 'text-muted-foreground'} role="status">{message}</p>
  {/if}
</div>
