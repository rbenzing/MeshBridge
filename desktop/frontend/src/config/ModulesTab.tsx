import React, { type ReactNode } from 'react';
import { InfoButton } from '../ui/InfoButton';
import { Badge } from '../ui/Badge';
import { meshtasticLayout, notEditable } from './catalog/layout';

const { panelTitle } = meshtasticLayout;

/**
 * The Modules tab (docs/ux/03 §4.6): the list of modules beside the settings of the selected one, then the modules
 * MeshBridge does not edit, each with its reason. `children` is the selected module's panel.
 */
export function ModulesTab({
  modules,
  selected,
  onSelect,
  unsent,
  matches,
  children,
}: {
  /** Module sections to list; the search leaves out those without a match. */
  modules: string[];
  selected: string;
  onSelect: (section: string) => void;
  unsent: ReadonlySet<string>;
  /** Section -> settings found, while searching. */
  matches?: ReadonlyMap<string, number>;
  children: ReactNode;
}) {
  return (
    <div className="cfg-modules">
      <nav aria-label="Modules" className="cfg-modules__list">
        <ul>
          {modules.map((section) => {
            const found = matches?.get(section);
            return (
              <li key={section}>
                <button
                  type="button"
                  className="cfg-modules__item"
                  aria-current={section === selected || undefined}
                  onClick={() => onSelect(section)}
                >
                  <span>
                    {panelTitle(section)}
                    {unsent.has(section) && <span className="mb-visually-hidden">, unsaved changes</span>}
                    {found !== undefined && (
                      <span className="mb-visually-hidden">
                        , {found} {found === 1 ? 'match' : 'matches'}
                      </span>
                    )}
                  </span>
                  {found !== undefined && (
                    <span aria-hidden="true">
                      <Badge count={found} />
                    </span>
                  )}
                  {unsent.has(section) && <span className="cfg-modules__dot" aria-hidden="true" />}
                </button>
              </li>
            );
          })}
        </ul>
        {!matches && (
          <>
            <h3 className="cfg-modules__heading" id="cfg-not-editable">
              Not editable in MeshBridge
            </h3>
            <ul aria-labelledby="cfg-not-editable">
              {notEditable.map((n) => (
                <li key={n.section} className="cfg-modules__locked">
                  {n.title}
                  <InfoButton label={n.title}>
                    <p>{n.reason}</p>
                  </InfoButton>
                </li>
              ))}
            </ul>
          </>
        )}
      </nav>
      <div className="cfg-modules__detail">{children}</div>
    </div>
  );
}
