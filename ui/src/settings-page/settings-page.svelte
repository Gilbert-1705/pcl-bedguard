<!--
  Bed Guard's own page beside the Settings tab the core draws from
  module.yaml, which knows no choices: a select where only some values are
  allowed, sliders where a number has limits. Both show the same values.
  Camera, region and ffmpeg stay on the core's tab. Saving goes through the
  core under the rights of the person on the page (instance.ts).
-->
<script lang="ts" module>
  /** The core draws the page anew after a save; the new one still says so. */
  const SAVED_FOR = 10_000;
  let savedAt = Number.NEGATIVE_INFINITY;
</script>

<script lang="ts">
  import {
    Button,
    Select,
    SelectContent,
    SelectItem,
    SelectTrigger,
    SelectValue,
    SettingsPane,
    SettingsRow,
    SliderField,
    Switch,
  } from '@prusa/connect-ui/primitives';
  import { onMount } from 'svelte';

  import { readStatus } from '../api';
  import {
    type Action,
    ACTIONS,
    changed,
    configOf,
    type Draft,
    draftOf,
    LIMITS,
    ONLY,
    printerChoices,
    printerOf,
    valid,
  } from '../config';
  import { heldHost } from '../host';
  import { type Instance, readInstance, refusalOf, writeConfig } from '../instance';

  const host = heldHost();
  const t = host.t;

  let instance = $state.raw<Instance | undefined>(undefined);
  let draft = $state<Draft | undefined>(undefined);
  let saving = $state(false);
  let refused = $state<Record<string, boolean>>({});
  let message = $state('');
  let failed = $state(false);
  /** Whether the extension may operate the chosen printer; undefined while unknown. */
  let mayOperate = $state<boolean | undefined>(undefined);

  const printers = $derived(host.fleet.devices.map((d) => ({ id: d.id, name: d.name })));
  const printer = $derived(printerChoices(draft?.printer ?? '', printers));
  const watched = $derived(printerOf(draft?.printer ?? '', printers));
  const locked = $derived(instance?.source === 'file');
  const dirty = $derived(instance !== undefined && draft !== undefined && changed(instance.config, draft));
  const ready = $derived(dirty && draft !== undefined && valid(draft) && !Object.values(refused).some(Boolean));

  const load = async (signal?: AbortSignal): Promise<void> => {
    try {
      const read = await readInstance(host, signal);
      instance = read;
      draft = draftOf(read.config);
      message = Date.now() - savedAt < SAVED_FOR ? t('page.saved') : '';
      failed = false;
    } catch (error) {
      if (signal?.aborted) return;
      failed = true;
      message = t(`page.read.${refusalOf(error) === 'forbidden' ? 'forbidden' : 'failed'}`);
    }
  };

  onMount(() => {
    const stop = new AbortController();
    void load(stop.signal);

    return () => stop.abort();
  });

  // The status route answers for one printer; it says whether the grant is there.
  $effect(() => {
    const id = watched?.id;
    const stop = new AbortController();
    mayOperate = undefined;
    if (id !== undefined) {
      readStatus(id, stop.signal)
        .then((status) => (mayOperate = status.can_pause))
        .catch(() => undefined);
    }

    return () => stop.abort();
  });

  const save = async (event: SubmitEvent): Promise<void> => {
    event.preventDefault();
    if (!instance || !draft || !ready) return;
    saving = true;
    message = '';
    failed = false;
    try {
      const written = await writeConfig(host, instance, configOf(instance.config, draft));
      instance = written;
      draft = draftOf(written.config);
      savedAt = Date.now();
      message = t('page.saved');
    } catch (error) {
      failed = true;
      message = t(`page.save.${refusalOf(error)}`);
    } finally {
      saving = false;
    }
  };

  const labelOf = (value: string): string => {
    if (value === ONLY) return t('page.printer.only');
    const choice = printer.choices.find((c) => c.value === value);

    return choice?.printer?.name ?? t('page.printer.gone', { name: value });
  };

  const actionItems = ACTIONS.map((value) => ({ value, label: t(`page.action.${value}`) }));
  const printerItems = $derived(printer.choices.map((c) => ({ value: c.value, label: labelOf(c.value) })));
  const frameItems = Array.from({ length: LIMITS.frames.max }, (_, i) => ({
    value: String(i + 1),
    label: String(i + 1),
  }));
</script>

