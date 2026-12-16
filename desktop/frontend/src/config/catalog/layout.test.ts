import {test} from 'node:test';
import assert from 'node:assert/strict';
import {meshtasticCatalog} from './meshtastic.ts';
import {meshtasticTabs} from './types.ts';
import {panelTitles,panelTitle,tabLabels,tabOfSection,tabPanels} from './layout.ts';

test('every catalog panel has a title and sits on exactly one tab',()=>{
 const tabsOf=new Map<string,Set<string>>();
 for(const e of meshtasticCatalog){
  assert.ok(panelTitles[e.panel],`no title for panel ${e.panel}`);
  tabsOf.set(e.panel,(tabsOf.get(e.panel)??new Set()).add(e.tab));
 }
 for(const [panel,tabs] of tabsOf)assert.equal(tabs.size,1,`${panel} is on ${[...tabs]}`);
});

test('every tab has a label and the page lists every catalog panel once',()=>{
 const listed=meshtasticTabs.flatMap(tab=>{assert.ok(tabLabels[tab]);return tabPanels(tab)});
 assert.equal(new Set(listed).size,listed.length);
 assert.deepEqual([...listed].sort(),[...new Set(meshtasticCatalog.map(e=>e.panel))].sort());
});

test('general tab order follows the specification',()=>{
 assert.deepEqual(tabPanels('general'),['owner','config.device','config.display','config.power']);
 assert.deepEqual(tabPanels('connectivity'),['config.bluetooth','config.network','module.mqtt']);
});

test('channel slots map to the channels tab and the Channel title',()=>{
 assert.equal(tabOfSection('channel.3'),'channels');
 assert.equal(panelTitle('channel.3'),'Channel');
 assert.equal(tabOfSection('config.lora'),'radio');
 assert.equal(tabOfSection('config.unknown'),undefined);
});
