import { build } from 'esbuild';
import { mkdir, copyFile, rm, readFile, writeFile } from 'node:fs/promises';

const common = {
  bundle: true,
  minify: true,
  platform: 'browser',
  format: 'esm',
  target: ['chrome105', 'safari15'],
  legalComments: 'eof',
  logLevel: 'warning',
};
const production = { 'process.env.NODE_ENV': '"production"' };
// style.css = design tokens + base layer (+ the pre-redesign view rules until those views are removed).
const styleSheet = async (files) => (await Promise.all(files.map((f) => readFile(f, 'utf8')))).join('\n');

// --gallery: the development-only component gallery (src/gallery) into dist-gallery/. It is a separate output
// directory that the Wails build never embeds (desktop/main.go embeds frontend/dist only); nothing else is built.
if (process.argv.includes('--gallery')) {
  await rm('dist-gallery', { recursive: true, force: true });
  await mkdir('dist-gallery');
  await build({
    ...common,
    entryPoints: { gallery: 'src/gallery/main.tsx' },
    outdir: 'dist-gallery',
    define: production,
  });
  await copyFile('src/gallery/index.html', 'dist-gallery/index.html');
  process.exit(0);
}

// MapLibre's worker module is served next to each bundle from the same origin (CSP allows only same-origin workers).
// It keeps a .js name: Windows MIME registry entries can map .mjs to text/plain, which a module worker refuses.
const worker = 'node_modules/maplibre-gl/dist/maplibre-gl-worker.mjs';

// 1. Native desktop (React + shared observation views), embedded by Wails from dist/. theme-boot.js is a classic
// script that sets the theme before first paint; component CSS imported from TypeScript is emitted as app.css.
await rm('dist', { recursive: true, force: true });
await mkdir('dist');
await build({ ...common, entryPoints: ['src/main.tsx'], outfile: 'dist/app.js', define: production });
await build({ ...common, format: 'iife', entryPoints: ['src/theme-boot.ts'], outfile: 'dist/theme-boot.js' });
await writeFile('dist/style.css', await styleSheet(['src/styles/tokens.css', 'src/styles/base.css', 'src/style.css']));
await copyFile('index.html', 'dist/index.html');
await copyFile('../icon/icon-small.svg', 'dist/icon.svg');
await copyFile(worker, 'dist/maplibre-gl-worker.js');

// 2. Browser host: the same observation views as one ES module + CSS, emitted into the Go-embedded UI directory.
// These are pinned build outputs (committed); build-windows.ps1 -Locked fails if they differ from the source.
const host = '../../internal/webapp/ui';
await build({ ...common, entryPoints: { observe: 'src/observe/index.ts' }, outdir: host });
await copyFile(worker, `${host}/maplibre-gl-worker.js`);