{#snippet choice(
  label: string,
  value: string,
  items: { value: string; label: string }[],
  onchange: (next: string) => void,
)}
  <Select {value} {items} disabled={locked || saving} onValueChange={onchange}>
    <SelectTrigger class="w-full max-w-md" aria-label={label}><SelectValue /></SelectTrigger>
    <SelectContent>
      {#each items as item (item.value)}
        <SelectItem value={item.value} label={item.label}>{item.label}</SelectItem>
      {/each}
    </SelectContent>
  </Select>
{/snippet}

<form onsubmit={(event) => void save(event)} novalidate data-part="bedguard-settings">
  <SettingsPane title={t('page.title')} description={t('page.about')} edged>
    <div class="flex max-w-3xl flex-col gap-section-gap p-panel-padding-mobile @lg/pane:p-panel-padding">
      {#if draft === undefined}
        <p class={failed ? 'text-destructive' : 'text-muted-foreground'} role="status">
          {message === '' ? t('tab.reading') : message}
        </p>
      {:else}
        <SettingsRow label={t('page.action')} description={t('page.action.about')}>
          {#snippet control()}
            {#if draft}
              {@render choice(t('page.action'), draft.action, actionItems, (next) => {
                if (draft) draft.action = next as Action;
              })}
            {/if}
          {/snippet}
        </SettingsRow>
        {#if watched && mayOperate === false && (draft.action === 'pause' || (draft.material_check && draft.action !== 'off'))}
          <p class="text-sm text-destructive" data-part="no-grant">
            {t(draft.action === 'pause' ? 'page.noGrant.pause' : 'page.noGrant.material', { name: watched.name })}
          </p>
        {:else if watched && mayOperate === true && draft.action === 'warn'}
          <p class="text-sm" data-part="only-warns">{t('page.onlyWarns')}</p>
        {/if}
        <SettingsRow label={t('page.printer')} description={t('page.printer.about')}>
          {#snippet control()}
            {@render choice(t('page.printer'), printer.chosen, printerItems, (next) => {
              if (draft) draft.printer = next === ONLY ? '' : next;
            })}
          {/snippet}
        </SettingsRow>
        <SettingsRow layout="switch" label={t('page.material')} description={t('page.material.about')}>
          {#snippet control()}
            <Switch
              aria-label={t('page.material')}
              checked={draft?.material_check ?? true}
              disabled={locked || saving}
              onCheckedChange={(next: boolean) => {
                if (draft) draft.material_check = next;
              }}
            />
          {/snippet}
        </SettingsRow>
        {#each ['tolerance', 'sensitivity'] as const as key (key)}
          <SettingsRow label={t(`page.${key}`)} description={t(`page.${key}.about`)}>
            {#snippet control()}
              {#if draft}
                <SliderField
                  class="w-full max-w-md"
                  label={t(`page.${key}`)}
                  unit={key === 'tolerance' ? '%' : ''}
                  value={draft[key]}
                  min={LIMITS[key].min}
                  max={LIMITS[key].max}
                  step={1}
                  disabled={locked || saving}
                  onCommit={(next) => {
                    if (draft) draft[key] = next;
                  }}
                  onRefusal={(is) => {
                    refused[key] = is;
                  }}
                />
              {/if}
            {/snippet}
          </SettingsRow>
        {/each}
        <SettingsRow label={t('page.frames')} description={t('page.frames.about')}>
          {#snippet control()}
            {#if draft}
              {@render choice(t('page.frames'), String(draft.frames), frameItems, (next) => {
                if (draft) draft.frames = Number(next);
              })}
            {/if}
          {/snippet}
        </SettingsRow>
        <p class="text-sm text-muted-foreground">{t('page.elsewhere')}</p>
      {/if}
    </div>
    {#snippet actions()}
      {#if locked}
        <p class="text-sm text-muted-foreground" data-part="locked">{t('page.locked')}</p>
      {:else}
        <div class="flex flex-wrap items-center gap-3">
          <Button type="submit" disabled={!ready || saving}>{t('page.save')}</Button>
          {#if draft !== undefined && message !== ''}
            <p class={failed ? 'text-sm text-destructive' : 'text-sm'} role="status">{message}</p>
          {/if}
          {#if draft !== undefined && failed}
            <Button type="button" variant="secondary" onclick={() => void load()}>{t('page.reload')}</Button>
          {/if}
        </div>
      {/if}
    {/snippet}
  </SettingsPane>
</form>
