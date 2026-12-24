import { defineModule } from '@prusa/connect-ui/slots';

import { BedTab } from './bed-tab';
import { holdHost } from './host';
import { SettingsPage } from './settings-page';
import './styles.css';

export default defineModule((host) => {
  holdHost(host);

  host.register.deviceTab('bedguard', BedTab);
  host.register.settings('options', SettingsPage);
});
