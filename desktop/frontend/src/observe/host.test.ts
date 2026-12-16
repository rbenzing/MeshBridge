import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mapRequest } from './host.ts';

const base = 'http://127.0.0.1:8080/',
  auth = { Authorization: 'Bearer t' };
test('credentials only for same-origin map routes', () => {
  assert.deepEqual(mapRequest('/api/maps/style/a', base, '/api/maps/', auth), {
    url: 'http://127.0.0.1:8080/api/maps/style/a',
    headers: auth,
  });
  assert.deepEqual(mapRequest('//127.0.0.1:8080/api/maps/tile/a/0/0/0', base, '/api/maps/', auth), {
    url: 'http://127.0.0.1:8080/api/maps/tile/a/0/0/0',
    headers: auth,
  });
  assert.deepEqual(mapRequest('http://127.0.0.1:8080/api/state', base, '/api/maps/', auth), {
    url: 'http://127.0.0.1:8080/api/state',
  });
  assert.deepEqual(mapRequest('http://example.com/api/maps/tile/a/0/0/0', base, '/api/maps/', auth), {
    url: 'http://example.com/api/maps/tile/a/0/0/0',
  });
  assert.deepEqual(mapRequest('http://127.0.0.1:9999/api/maps/tile/a/0/0/0', base, '/api/maps/', auth), {
    url: 'http://127.0.0.1:9999/api/maps/tile/a/0/0/0',
  });
  assert.deepEqual(mapRequest('maplibre-gl-worker.js', base, '/api/maps/', auth), {
    url: 'http://127.0.0.1:8080/maplibre-gl-worker.js',
  });
});
test('without credentials URLs are only resolved', () => {
  assert.deepEqual(mapRequest('//wails.localhost/maps/tile/a/0/0/0', 'http://wails.localhost/', '/maps/'), {
    url: 'http://wails.localhost/maps/tile/a/0/0/0',
  });
});
