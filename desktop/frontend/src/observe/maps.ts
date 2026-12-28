// Which offline maps can be shown: all of them drawn as one, or a single one.
import type { MapPackage } from './contract.ts';

/** What a map needs to know about the package, or the packages, it draws. */
export type MapChoice = Pick<MapPackage, 'id' | 'name' | 'bounds' | 'center' | 'maxZoom' | 'attribution'>;

const world: MapPackage['bounds'] = [-180, -85, 180, 85];
/** A package that does not know its extent says 0 for all of it. */
const isKnown = ([w, s, e, n]: MapPackage['bounds']) => w < e && s < n;

/**
 * The choices, the best one first. Several packages are drawn as one map: the style of their joined IDs shows a detailed
 * one where a coarser one ends (docs/MAPS-TOPOLOGY.md, "Styles"). The joined ID changes when a package comes or goes.
 */
export function mapChoices(packages: readonly MapPackage[]): MapChoice[] {
  if (packages.length < 2) return [...packages];
  const known = packages.map((p) => p.bounds).filter(isKnown);
  const makers = new Set(packages.map((p) => p.attribution || 'a file that does not say who made it'));
  return [
    {
      id: packages.map((p) => p.id).join(','),
      name: 'All maps',
      bounds: known.length
        ? [
            Math.min(...known.map((b) => b[0])),
            Math.min(...known.map((b) => b[1])),
            Math.max(...known.map((b) => b[2])),
            Math.max(...known.map((b) => b[3])),
          ]
        : world,
      maxZoom: Math.max(...packages.map((p) => p.maxZoom)),
      attribution: packages.some((p) => p.attribution) ? [...makers].join(', ') : '',
    },
    ...packages,
  ];
}

/**
 * What a map shows first: the place its maker chose, else all of it. Tools that cut a region out of a larger map write
 * a center at zoom 0, which would show the whole world.
 */
export function openingView({ center, bounds }: MapChoice) {
  if (center && center[2] > 0) return { center: [center[0], center[1]] as [number, number], zoom: center[2] };
  return { bounds: isKnown(bounds) ? bounds : world };
}
