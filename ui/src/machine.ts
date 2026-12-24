// The printer as position.ts drives it, over the page's own client: every
// command goes out under the person who is signed in.
import type { ModuleHost } from '@prusa/connect-ui/slots';

import type { Machine } from './position';

type Client = Pick<ModuleHost, 'client'>['client'];

/** An idempotency key; randomUUID needs HTTPS, getRandomValues does not. */
const freshKey = (): string =>
  Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, '0')).join('');

export const machineOf = (client: Client, deviceId: string): Machine => ({
  read: async (signal) => {
    const device = await client.getDevice({ path: { device_id: deviceId } }, signal);
    const state: unknown = device.state['/state'];
    const z: unknown = device.state['/axis/z'];

    return {
      state: typeof state === 'string' ? state : undefined,
      z: typeof z === 'number' && Number.isFinite(z) ? z : undefined,
    };
  },
  send: (verb, args, signal) =>
    client.sendDeviceCommand(
      {
        path: { device_id: deviceId },
        body: args === undefined ? { verb, key: freshKey() } : { verb, args, key: freshKey() },
      },
      signal,
    ),
  now: () => Date.now(),
  sleep: (ms, signal) =>
    new Promise((resolve, reject) => {
      const timer = setTimeout(resolve, ms);
      signal.addEventListener(
        'abort',
        () => {
          clearTimeout(timer);
          reject(signal.reason as Error);
        },
        { once: true },
      );
    }),
});
