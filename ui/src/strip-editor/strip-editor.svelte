<!--
  The fields of one printer's strip: controller, LEDs, first LED, gap and
  direction, presets, a preview of the cut and a test button per slot. The
  parent owns the draft and saving.
-->
<script lang="ts">
  import { Button, Checkbox, Input, Label } from '@prusa/connect-ui/primitives';

  import { cut, presets } from '../api';
  import { type Draft, whole } from '../draft';
  import { heldHost } from '../host';

  interface Props {
    id: string;
    draft: Draft;
    controllers: number[];
    /** Controllers whose address is not usable; shown, not selectable. */
    refused?: number[];
    slots: number;
    busy: boolean;
    /** The draft is what is saved, so a test lights what is shown. */
    saved: boolean;
    testing: number;
    onTest: (slot: number) => void;
  }

  let {
    id,
    draft = $bindable(),
    controllers,
    refused = [],
    slots,
    busy,
    saved,
    testing,
    onTest,
  }: Props = $props();

  const t = heldHost().t;

  const plan = $derived(
    cut({ leds: whole(draft.leds), gap: whole(draft.gap), reverse: draft.reverse }, slots),
  );

  const typed = (key: 'leds' | 'first' | 'gap') => (e: Event) => {
    draft[key] = (e.currentTarget as HTMLInputElement).value;
  };
</script>

<div class="flex flex-col gap-3 text-sm">
  <div class="grid grid-cols-2 gap-3 @lg/pane:grid-cols-4">
    <label class="flex flex-col gap-1">
      <span class="text-muted-foreground">{t('field.controller')}</span>
      <select
        class="h-9 rounded-md border border-input bg-background px-2"
        bind:value={draft.controller}
        disabled={busy}
      >
        {#each controllers as n (n)}
          <option value={String(n)}>{t('field.controllerN', { n })}</option>
        {/each}
        {#each refused as n (n)}
          {#if String(n) === draft.controller}
            <option value={String(n)} disabled>{t('refused.option', { n })}</option>
          {/if}
        {/each}
      </select>
    </label>
    <label class="flex flex-col gap-1">
      <span class="text-muted-foreground">{t('field.leds')}</span>
      <Input inputmode="numeric" value={draft.leds} oninput={typed('leds')} disabled={busy} />
    </label>
    <label class="flex flex-col gap-1">
      <span class="text-muted-foreground">{t('field.first')}</span>
      <Input inputmode="numeric" value={draft.first} oninput={typed('first')} disabled={busy} />
    </label>
    <label class="flex flex-col gap-1">
      <span class="text-muted-foreground">{t('field.gap')}</span>
      <Input inputmode="numeric" value={draft.gap} oninput={typed('gap')} disabled={busy} />
    </label>
  </div>

  <div class="flex flex-wrap items-center gap-3">
    <div class="flex items-center gap-2">
      <Checkbox id={`rev-${id}`} bind:checked={draft.reverse} disabled={busy} />
      <Label for={`rev-${id}`}>{t('field.reverse')}</Label>
    </div>
    <span class="text-muted-foreground">{t('preset.label')}</span>
    {#each presets as preset (preset.key)}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        disabled={busy}
        onclick={() => {
          draft.leds = String(preset.leds);
          draft.gap = String(preset.gap);
        }}
      >
        {t(preset.key)}
      </Button>
    {/each}
  </div>

  {#if plan}
    <div
      class="flex h-5 w-full overflow-hidden rounded-sm border border-border"
      role="img"
      aria-label={t('preview.label')}
    >
      {#each plan as segment, i (i)}
        <div
          class={segment.slot === 0
            ? 'bg-muted'
            : 'flex items-center justify-center border-l border-border bg-background text-xs first:border-l-0'}
          style={`flex: ${segment.width} 0 0`}
        >
          {#if segment.slot > 0}{segment.slot}{/if}
        </div>
      {/each}
    </div>
    <p class="text-xs text-muted-foreground">
      {t('preview.note', { leds: whole(draft.leds) })}
    </p>
  {:else}
    <p class="text-xs text-destructive">{t('preview.invalid', { slots })}</p>
  {/if}

  <div class="flex flex-wrap items-center gap-2">
    <span class="text-muted-foreground">{t('test.label')}</span>
    {#each Array.from({ length: slots }, (_, i) => i + 1) as slot (slot)}
      <Button
        type="button"
        variant="secondary"
        size="sm"
        disabled={busy || testing > 0 || !saved}
        onclick={() => onTest(slot)}
      >
        {slot}
      </Button>
    {/each}
    {#if !saved}
      <span class="text-xs text-muted-foreground">{t('test.saveFirst')}</span>
    {/if}
  </div>
</div>
