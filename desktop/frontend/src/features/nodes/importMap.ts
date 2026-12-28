import { importMapPackage } from '../../bridge/native';
import type { NodeActions } from './useNodeActions';
import type { Maps } from './useObservations';

/** Asks for a map file and adds it to the offline maps, which every radio uses. */
export const importMap = (actions: NodeActions, maps: Maps) =>
  actions.run(
    'Importing a map',
    async () => {
      const file = await importMapPackage();
      await maps.refresh();
      return file ? `${file} was imported.` : 'No file was chosen.';
    },
    { seconds: 120 },
  );
