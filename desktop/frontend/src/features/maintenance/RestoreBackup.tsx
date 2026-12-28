import React, { useState } from 'react';
import { message } from '../../bridge/api';
import { openBackup } from '../../bridge/native';
import type { Protocol } from '../../bridge/types';
import { notEditable } from '../../config/catalog/layout';
import { notRestorable } from '../../config/impact';
import { settingsWritten } from '../../state/writes';
import { useLongOp } from '../../state/useLongOp';
import { Banner } from '../../ui/Banner';
import { Button } from '../../ui/Button';
import { FactList, type Fact } from '../../ui/FactList';
import { Field } from '../../ui/Field';
import { InfoButton } from '../../ui/InfoButton';
import { Panel } from '../../ui/Panel';
import { SecretField } from '../../ui/SecretField';
import { Tag } from '../../ui/Tag';
import { ActionStatus, waitReason } from '../ActionStatus';
import { passphraseProblem, plainBackup, type BackupModel } from './backup';
import { restoreQuestion, type RestorePlan, type RestoreSection } from './restore';

const neverRestored: Record<Protocol, Fact[]> = {
  raw: [],
  meshcore: notRestorable.map(([label, value]) => ({ label, value })),
  meshtastic: notEditable.map(({ title, reason }) => ({ label: title, value: reason })),
};

/**
 * Restores a backup one section at a time. Nothing is written before the differences were shown and the person agreed
 * to a section; afterwards the differences are read again, because every restore needs a fresh comparison.
 */
export function RestoreBackup({
  radio,
  protocol,
  model,
  offline,
}: {
  radio: string;
  protocol: Protocol;
  model: BackupModel;
  offline?: string;
}) {
  const [unverified, setUnverified] = useState(false);
  const op = useLongOp({ format: plainBackup, radio });
  const [bundle, setBundle] = useState(''),
    [passphrase, setPassphrase] = useState(''),
    [plan, setPlan] = useState<RestorePlan>(),
    [compareError, setCompareError] = useState(''),
    [result, setResult] = useState('');
  const reset = () => {
    setPlan(undefined);
    setCompareError('');
    setResult('');
    setUnverified(false);
  };
  const choose = () =>
    void op.start('Opening the backup', async () => {
      const chosen = await openBackup();
      if (!chosen) return;
      reset();
      setBundle(chosen);
    });
  const compare = () =>
    void op.start('Comparing the backup with the radio', async () => {
      reset();
      setPlan(await model.preview({ bundle, passphrase }));
    });
  const restore = (current: RestorePlan, s: RestoreSection) =>
    void op.start(
      `Restoring ${s.title}`,
      async () => {
        reset();
        try {
          await model.restore({ bundle, passphrase }, current, s);
          setResult(`${s.title} was restored and checked.`);
        } catch (e) {
          setUnverified(model.outcome(message(e)) === 'unverified');
          throw e;
        } finally {
          try {
            setPlan(await model.preview({ bundle, passphrase }));
          } catch (e) {
            setCompareError(plainBackup(message(e)));
          }
          settingsWritten(radio);
        }
      },
      restoreQuestion(s, radio),
    );
  const blocked = offline ?? waitReason(op);
  return (
    <Panel
      title="Restore a backup"
      actions={
        <InfoButton label="Restore a backup">
          <p>
            Choose the file, enter its passphrase and look at what differs. You then restore one part at a time, and
            MeshBridge checks each part on the radio.
          </p>
          <p>A backup only fits the radio and firmware version it was made with.</p>
        </InfoButton>
      }
    >
      <form
        className="feature-form feature-body"
        onSubmit={(e) => {
          e.preventDefault();
          compare();
        }}
      >
        <div className="feature-actions">
          <Button onClick={choose} disabledReason={waitReason(op)}>
            Choose backup file…
          </Button>
          <span className="feature-note" role="status">
            {bundle ? 'Backup file chosen.' : 'No file chosen yet.'}
          </span>
        </div>
        <Field label="Passphrase of the backup">
          {(link) => (
            <SecretField
              id={link.id}
              value={passphrase}
              disabledReason={op.pending && 'The backup is in use.'}
              onChange={(v) => {
                reset();
                setPassphrase(v);
              }}
            />
          )}
        </Field>
        <div className="feature-actions">
          <Button
            type="submit"
            variant="primary"
            disabledReason={blocked ?? (bundle ? passphraseProblem(passphrase) : 'Choose a backup file first.')}
          >
            Show differences
          </Button>
        </div>
        <ActionStatus op={op} result={result} unverified={unverified} />
        {compareError && (
          <Banner variant="error" raised inline title="The differences could not be read again">
            {compareError}
          </Banner>
        )}
        {plan && <Differences plan={plan} blocked={blocked} onRestore={(s) => restore(plan, s)} />}
        <details>
          <summary>What a backup never restores</summary>
          <FactList facts={neverRestored[protocol]} />
        </details>
      </form>
    </Panel>
  );
}

function Differences({
  plan,
  blocked,
  onRestore,
}: {
  plan: RestorePlan;
  blocked?: string;
  onRestore: (s: RestoreSection) => void;
}) {
  return (
    <>
      <p role="status">
        {plan.sections.length
          ? `This backup${plan.source ? ` of ${plan.source}` : ''} differs from the radio. Restore the parts you want, from top to bottom.`
          : 'The radio already has these settings.'}
      </p>
      {plan.sections.length > 0 && (
        <ul className="feature-list" aria-label="Differences">
          {plan.sections.map((s) => (
            <li key={s.id}>
              <div className="feature-list__head">
                <h3>{s.title}</h3>
                {s.restarts && <Tag tone="warning">Restarts radio</Tag>}
                <Button
                  size="sm"
                  aria-label={`Restore ${s.title}`}
                  disabledReason={blocked}
                  onClick={() => onRestore(s)}
                >
                  Restore
                </Button>
              </div>
              <FactList
                facts={[
                  ...s.changes.map((c) => ({ label: c.label, value: `${c.current} → ${c.next}` })),
                  ...s.secrets.map((label) => ({ label, value: 'Differs (not shown)' })),
                ]}
              />
            </li>
          ))}
        </ul>
      )}
      {plan.skipped.length > 0 && (
        <details>
          <summary>
            {plan.skipped.length === 1 ? '1 difference is' : `${plan.skipped.length} differences are`} not restored
          </summary>
          <FactList facts={plan.skipped.map(({ label, reason }) => ({ label, value: reason }))} />
        </details>
      )}
    </>
  );
}
