import React, { useMemo, useState } from 'react';
import { api } from '../../bridge/api';
import { save } from '../../bridge/native';
import type { Protocol } from '../../bridge/types';
import { useLongOp } from '../../state/useLongOp';
import { Button } from '../../ui/Button';
import { EmptyState } from '../../ui/EmptyState';
import { InfoButton } from '../../ui/InfoButton';
import { Panel } from '../../ui/Panel';
import { ActionStatus, waitReason } from '../ActionStatus';
import { meshcoreBackup, meshtasticBackup } from './backup';
import { CreateBackup } from './CreateBackup';
import { RestoreBackup } from './RestoreBackup';
import '../features.css';

/**
 * Maintenance (docs/ux/03 §4.7): back up and restore the settings of the selected radio, and export a report of them.
 * The page stays mounted while it is hidden or the radio is away, because a restore can restart the radio.
 */
export function MaintenancePage({
  radio,
  protocol,
  ready,
  maxChannels,
}: {
  radio: string;
  protocol: Protocol;
  ready: boolean;
  /** Channel slots of a MeshCore companion. */
  maxChannels: number;
}) {
  const model = useMemo(
    () => (protocol === 'meshcore' ? meshcoreBackup(radio) : meshtasticBackup(radio)),
    [radio, protocol],
  );
  if (protocol === 'raw')
    return (
      <EmptyState icon="wrench" title="Nothing to maintain here">
        A raw console session has no settings. Connect a Meshtastic or MeshCore radio to back it up.
      </EmptyState>
    );
  const offline = ready ? undefined : 'Connect the radio first.';
  return (
    <div className="feature-columns">
      <div className="feature-page">
        <CreateBackup radio={radio} protocol={protocol} model={model} maxChannels={maxChannels} offline={offline} />
        <ReportPanel radio={radio} offline={offline} />
      </div>
      <RestoreBackup radio={radio} protocol={protocol} model={model} offline={offline} />
    </div>
  );
}

function ReportPanel({ radio, offline }: { radio: string; offline?: string }) {
  const op = useLongOp({ radio }),
    [result, setResult] = useState('');
  const create = () =>
    void op.start('Creating the configuration report', async () => {
      setResult('');
      const report = await api('settings/report', radio);
      setResult((await save('settings', JSON.stringify(report, null, 2))) ? 'Report saved.' : 'Nothing was saved.');
    });
  return (
    <Panel
      title="Configuration report"
      actions={
        <InfoButton label="Configuration report">
          A readable file with the settings this radio reports. Keys and passwords are left out. It helps when you ask
          someone for advice, but it cannot be restored.
        </InfoButton>
      }
    >
      <div className="feature-body">
        <div className="feature-actions">
          <Button icon="file-text" onClick={create} busy={!!op.pending} disabledReason={offline ?? waitReason(op)}>
            Export configuration report…
          </Button>
        </div>
        <ActionStatus op={op} result={result} />
      </div>
    </Panel>
  );
}
