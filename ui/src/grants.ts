// Bed Guard pauses a print by itself only on a printer it may operate. The
// core gives a module no such right when it is installed, so the tab has a
// switch that writes it and takes it away again: an operator edge from the
// printer to this module's own instance, which the host names host.self.
// A person who may not write grants is refused by the core, and the tab
// shows that refusal. The same way as the core's own simple-queue extension.
import type { ModuleHost } from '@prusa/connect-ui/slots';

type Host = Pick<ModuleHost, 'client' | 'self'>;

/** Lets the extension pause prints on the printer by itself. */
export const allowPause = async (host: Host, deviceId: string): Promise<void> => {
  await host.client.writeGrant({
    path: { object_type: 'device', object_id: deviceId },
    body: { relation: 'operator', subject: host.self },
  });
};

/** Takes that back. */
export const disallowPause = async (host: Host, deviceId: string): Promise<void> => {
  await host.client.withdrawGrant({
    path: { object_type: 'device', object_id: deviceId },
    query: { relation: 'operator', subject: host.self },
  });
};

/** Whether the person on the page may switch it: only who administers the printer. */
export const mayAllow = async (host: Host, deviceId: string): Promise<boolean> => {
  const device = await host.client.getDevice({ path: { device_id: deviceId } });

  return device.actions?.includes('administer') ?? false;
};
