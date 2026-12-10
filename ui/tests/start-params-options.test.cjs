const registryGlobals = require('./helpers/manifest-registry.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');
let source = fs.readFileSync(path.join(__dirname, '../src/components/manifest/start-params-manifest.js'), 'utf8');
source = source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, '');
const sandbox = { ...registryGlobals(), module: { exports: {} } };
vm.runInNewContext(source + '\nmodule.exports = startParamsManifestMethods;', sandbox);
const methods = sandbox.module.exports;
const copy = value => JSON.parse(JSON.stringify(value));
function editor(param) {
 const context = { form: { type: 'helm', startParams: [copy(param)] }, spDesc: {}, syncApplicationBuiltInStartParams() {}, getStart() {}, $message: { error(message) { context.error = message; } } };
 return Object.assign(context, methods, { syncApplicationBuiltInStartParams() {}, getStart() {} });
}
test('editor preserves backend choices and does not reinterpret text as choices', () => {
 const context = editor({});
 const params = [
  { type: 'select', values_text: 'b', options: ['a', 'b'] },
  { type: 'text', values_text: 'a|b' },
  { type: 'text', values_text: 'a|b', options: [] },
 ];
 context.markStartParamsForEditor(params);
 assert.equal(params[0].type, 'select');
 assert.equal(params[0].values_text, 'b');
 assert.deepEqual(copy(params[0].options), ['a', 'b']);
 assert.equal(params[1].type, 'text');
 assert.equal(params[1].values_text, 'a|b');
 assert.deepEqual(copy(params[1].options), []);
 assert.equal(params[2].type, 'text');
 assert.equal(params[2].values_text, 'a|b');
 assert.deepEqual(copy(params[2].options), []);
});
test('advanced options survive normal and imported-child serialization', () => {
 const param = {name:'FEATURES', type:'multiselect',options:['a','b'],values_text:'a,b',unit:'项',description:'说明'};
 const context = editor(param);
 for (const result of [context.serializeStartParams(), context.serializeStartParamsOnly()]) {
  for (const key of Object.keys(param)) assert.deepEqual(copy(result[0][key]), param[key]);
 }
});
test('cancel does not mutate options and confirmation removes invalid defaults', () => {
 const context = editor({name:'FEATURES',type:'multiselect',options:['a','b'],values_text:'a,b'});
 const param = context.form.startParams[0];
 context.openSpDesc(param);
 context.spDesc.options.splice(1,1);
 assert.deepEqual(param.options,['a','b']);
 context.submitSpDesc();
 assert.equal(param.values_text,'a');
 assert.deepEqual(copy(param.options),['a']);
});
test('multi-select choices reject ambiguous commas', () => {
 const context = editor({name:'FEATURES',type:'multiselect',options:['a'],values_text:'a'});
 context.openSpDesc(context.form.startParams[0]);
 context.spDesc.options=['a,b'];
 context.submitSpDesc();
 assert.ok(context.error);
 assert.equal(context.form.startParams[0].values_text,'a');
});

test('advanced confirmation writes to the current row after reinitialization', () => {
 const context = editor({name:'FEATURES',type:'text',values_text:'a'});
 context.openSpDesc(context.form.startParams[0]);
 context.form.startParams = copy(context.form.startParams);
 Object.assign(context.spDesc, {type:'multiselect',options:['a','b'],values_text:'a,b',unit:'项',value:'请选择功能'});
 context.submitSpDesc();
 assert.equal(context.error,undefined);
 assert.deepEqual(copy(context.form.startParams[0]), {
  name:'FEATURES',type:'multiselect',options:['a','b'],values_text:'a,b',unit:'项',description:'请选择功能'
 });
 context.openSpDesc(context.form.startParams[0]);
 assert.equal(context.spDesc.values_text,'a,b');
 assert.equal(context.spDesc.unit,'项');
 assert.equal(context.spDesc.type,'multiselect');
 assert.deepEqual(copy(context.spDesc.options),['a','b']);
});

test('a removed parameter cannot silently save settings into an orphaned object', () => {
 const context = editor({name:'FEATURES',type:'text',values_text:'a'});
 context.openSpDesc(context.form.startParams[0]);
 context.form.startParams=[];
 context.spDesc.unit='项';
 context.submitSpDesc();
 assert.match(context.error,/重新打开/);
 assert.equal(context.spDesc.show,true);
});

