import type { ExportFile } from './contract';

/**
 * What a front end provides to the shared observation views. One host instance serves exactly one radio, so views
 * never mix radios: the desktop passes the Wails bridge (radio argument), the browser host its authenticated
 * fetch (?radio=). All strings from radios are rendered as text by the views.
 */
export interface ObserveHost {
  radio: string;
  get<T>(route: string): Promise<T>;
  post<T>(route: string, body: unknown): Promise<T>;
  /** The bridge spells the retention write `observe/retention/set`; the browser API POSTs `observe/retention`. */
  retentionSetRoute: string;
  /** Absolute URL of a map choice's MapLibre style (desktop: asset handler /maps/; browser: /api/maps/). */
  styleUrl(id: string): string;
  /** MapLibre transformRequest: adds credentials to same-origin map requests only; anything else is blocked. */
  resource(url: string): { url: string; headers?: Record<string, string> };
  /** Same-origin URL of the MapLibre worker module (maplibre-gl-worker.js); CSP allows only same-origin workers. */
  workerUrl: string;
  confirm(message: string): Promise<boolean>;
  /** Native save dialog (desktop) or download (browser). Resolves to a short status line. */
  saveExport(file: ExportFile): Promise<string>;
  /** Native open dialog + Go import (desktop) or file upload (browser). Resolves to a status line ('' if cancelled). */
  importPackage(): Promise<string>;
  /** The radio's identity in `!xxxxxxxx` form for RF actions (traceroute), or undefined when unknown. */
  identity(): string | undefined;
  /** The radio's current firmware protocol ('meshtastic', 'meshcore', 'raw'), or undefined when disconnected. */
  protocol(): string | undefined;
}

/**
 * MapLibre transformRequest helper: resolves `url` against `base` (styles may use scheme-relative tile URLs) and adds
 * `headers` only when the request stays on the page's origin under `prefix`. Any other URL is returned unchanged and
 * without credentials; the offline styles never reference one, and the Content-Security-Policy blocks it.
 */
export function mapRequest(
  url: string,
  base: string,
  prefix: string,
  headers?: Record<string, string>,
): { url: string; headers?: Record<string, string> } {
  const u = new URL(url, base);
  return headers && u.origin === new URL(base).origin && u.pathname.startsWith(prefix)
    ? { url: u.href, headers }
    : { url: u.href };
}
