import React, { useCallback, useEffect, useState } from 'react';
import { message } from '../bridge/api';
import { ask } from '../state/confirmation';
import { useMounted } from '../state/useMounted';
import { runJob } from '../state/jobs';
import { Banner } from '../ui/Banner';
import { Button } from '../ui/Button';
import { Panel } from '../ui/Panel';
import { SettingsRow } from '../ui/SettingsRow';
import { meshcoreLayout } from './catalog/layout';
import { coreRequest } from './model';
import { coreOutcome, plainCoreRefusal } from '../bridge/errors';
import { clockDifference, readClock, syncClock, type ClockReading, type Companion } from './units/meshcore';
import type { SectionPanelProps } from './Configuration';

/**
 * The radio's clock beside this computer's, with a sync action. Setting the clock is not a value to edit and review,
 * so it asks for confirmation and runs at once (docs/ux/05 §3.10).
 */
export function ClockPanel({
  radio,
  companion,
  reloadKey,
  filter,
  arrival,
  embedded = false,
}: SectionPanelProps & { radio: string; companion: Companion; embedded?: boolean }) {
  const [entry] = meshcoreLayout.entries('clock'),
    title = meshcoreLayout.panelTitle('clock');
  const mounted = useMounted();
  const [reading, setReading] = useState<ClockReading>(),
    [problem, setProblem] = useState<{ title: string; text: string }>(),
    [syncing, setSyncing] = useState(false);
  const read = useCallback(async () => {
    try {
      const v = await readClock(coreRequest(radio));
      if (!mounted.current) return;
      setReading(v);
      setProblem(undefined);
    } catch (e) {
      if (mounted.current) setProblem({ title: 'The clock could not be read', text: message(e) });
    }
  }, [radio, mounted]);
  useEffect(() => {
    void read();
  }, [read, reloadKey]);
  const sync = async () => {
    const agreed = await ask({
      title: 'Set the radio clock?',
      text: 'The radio takes over the time of this computer.',
      facts: [['Radio', radio]],
      confirm: 'Set the clock',
    });
    if (!agreed) return;
    setSyncing(true);
    try {
      const v = await runJob(
        `Setting the ${title.toLowerCase()}`,
        radio,
        () => syncClock(coreRequest(radio), companion),
        (error) => coreOutcome(error) === 'unverified',
      );
      if (!mounted.current) return;
      setReading(v);
      setProblem(undefined);
    } catch (e) {
      const text = message(e);
      if (mounted.current)
        setProblem(
          coreOutcome(text) === 'unverified'
            ? { title: 'Written, unverified', text: `${text}. The clock may or may not be set. Read it again to see.` }
            : { title: 'The clock was not set', text: plainCoreRefusal(text) },
        );
    } finally {
      if (mounted.current) setSyncing(false);
    }
  };
  if (filter && !filter.has(entry.path)) return null;
  return (
    <Panel title={title} id={embedded ? undefined : 'cfg-clock'} loading={!reading && !problem}>
      {problem && (
        <Banner
          variant="error"
          inline
          title={problem.title}
          actions={
            <Button size="sm" onClick={() => void read()}>
              Read again
            </Button>
          }
        >
          {problem.text}
        </Banner>
      )}
      {reading && (
        <SettingsRow
          label={entry.label}
          description={entry.help}
          more={entry.more}
          highlighted={!!filter}
          arrival={arrival?.path === entry.path ? arrival : undefined}
          control={(link) => (
            <div className="cfg-action">
              <output id={link.id}>
                {new Date(reading.radioSeconds * 1000).toLocaleString()}
                <span className="muted">{clockDifference(reading)}</span>
              </output>
              <Button size="sm" busy={syncing} onClick={() => void sync()}>
                Sync clock
              </Button>
            </div>
          )}
        />
      )}
    </Panel>
  );
}
