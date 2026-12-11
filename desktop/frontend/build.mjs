import {build} from 'esbuild';
import {mkdir,copyFile,rm} from 'node:fs/promises';

const common={bundle:true,minify:true,platform:'browser',format:'esm',target:['chrome105','safari15'],legalComments:'eof',logLevel:'warning'};
// MapLibre's worker module is served next to each bundle from the same origin (CSP allows only same-origin workers).
// It keeps a .js name: Windows MIME registry entries can map .mjs to text/plain, which a module worker refuses.
const worker='node_modules/maplibre-gl/dist/maplibre-gl-worker.mjs';

// 1. Native desktop (React + shared observation views), embedded by Wails from dist/.
await rm('dist',{recursive:true,force:true});await mkdir('dist');
await build({...common,entryPoints:['src/main.tsx'],outfile:'dist/app.js',define:{'process.env.NODE_ENV':'"production"'}});
await copyFile('index.html','dist/index.html');await copyFile('src/style.css','dist/style.css');await copyFile(worker,'dist/maplibre-gl-worker.js');

// 2. Browser host: the same observation views as one ES module + CSS, emitted into the Go-embedded UI directory.
// These are pinned build outputs (committed); build-windows.ps1 -Locked fails if they differ from the source.
const host='../../internal/webapp/ui';
await build({...common,entryPoints:{observe:'src/observe/index.ts'},outdir:host});
await copyFile(worker,`${host}/maplibre-gl-worker.js`);
