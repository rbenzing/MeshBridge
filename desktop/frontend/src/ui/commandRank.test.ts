import test from 'node:test';
import assert from 'node:assert/strict';
import {rankCommands,matchScore} from './commandRank.ts';

const items=[{id:'overview',label:'Overview'},{id:'messages',label:'Messages'},{id:'hop',label:'Hop limit',aliases:['hop_limit','config.lora.hop_limit']},
 {id:'preset',label:'Modem preset',aliases:['modem_preset']},{id:'theme',label:'Theme'},{id:'mesh',label:'Remove radio Mesh base'}];

test('prefix beats word start beats substring beats scattered letters',()=>{
 assert.ok(matchScore('Hop limit','hop')>matchScore('Modem preset','pre'));
 assert.ok(matchScore('Modem preset','pre')>matchScore('Theme','hem'));
 assert.ok(matchScore('Theme','hem')>matchScore('Theme','tme'));
 assert.equal(matchScore('Theme','xyz'),0);
});

test('raw identifiers find settings',()=>{
 assert.deepEqual(rankCommands(items,'hop_limit').map(i=>i.id),['hop']);
 assert.deepEqual(rankCommands(items,'modem_p').map(i=>i.id),['preset']);
});

test('empty query lists recent items first, then the rest in order; at most the limit',()=>{
 assert.deepEqual(rankCommands(items,'',['theme','hop']).map(i=>i.id),['theme','hop','overview','messages','preset','mesh']);
 assert.equal(rankCommands(items,'',[],3).length,3);
 assert.deepEqual(rankCommands(items,'me').map(i=>i.id),['messages','mesh','theme','preset']);
});
