// The extension's own instance, read and written over the page's client under
// the name and the rights of the person who is signed in. The process has no
// part in it. The core refuses a person who may not configure extensions, a
// change on top of somebody else's, and an instance set in the server's file.
import { ApiError } from '@prusa/connect';
import type { ModuleHost } from '@prusa/connect-ui/slots';

type Client = ModuleHost['client'];
type Host = Pick<ModuleHost, 'client' | 'self'>;
export type Instance = Awaited<ReturnType<Client['getResource']>>;
type Path = Parameters<Client['putResource']>[0]['path'];

const pathOf = (self: string): Path => {
  const cut = self.indexOf(':');

  return { kind: self.slice(0, cut) as Path['kind'], name: self.slice(cut + 1) };
};

export const readInstance = (host: Host, signal?: AbortSignal): Promise<Instance> =>
  host.client.getResource({ path: pathOf(host.self) }, signal);

/**
 * Replaces the configuration and answers the instance as it is then. The write
 * replaces the whole declaration: what is left out is reset, so the rest goes
 * back as it was read, the way the core's own settings form does it.
 */
export const writeConfig = (host: Host, instance: Instance, config: Record<string, unknown>): Promise<Instance> =>
  host.client.putResource({
    path: pathOf(host.self),
    header: { 'If-Match': `"${instance.version}"` },
    body: {
      type: instance.type,
      enabled: instance.enabled,
      required: instance.required,
      config,
      hidden_contributions: instance.hidden_contributions ?? [],
      ...(instance.runtime === 'service'
        ? { memory_mib: instance.memory_mib ?? 0, on_over_memory: instance.on_over_memory ?? 'stop' }
        : {}),
      ...(instance.switch_off === undefined ? {} : { switch_off: instance.switch_off }),
    },
  });

/** Why a read or a write was refused: the key of its text. */
export const refusalOf = (error: unknown): 'conflict' | 'forbidden' | 'failed' => {
  if (!(error instanceof ApiError)) return 'failed';
  if (error.status === 412) return 'conflict';

  return error.status === 403 ? 'forbidden' : 'failed';
};
