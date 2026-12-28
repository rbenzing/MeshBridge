import React, { useState } from 'react';
import { plainCoreRefusal } from '../../bridge/errors';
import { save } from '../../bridge/native';
import { advertWarning } from '../../config/impact';
import { coreRequest } from '../../config/model';
import { useLongOp } from '../../state/useLongOp';
import { Button } from '../../ui/Button';
import { InfoButton } from '../../ui/InfoButton';
import { Panel } from '../../ui/Panel';
import { ActionStatus, waitReason } from '../ActionStatus';
import { cardRoute } from './contacts';

/** Sends this radio's advert, or saves it as a card for someone to import. */
export function AnnouncePanel({
  radio,
  identity,
  unavailable,
}: {
  radio: string;
  identity: string;
  unavailable?: string;
}) {
  const op = useLongOp({ format: plainCoreRefusal, radio }),
    [result, setResult] = useState('');
  const blocked = unavailable ?? waitReason(op);
  const announce = (flood: boolean) =>
    void op.start(
      'Announcing this radio',
      async () => {
        setResult('');
        await coreRequest(radio)('meshcore/advert', { identity, flood, confirm: true });
        setResult(`Sent to ${flood ? 'the whole mesh' : 'radios nearby'}. The radio cannot tell who received it.`);
      },
      {
        title: 'Announce this radio?',
        text: advertWarning,
        facts: [
          ['Radio', radio],
          ['Sent to', flood ? 'The whole mesh; repeaters pass it on' : 'Radios in direct range'],
        ],
        confirm: 'Announce',
      },
    );
  const exportCard = () =>
    void op.start('Saving the contact card', async () => {
      setResult('');
      const { advert } = await coreRequest(radio)<{ advert: string }>(cardRoute(identity));
      setResult((await save('meshcore-advert', advert + '\n')) ? 'Your contact card was saved.' : 'Nothing was saved.');
    });
  return (
    <Panel
      title="Announce this radio"
      actions={
        <InfoButton label="Announce this radio">
          <p>Others can add this radio as a contact when they hear its announcement or import its card.</p>
          <p>{advertWarning}</p>
        </InfoButton>
      }
    >
      <div className="feature-body">
        <div className="feature-actions">
          <Button disabledReason={blocked} onClick={() => announce(false)}>
            Announce nearby
          </Button>
          <Button disabledReason={blocked} onClick={() => announce(true)}>
            Announce to the whole mesh
          </Button>
          <Button variant="ghost" disabledReason={blocked} onClick={exportCard}>
            Export my contact card…
          </Button>
        </div>
        {unavailable && <p className="feature-note">{unavailable}</p>}
        <ActionStatus op={op} result={result} />
      </div>
    </Panel>
  );
}
