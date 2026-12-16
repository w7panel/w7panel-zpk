const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');
function load(file, name) {
 const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest',file),'utf8');
 const context = {module:{exports:{}}, TextEncoder, window:{TextEncoder, btoa: value => Buffer.from(value, 'binary').toString('base64')}};
 vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm,'').replace(/export /g,'')+`\nmodule.exports=${name};`,context);
 return context.module.exports;
}
const serialize=load('start-params-manifest.js','startParamsManifestMethods');
for(const [file,name] of [['system-image-manifest.js','withSystemImageStartParams'],['tradition-manifest.js','withTraditionStartParams']]) {
 const build=load(file,name);
 for(const versions of [[],['1.0'],['1.0','2.0']]) {
  test(`${name}: ${versions.length} versions have independent options and first default`,()=>{
   const custom={name:'CUSTOM',type:'multiselect',options:['a','b'],values_text:'a,b'};
   const result=build([{name:'IMAGE_VERSION',values_text:'old|legacy'},custom],versions);
   const param=result.find(p=>p.name==='IMAGE_VERSION');
   assert.equal(result.filter(p=>p.name==='IMAGE_VERSION').length,1);
   assert.equal(param.type,'select');assert.equal(param.values_text,versions[0]||'');
   assert.deepEqual(Array.from(param.options),versions);assert.notEqual(param.options,versions);
   assert.equal(result.find(p=>p.name==='CUSTOM'),custom);
   const editor={form:{type:'helm',startParams:result},syncApplicationBuiltInStartParams(){}};
   const saved=serialize.serializeStartParams.call(editor).find(p=>p.name==='IMAGE_VERSION');
   const reopened=JSON.parse(JSON.stringify(saved));
   serialize.markStartParamsForEditor.call({...serialize,form:{ingress:[]}},[reopened]);
   assert.deepEqual(reopened.options,versions);assert.equal(reopened.values_text,versions[0]||'');
  });
 }
}
