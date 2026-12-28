import React, { useCallback, useState } from 'react';
import { api } from '../../bridge/api';
import { RANGES, seconds, type MetricInfo, type ObservedNode, type Series } from '../../observe/contract';
import { chartSvg } from '../../observe/draw';
import { seriesRuns } from '../../observe/geo';
import { Banner } from '../../ui/Banner';
import { Combobox } from '../../ui/Combobox';
import { EmptyState } from '../../ui/EmptyState';
import { Field } from '../../ui/Field';
import { Segmented } from '../../ui/Segmented';
import { Select } from '../../ui/Select';
import { Table } from '../../ui/Table';
import { duration } from '../format';
import { TechnicalDetails } from '../TechnicalDetails';
import { Drawing } from './Drawing';
import { metricText, metricTitle, nodeName, shortNode, valueText } from './observations';
import { useObserved } from './useObservations';

type Point = { t: number; v: number };
type Row = { at: number; value: string };
/** As many readings as the list shows; an export has all of them. */
const listed = 500;

/** What one node measured over time. A pause stays a pause; nothing is filled in. */
export function TelemetryTab({
  radio,
  nodes,
  node,
  onNode,
}: {
  radio: string;
  nodes: ObservedNode[];
  node: string;
  onNode: (node: string) => void;
}) {
  const [wanted, setWanted] = useState(''),
    [range, setRange] = useState(86400),
    [view, setView] = useState<'chart' | 'list'>('chart');
  const metrics = useObserved(
    useCallback(async () => {
      if (!node) return undefined;
      const found = await api<MetricInfo[] | null>(`observe/telemetry/metrics?node=${encodeURIComponent(node)}`, radio);
      return { of: node, found: found ?? [] };
    }, [radio, node]),
    10000,
  );
  const known = metrics.value?.of === node ? metrics.value.found : undefined,
    metric = known?.find((m) => m.metric === wanted) ?? known?.[0],
    id = metric?.metric;
  const reading = useObserved(
    useCallback(async () => {
      if (!node || !id) return undefined;
      const to = Date.now(),
        from = to - range * 1000;
      const series = await api<Series>(
        `observe/telemetry?node=${encodeURIComponent(node)}&metric=${encodeURIComponent(id)}&from=${from}&to=${to}&limit=10000`,
        radio,
      );
      const points = (series.points ?? []).map((p) => ({ t: seconds(p.t) ?? NaN, v: p.v }));
      return { of: `${node} ${id} ${range}`, unit: series.unit, runs: seriesRuns(points), from, to };
    }, [radio, node, id, range]),
    10000,
  );
  const shown = reading.value?.of === `${node} ${id} ${range}` ? reading.value : undefined;
  const make = useCallback(
    () => chartSvg(metricTitle(id!, shown!.unit), shown!.unit, shown!.runs, shown!.from / 1000, shown!.to / 1000),
    [id, shown],
  );
  const error = metrics.error || reading.error;
  return (
    <div className="nodes__main">
      <div className="nodes__tools">
        <Field label="Node">
          {(link) => (
            <Combobox
              {...link}
              label="Nodes with readings"
              placeholder="Name or ID"
              value={node}
              onChange={onNode}
              options={nodes.map((n) => ({ value: n.node, label: nodeName(n), description: shortNode(n.node) }))}
            />
          )}
        </Field>
        {!!known?.length && (
          <Field label="Reading">
            {(link) => (
              <Select
                {...link}
                value={id!}
                onChange={setWanted}
                options={known.map((m) => ({ value: m.metric, label: metricText(m.metric) }))}
              />
            )}
          </Field>
        )}
        <Field label="Time">
          {(link) => (
            <Select
              {...link}
              value={String(range)}
              onChange={(v) => setRange(Number(v))}
              options={RANGES.map(([label, value]) => ({ value: String(value), label }))}
            />
          )}
        </Field>
        <Segmented
          legend="Show the readings as"
          hideLegend
          value={view}
          onChange={setView}
          options={[
            { value: 'chart', label: 'Chart' },
            { value: 'list', label: 'List' },
          ]}
        />
      </div>
      {error && (
        <Banner variant="error" inline title="The readings could not be read">
          <TechnicalDetails>{error}</TechnicalDetails>
        </Banner>
      )}
      {!node ? (
        <EmptyState icon="activity" title="Choose a node">
          Then you see how its battery, its signal and its sensors changed over time.
        </EmptyState>
      ) : known && !known.length ? (
        <EmptyState icon="activity" title="No readings from this node">
          Not every node sends measurements. They appear here when it does.
        </EmptyState>
      ) : (
        shown &&
        id && (
          <>
            <Summary metric={id} unit={shown.unit} runs={shown.runs} />
            {view === 'chart' ? (
              <Drawing make={make} className="nodes__chart" />
            ) : (
              <Table
                caption={metricTitle(id, shown.unit)}
                rows={rowsOf(id, shown.unit, shown.runs)}
                rowKey={(r) => String(r.at)}
                empty={<p className="feature-note">Nothing was measured in this time.</p>}
                columns={[
                  {
                    key: 'at',
                    header: 'Time',
                    rowHeader: true,
                    render: (r) => new Date(r.at * 1000).toLocaleString(),
                  },
                  { key: 'value', header: 'Value', align: 'end', render: (r) => r.value },
                ]}
              />
            )}
          </>
        )
      )}
    </div>
  );
}

function Summary({ metric, unit, runs }: { metric: string; unit: string; runs: Point[][] }) {
  const points = runs.flat();
  if (!points.length) return <p role="status">Nothing was measured in this time.</p>;
  const text = (v: number) => valueText(metric, unit, v),
    values = points.map((p) => p.v);
  const low = values.reduce((a, b) => Math.min(a, b)),
    high = values.reduce((a, b) => Math.max(a, b));
  const pauses = runs.length - 1;
  return (
    <p role="status">
      Now <strong>{text(values.at(-1)!)}</strong>, lowest {text(low)}, highest {text(high)}. {points.length}{' '}
      {points.length === 1 ? 'reading' : 'readings'}
      {pauses > 0 && `, ${pauses} ${pauses === 1 ? 'pause' : 'pauses'}`}.
    </p>
  );
}

/** The newest readings first, with a row for every pause between them. */
function rowsOf(metric: string, unit: string, runs: Point[][]): Row[] {
  const rows = runs.flatMap((run, i) => {
    const before = runs[i - 1]?.at(-1);
    return [
      ...(before
        ? [{ at: before.t + 0.5, value: `No readings for ${duration(Math.round(run[0].t - before.t))}` }]
        : []),
      ...run.map((p) => ({ at: p.t, value: valueText(metric, unit, p.v) })),
    ];
  });
  return rows.reverse().slice(0, listed);
}
