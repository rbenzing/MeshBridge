import test from 'node:test';
import assert from 'node:assert/strict';
import {validateField,boundsText,intRanges,utf8Bytes,maxRemotePasswordBytes} from './validate.ts';
import type {MtField} from '../bridge/types.ts';

const field=(f:Partial<MtField>):MtField=>({path:'x',type:'uint32',access:'editable',value:0,...f});

test('boundsText describes the metadata bounds',()=>{
 assert.equal(boundsText(field({min:1,max:7})),'1–7');
 assert.equal(boundsText(field({max:7})),'…–7');
 assert.equal(boundsText(field({min:60,zeroDefault:true})),'60–…; 0 = firmware default');
 assert.equal(boundsText(field({extra:[4294967295]})),'also 4294967295 (always on)');
 assert.equal(boundsText(field({type:'bytes',lengths:[0,1,16,32]})),'exactly 0, 1, 16, 32 bytes');
 assert.equal(boundsText(field({type:'string',minBytes:1,maxBytes:39,notBlank:true})),'1–39 bytes; not blank');
 assert.equal(boundsText(field({type:'string',maxBytes:4,printableAscii:true})),'up to 4 bytes; printable ASCII');
 assert.equal(boundsText(field({})),'');
});

test('numbers: finite, whole for integer types, within bounds unless zeroDefault or extra',()=>{
 const hop=field({path:'hop_limit',min:1,max:7});
 assert.equal(validateField(hop,3),'');
 assert.equal(validateField(hop,9),'hop_limit must be 1–7');
 assert.equal(validateField(hop,NaN),'hop_limit: enter a number');
 assert.equal(validateField(hop,2.5),'hop_limit: whole numbers only');
 assert.equal(validateField(field({min:60,zeroDefault:true}),0),'');
 assert.equal(validateField(field({min:60,max:100,extra:[4294967295]}),4294967295),'');
 assert.equal(validateField(field({type:'float',min:0,max:1}),0.5),'');
});

test('enums: only allowed options',()=>{
 const f=field({path:'modem_preset',type:'enum Preset',options:[{name:'LONG_FAST',number:0,allowed:true},{name:'LITE_FAST',number:9,allowed:false}]});
 assert.equal(validateField(f,'LONG_FAST'),'');
 assert.equal(validateField(f,'LITE_FAST'),'modem_preset: LITE_FAST is not allowed');
 assert.equal(validateField(f,'NOPE'),'modem_preset: unknown value');
});

test('strings and bytes: UTF-8 and base64 lengths, ASCII and blank rules',()=>{
 const name=field({path:'long_name',type:'string',minBytes:1,maxBytes:4,notBlank:true});
 assert.equal(validateField(name,'abcd'),'');
 assert.equal(validateField(name,'ééé'),'long_name must be 1–4 bytes; not blank (got 6)');
 assert.equal(validateField(name,'  '),'long_name must not be blank');
 assert.equal(validateField(field({path:'s',type:'string',printableAscii:true}),'tab\t'),'s: printable ASCII only');
 const psk=field({path:'settings.psk',type:'bytes',lengths:[0,1,16,32]});
 assert.equal(validateField(psk,'AQ=='),'');
 assert.equal(validateField(psk,'AAEC'),'settings.psk must be exactly 0, 1, 16, 32 bytes (got 3)');
 assert.equal(validateField(psk,'not base64!'),'settings.psk: enter base64');
 assert.equal(validateField(field({type:'optional uint32',min:1}),0),'x must be 1–…');
});

test('wire ranges and byte counting',()=>{
 assert.deepEqual(intRanges.uint32,[0,4294967295]);
 assert.deepEqual(intRanges.sint32,[-2147483648,2147483647]);
 assert.equal(utf8Bytes('é'.repeat(8)),16);
 assert.equal(maxRemotePasswordBytes,15);
});
