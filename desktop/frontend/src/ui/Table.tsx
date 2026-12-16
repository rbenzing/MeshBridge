import React, { type ReactNode } from 'react';
import { Icon } from './Icon';
import './Table.css';

export type Column<T> = {
  key: string;
  header: string;
  align?: 'start' | 'end';
  sortable?: boolean;
  render: (row: T) => ReactNode;
  /** Row header cell (th scope="row"), usually the name column. */
  rowHeader?: boolean;
};
export type Sort = { key: string; direction: 'ascending' | 'descending' };

/**
 * Table (04 §5.15): a plain <table> with a caption, sticky header, 32 px rows, numbers right-aligned with units in
 * the header ("SNR (dB)"), sortable headers (button in th with aria-sort), selected row (aria-selected only in
 * selectable grids; here a highlight plus the caller's visible state). Empty and loading content come from
 * EmptyState and Skeleton through `empty`.
 */
export function Table<T>({
  caption,
  captionHidden = false,
  columns,
  rows,
  rowKey,
  sort,
  onSort,
  selectedKey,
  empty,
}: {
  caption: string;
  captionHidden?: boolean;
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string;
  sort?: Sort;
  onSort?: (key: string) => void;
  selectedKey?: string;
  empty?: ReactNode;
}) {
  return (
    <div className="mb-table-wrap" tabIndex={0} role="region" aria-label={caption}>
      <table className="mb-table">
        <caption className={captionHidden ? 'mb-visually-hidden' : 'mb-table__caption'}>{caption}</caption>
        <thead>
          <tr>
            {columns.map((c) => {
              const sorted = sort?.key === c.key ? sort.direction : undefined;
              return (
                <th
                  key={c.key}
                  scope="col"
                  data-align={c.align}
                  aria-sort={c.sortable ? (sorted ?? 'none') : undefined}
                >
                  {c.sortable && onSort ? (
                    <button type="button" className="mb-table__sort" onClick={() => onSort(c.key)}>
                      {c.header}
                      <Icon
                        name={
                          sorted === 'ascending'
                            ? 'chevron-up'
                            : sorted === 'descending'
                              ? 'chevron-down'
                              : 'chevrons-up-down'
                        }
                      />
                    </button>
                  ) : (
                    c.header
                  )}
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => {
            const k = rowKey(r);
            return (
              <tr key={k} data-selected={k === selectedKey || undefined}>
                {columns.map((c) =>
                  c.rowHeader ? (
                    <th key={c.key} scope="row" data-align={c.align}>
                      {c.render(r)}
                    </th>
                  ) : (
                    <td key={c.key} data-align={c.align}>
                      {c.render(r)}
                    </td>
                  ),
                )}
              </tr>
            );
          })}
          {!rows.length && empty && (
            <tr>
              <td colSpan={columns.length} className="mb-table__empty">
                {empty}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
