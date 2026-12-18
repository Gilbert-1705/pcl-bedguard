<!--
  An overview on the extension's page: how the spool lights are set up and
  which printer hangs on which controller. Each strip is set up on its
  printer's Printer tab; this page only shows them. A person sees only the
  printers they may observe, and the controllers only by number.

  A settings pane takes no props, and the host draws it with no heading, so
  the pane names itself.
-->
<script lang="ts">
  import { Button, ListingSkeleton, RowList, SettingsPane } from '@prusa/connect-ui/primitives';
  import { onMount } from 'svelte';

  import {
    type Printer,
    readPrinters,
    readSetup,
    refusedOf,
    removeOrphans,
    type Setup,
  } from '../api';
  import { heldHost } from '../host';

  const t = heldHost().t;

  let setup = $state.raw<Setup | undefined>(undefined);
  let printers = $state.raw<Printer[]>([]);
  let message = $state('');
  let failed = $state(false);
  let busy = $state(false);

  const clean = async (): Promise<void> => {
    busy = true;
    message = '';
    failed = false;
    try {
      setup = await removeOrphans();
      message = t('orphans.removed');
    } catch (error) {
      failed = true;
      message = t('settings.saveFailed', { error: (error as Error).message ?? String(error) });
    } finally {
      busy = false;
    }
  };

  onMount(() => {
    void (async () => {
      try {
        [setup, printers] = await Promise.all([readSetup(), readPrinters()]);
      } catch (error) {
        failed = true;
        message = t('settings.readFailed', { error: (error as Error).message ?? String(error) });
      }
    })();
  });

  const stripOf = (id: string) => setup?.printers.find((s) => s.device_id === id);

  const stateOf = (p: Printer): string => {
    if (!p.connected) return t('status.offline');
    if (!p.mmu) return t('status.noMmu');
    if (p.busy) return t('status.changing');
    if (p.active > 0) return t('status.active', { slot: p.active });

    return t('status.unloaded');
  };
</script>

<SettingsPane title={t('settings.title')} edged {message} messageIsFailure={failed}>
  <div
    class="flex max-w-3xl flex-col gap-section-gap p-panel-padding-mobile @lg/pane:p-panel-padding"
  >
    <ol class="list-decimal space-y-1 pl-5 text-body text-muted-foreground">
      <li>{t('howto.controllers')}</li>
      <li>{t('howto.printer')}</li>
      <li>{t('howto.test')}</li>
    </ol>

    {#if setup}
      {#each setup.refused ?? [] as r (r.controller)}
        <p class="text-sm text-destructive" data-part="refused">
          {t('refused.note', { n: r.controller, problem: t(`problem.${r.problem}`) })}
        </p>
      {/each}
    {/if}

    {#if setup && setup.orphans > 0}
      <div class="flex flex-wrap items-center gap-3 text-sm" data-part="orphans">
        <span>{t('orphans.note', { n: setup.orphans })}</span>
        <Button type="button" variant="secondary" size="sm" disabled={busy} onclick={() => void clean()}>
          {t('orphans.remove')}
        </Button>
      </div>
    {/if}

    {#if setup === undefined && !failed}
      <ListingSkeleton label={t('settings.reading')} rows={2} />
    {:else if setup && setup.controllers.length === 0 && (setup.refused ?? []).length === 0}
      <p class="text-body" data-part="no-controller">{t('settings.noController')}</p>
    {:else if setup && printers.length === 0}
      <p class="text-muted-foreground">{t('settings.noPrinters')}</p>
    {:else if setup}
      <RowList data-part="printers">
        {#each printers as printer (printer.id)}
          {@const strip = stripOf(printer.id)}
          <div
            class="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-border px-3 py-2 text-sm last:border-b-0"
            data-printer={printer.id}
          >
            <span class="min-w-0 flex-1 truncate font-medium">{printer.name || printer.id}</span>
            <span class="text-muted-foreground">
              {#if strip}
                {t('overview.strip', { n: strip.controller, leds: strip.leds })}
              {:else}
                {t('overview.noStrip')}
              {/if}
            </span>
            <span class="text-muted-foreground">{stateOf(printer)}</span>
            {#if strip && setup && refusedOf(setup, strip.controller) !== undefined}
              <span class="w-full text-xs text-destructive" data-part="refused">
                {t('refused.strip', { n: strip.controller })}
              </span>
            {:else if strip && printer.strip && !printer.strip.reachable && printer.strip.error}
              <span class="w-full text-xs text-destructive">
                {t('status.unreachable', { error: printer.strip.error })}
              </span>
            {/if}
          </div>
        {/each}
      </RowList>
    {/if}
  </div>
</SettingsPane>