const yaml = require('js-yaml');
for (const imported of [false,true]) {
 for (const [type, options, value] of [
  ['text', [], 'a|b'], ['textarea', [], 'first\nsecond'],
  ['select', ['a','b'], 'b'], ['multiselect', ['a','b'], 'a,b'],
 ]) {
  test(`advanced defaults, unit and choices survive YAML save/reload: ${type}, imported=${imported}`, () => {
   const context=editor({name:'PARAM',type:'text',values_text:''});
   context.openSpDesc(context.form.startParams[0]);
   Object.assign(context.spDesc,{type,options,values_text:value,unit:'MB',value:'说明内容'});
   context.submitSpDesc();
   assert.equal(context.error,undefined);
   const savedParams=imported?context.serializeStartParamsOnly():context.serializeStartParams();
   const persisted=yaml.dump({platform:{startParams:savedParams}});
   const platform=yaml.load(persisted).platform;
   const reopened=editor({});
   reopened.form.type='helm';
   reopened.form.ingress=[];
   reopened.initStartParams(platform);
   reopened.openSpDesc(reopened.form.startParams[0]);
   assert.equal(reopened.spDesc.type,type);
   assert.equal(reopened.spDesc.values_text,value);
   assert.equal(reopened.spDesc.unit,'MB');
   assert.equal(reopened.spDesc.value,'说明内容');
   assert.deepEqual(copy(reopened.spDesc.options),options);
  });
 }
}

test('page save submits advanced settings in the manifest file request', async () => {
 const component = fs.readFileSync(path.join(__dirname,'../src/components/files-manifest.vue'),'utf8');
 const page = fs.readFileSync(path.join(__dirname,'../src/views/respo-edit.vue'),'utf8');
 const submitSource=component.slice(component.indexOf('        submit(otherData,'),component.indexOf('        changeFormtype(')).trim().replace(/,$/,'');
 const completeSource=page.slice(page.indexOf('        complete(json,'),page.indexOf('        publish(noback)')).trim().replace(/,$/,'');
 let request;
 const showError=message=>{throw new Error(message);};
 const submit=vm.runInNewContext(`({${submitSource}}).submit`,{jsyaml:yaml,messageWarning:showError,messageError:showError});
 const complete=vm.runInNewContext(`({${completeSource}}).complete`,{jsyaml:yaml,myAxios:{post(url,data){request={url,data};return Promise.resolve({status:200});}},messageError:showError});
 const context=editor({name:'FEATURES',type:'text',values_text:''});
 context.openSpDesc(context.form.startParams[0]);
 Object.assign(context.spDesc,{type:'multiselect',options:['read','write'],values_text:'read,write',unit:'项',value:'说明'});
 context.submitSpDesc();
 context.json={application:{identifie:'demo',type:'helm'},platform:{}};
 Object.assign(context,{
  option:{}, $refs:{formref:{validate:callback=>callback(null)}},
  validateSysboxContainerName(){},syncTraditionDependency(){},syncSysboxDependency(){},
  async saveFormulaTypeSetting(){},async syncFormulaCategory(){},changeForm(){},
  invokeManifestType(){},manifestType:{capabilities:{startParams:true}},filterAnnotationsForType(value){return value;},cleanupHelmPlatformForSubmit(){},
 });
 const parent={identifie:'demo',version_id:'42',async cleanupUnusedTraditionTool(){return null;},$refs:{form:{markManifestSaved(){}}}};
 context.$emit=(event,...args)=>{assert.equal(event,'complete');complete.call(parent,...args);};
 await new Promise((resolve,reject)=>submit.call(context,{stop:true},resolve,reject));
 assert.equal(request.url,'/respo/manifest/file');
 assert.equal(request.data.filename,'manifest.yaml');
 const loaded=yaml.load(request.data.content).platform.startParams[0];
 assert.equal(loaded.values_text,'read,write');assert.equal(loaded.unit,'项');
 assert.equal(loaded.type,'multiselect');assert.deepEqual(loaded.options,['read','write']);
 const reopened=editor(loaded);reopened.openSpDesc(reopened.form.startParams[0]);
 assert.equal(reopened.spDesc.values_text,'read,write');assert.equal(reopened.spDesc.unit,'项');
});

test('lock survives normal and imported-child serialization without hiding the parameter', () => {
 const context = editor({ name: 'PVC_NAME', values_text: '%PVC_NAME%', module_name: 'storage-app', lock: true });
 for (const result of [context.serializeStartParams(), context.serializeStartParamsOnly()]) {
  assert.equal(result[0].lock, true);
  assert.equal(result[0].hidden, false);
  assert.equal(result[0].module_name, 'storage-app');
  assert.equal(result[0].values_text, '%PVC_NAME%');
 }
});
