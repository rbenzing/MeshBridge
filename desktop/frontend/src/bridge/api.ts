import { binding } from './native.ts';

/** One allowlisted bridge route (internal/application/bridge.go) for one radio session; the reply is JSON. */
export async function api<T = unknown>(route: string, radio = 'default', body?: unknown): Promise<T> {
  return JSON.parse(await binding().Request(route, radio, body === undefined ? '' : JSON.stringify(body))) as T;
}
export function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}
