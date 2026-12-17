import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { meshtasticCatalog } from './meshtastic.ts';
import { meshtasticTabs } from './types.ts';
import { meshcoreLayout, meshtasticLayout, notEditable, panelTitles, tabLabels } from './layout.ts';

const { panelTitle, tabOf: tabOfSection, tabPanels } = meshtasticLayout;

test('every catalog panel has a title and sits on exactly one tab', () => {
  const tabsOf = new Map<string, Set<string>>();
  for (const e of meshtasticCatalog) {
    assert.ok(panelTitles[e.panel], `no title for panel ${e.panel}`);
    tabsOf.set(e.panel, (tabsOf.get(e.panel) ?? new Set()).add(e.tab));
  }
  for (const [panel, tabs] of tabsOf) assert.equal(tabs.size, 1, `${panel} is on ${[...tabs]}`);
});

test('every tab has a label and the page lists every catalog panel once', () => {
  const listed = meshtasticTabs.flatMap((tab) => {
    assert.ok(tabLabels[tab]);
    return tabPanels(tab);
  });
  assert.equal(new Set(listed).size, listed.length);
  assert.deepEqual([...listed].sort(), [...new Set(meshtasticCatalog.map((e) => e.panel))].sort());
});

test('general tab order follows the specification', () => {
  assert.deepEqual(tabPanels('general'), ['owner', 'config.device', 'config.display', 'config.power']);
  assert.deepEqual(tabPanels('connectivity'), ['config.bluetooth', 'config.network', 'module.mqtt']);
});

test('channel slots map to the channels tab and the Channel title', () => {
  assert.equal(tabOfSection('channel.3'), 'channels');
  assert.equal(panelTitle('channel.3'), 'Channel');
  assert.equal(tabOfSection('config.lora'), 'radio');
  assert.equal(tabOfSection('config.unknown'), undefined);
});

test('every backend section has settings on the page or is listed as not editable', () => {
  const sections: { id: string }[] = createRequire(import.meta.url)('./meshtastic-sections.json');
  const shown = new Set(meshtasticCatalog.map((e) => e.panel));
  // The session key section carries no settings; MeshBridge handles the key itself.
  const missing = sections
    .map((s) => s.id)
    .filter((id) => !/^channel\.\d$/.test(id) && !shown.has(id) && id !== 'config.sessionkey');
  assert.deepEqual(missing.sort(), notEditable.map((n) => n.section).sort());
  assert.ok(
    notEditable.every((n) => n.title && !/v2\.|GPIO|_/.test(n.reason)),
    'reasons are plain words',
  );
});

test('MeshCore: the tabs and panels follow the approved layout, and every panel has a title', () => {
  assert.deepEqual(
    meshcoreLayout.tabs.map((tab) => [tabLabels[tab], meshcoreLayout.tabPanels(tab).map(meshcoreLayout.panelTitle)]),
    [
      ['General', ['Name', 'Clock', 'Advertised position']],
      ['Radio', ['Modem', 'Transmit power', 'Repeat options']],
      ['Channels', ['Channel']],
      ['Privacy & contacts', ['Sharing policy', 'Automatic contact add']],
      ['Advanced', ['Tuning', 'Custom variables']],
    ],
  );
  assert.equal(meshcoreLayout.tabOf('channel.3'), 'channels');
});
