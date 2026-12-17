// Writes the licence texts of everything inside the desktop executable: the Go runtime, the linked Go modules,
// the npm runtime packages and the vendored files. Binary releases must carry these texts.
//   node scripts/third-party-notices.mjs <output file>      (after `npm ci` in desktop/frontend)
// Fails when a component has no licence file or README licence section, so a new dependency cannot slip into a release without one.
import { execFileSync } from 'node:child_process';
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const desktop = join(root, 'desktop');
const frontend = join(desktop, 'frontend');
const licenceFile = /^(licen[cs]e|copying|notice|patents)([.-].*)?$/i;

const go = (...args) =>
  execFileSync('go', args, { cwd: desktop, encoding: 'utf8', maxBuffer: 1 << 26, env: { ...process.env, GOOS: 'windows' } });

/** The licence section of a README, for a package that ships no licence file. */
function readmeLicence(dir) {
  const readme = readdirSync(dir).find((f) => /^readme(\.md)?$/i.test(f));
  const text = readme && readFileSync(join(dir, readme), 'utf8').replaceAll('\r\n', '\n');
  const section = text && /^#+ .*licen[cs]e.*\n([\s\S]*?)(?=^#+ |$(?![\s\S]))/im.exec(text)?.[1].trim();
  return section && /copyright/i.test(section) ? section : undefined;
}

function licences(name, dir) {
  const files = readdirSync(dir, { withFileTypes: true })
    .filter((e) => e.isFile() && licenceFile.test(e.name))
    .map((e) => e.name)
    .sort();
  if (!files.some((f) => !/^(notice|patents)/i.test(f))) {
    const text = readmeLicence(dir);
    if (!text) throw Error(`${name}: no licence text in ${dir}`);
    return { name, text };
  }
  return { name, text: files.map((f) => readFileSync(join(dir, f), 'utf8').replaceAll('\r\n', '\n').trim()).join('\n\n') };
}

const goModules = [...new Set(go('list', '-deps', '-f', '{{with .Module}}{{if .Version}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}', '.').split(/\r?\n/))]
  .filter((line) => line && !line.startsWith('github.com/rbenzing/meshbridge'))
  .map((line) => line.split('|'));

const locked = JSON.parse(readFileSync(join(frontend, 'package-lock.json'), 'utf8')).packages;
const npmPackages = Object.entries(locked)
  .filter(([path, p]) => path && !p.dev && !path.startsWith('node_modules/@types/')) // type declarations are not shipped
  .map(([path, p]) => [`${path.slice(path.lastIndexOf('node_modules/') + 13)} ${p.version}`, join(frontend, path)]);

const components = [
  licences(`Go ${go('env', 'GOVERSION').trim()}`, go('env', 'GOROOT').trim()),
  ...goModules.map(([name, dir]) => licences(name, dir)),
  ...npmPackages.map(([name, dir]) => licences(name, dir)),
  licences('Lucide icons', join(root, 'third_party', 'lucide')),
  licences('Meshtastic protobufs', join(root, 'third_party', 'meshtastic-protobufs')),
];

const rule = '='.repeat(80);
const output = process.argv[2];
if (!output) throw Error('usage: node scripts/third-party-notices.mjs <output file>');
writeFileSync(
  output,
  `MeshBridge is licensed under GPL-3.0-only; see LICENSE. It contains the components below under their own licences.\n\n` +
    components.map((c) => `${rule}\n${c.name}\n${rule}\n\n${c.text}\n`).join('\n'),
);
console.log(`${components.length} components written to ${output}`);
