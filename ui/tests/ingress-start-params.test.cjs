const registryGlobals = require('./helpers/manifest-registry.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');
const { reactive, watch, nextTick } = require('vue');

function loadMethods(file, exports) {
    let source = fs.readFileSync(path.join(__dirname, '../src/components/manifest', file), 'utf8');
    source = source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, '');
    const sandbox = { ...registryGlobals(), module: { exports: {} }, jsyaml: { dump: JSON.stringify } };
    vm.runInNewContext(source + `\nmodule.exports = { ${exports.join(',')} };`, sandbox);
    return sandbox.module.exports;
}
const start = loadMethods('start-params-manifest.js', ['startParamsManifestMethods', 'startParamsManifestWatch']);
const application = loadMethods('application-config-manifest.js', ['applicationConfigManifestMethods']);
const docker = loadMethods('docker-manifest.js', ['dockerManifestMethods']);
const route = () => ({ path: '/', backend: { port: 8080, name: 'app' } });
const clone = value => JSON.parse(JSON.stringify(value));

function editor(platform = {}) {
    const context = {
        form: reactive({ type: 'docker', ingress: clone(platform.ingress || []), startParams: [], domain: false }),
        json: { platform: clone(platform) }, option: {}, disabledDomainStartParams: false,
        setYaml() {}, changeForm() { this.getStart(); },
    };
    Object.assign(context, start.startParamsManifestMethods, application.applicationConfigManifestMethods, docker.dockerManifestMethods);
    const stop = watch(() => context.form.domain, value => start.startParamsManifestWatch['form.domain'].call(context, value));
    context.initStartParams(platform);
    return { context, stop };
}
const domainParams = context => context.form.startParams.filter(item => item.name === 'DOMAIN_URL');

for (const ingress of [[], [{ name: 'default', routes: [] }], [{ name: 'default', routes: [{ path: '/', backend: {} }] }]]) {
    test('obsolete automatic DOMAIN_URL is removed on reopening: ' + JSON.stringify(ingress), async () => {
        const { context, stop } = editor({ ingress, startParams: [{ name: 'DOMAIN_URL', values_text: '%DOMAIN_URL%' }, { name: 'OTHER', values_text: 'keep' }] });
        await nextTick();
        assert.equal(domainParams(context).length, 0);
        assert.equal(context.disabledDomainStartParams, false);
        assert.equal(context.serializeStartParams().length, 1);
        stop();
    });
}

test('add rule, delete final rule, save and reopen never restores DOMAIN_URL', async () => {
    const { context, stop } = editor();
    context.domainConfig = { show: true, ingress: [{ name: 'default', routes: [route()] }] };
    context.saveDomainConfig();
    await nextTick();
    assert.equal(domainParams(context).length, 1);
    assert.equal(context.disabledDomainStartParams, true);
    context.domainConfig.ingress[0].routes = [];
    context.saveDomainConfig();
    await nextTick();
    assert.equal(domainParams(context).length, 0);
    assert.equal(context.form.domain, false);
    assert.equal(context.disabledDomainStartParams, false);
    const saved = { ingress: clone(context.form.ingress), startParams: clone(context.serializeStartParams()) };
    const reopened = editor(saved);
    await nextTick();
    assert.equal(domainParams(reopened.context).length, 0);
    stop(); reopened.stop();
});

test('save derives DOMAIN_URL from remaining valid routes and enforces it while needed', async () => {
    const { context, stop } = editor({ ingress: [{ name: 'empty', routes: [] }, { name: 'web', routes: [route()] }] });
    await nextTick();
    context.form.startParams = [];
    assert.equal(context.serializeStartParams().filter(item => item.name === 'DOMAIN_URL').length, 1);
    await nextTick();
    assert.equal(domainParams(context).length, 1);
    stop();
});

test('manual removal stays removed after saving without rules', async () => {
    const { context, stop } = editor({ ingress: [{ name: 'default', routes: [] }] });
    context.form.startParams = [{ name: 'OTHER', values_text: 'keep' }];
    const saved = { ingress: clone(context.form.ingress), startParams: clone(context.serializeStartParams()) };
    const reopened = editor(saved);
    await nextTick();
    assert.deepEqual(clone(reopened.context.serializeStartParams()).map(item => item.name), ['OTHER']);
    stop(); reopened.stop();
});

test('custom DOMAIN_URL value survives and does not duplicate as routes are added or removed', async () => {
    const custom = { name: 'DOMAIN_URL', values_text: 'custom.example.test' };
    const { context, stop } = editor({ startParams: [custom] });
    await nextTick();
    assert.equal(domainParams(context)[0].values_text, custom.values_text);
    context.form.ingress = [{ routes: [route()] }];
    context.serializeStartParams();
    await nextTick();
    assert.equal(domainParams(context).length, 1);
    context.form.ingress = [];
    context.serializeStartParams();
    await nextTick();
    assert.equal(domainParams(context).length, 1);
    assert.equal(domainParams(context)[0].values_text, custom.values_text);
    stop();
});

test('start-params-only editing does not derive or clean parameters', () => {
    const { context, stop } = editor();
    context.option.startParamsOnly = true;
    context.form.startParams = [{ name: 'DOMAIN_URL', values_text: '%DOMAIN_URL%' }];
    context.syncApplicationBuiltInStartParams();
    assert.equal(domainParams(context).length, 1);
    stop();
});

 test('start-params-only watcher leaves the source parameter untouched', async () => {
    const { context, stop } = editor();
    context.option.startParamsOnly = true;
    context.form.startParams = [{ name: 'DOMAIN_URL', values_text: '%DOMAIN_URL%' }];
    context.form.domain = true;
    await nextTick();
    assert.equal(domainParams(context).length, 1);
    stop();
});

test('domain groups keep independent SSL, required defaults and stable parameter identities', () => {
    const { context, stop } = editor({ ingress: [{ name: 'web', routes: [route()] }, { name: 'admin', autoSSL: true, routes: [route()] }] });
    context.syncIngressDomainStartParams();
    assert.equal(context.form.ingress[0].required, true);
    assert.equal(context.form.ingress[1].required, false);
    assert.equal(context.form.ingress[1].domainParam, 'DOMAIN_URL_ADMIN');
    assert.equal(context.form.startParams.find(p => p.name === 'DOMAIN_URL_ADMIN').values_text, '%DOMAIN_SSL_URL%');
    context.form.ingress[1].required = true;
    context.form.ingress[1].autoSSL = false;
    context.syncIngressDomainStartParams();
    const param = context.serializeStartParams().find(p => p.name === 'DOMAIN_URL_ADMIN');
    assert.equal(param.values_text, '%DOMAIN_URL%'); assert.equal(param.required, true);
    context.form.ingress.shift(); context.syncIngressDomainStartParams();
    assert.equal(context.form.ingress[0].domainParam, 'DOMAIN_URL_ADMIN');
    assert.equal(context.form.startParams.some(p => p.name === 'DOMAIN_URL'), false);
    const reopened = editor({ ingress: clone(context.form.ingress), startParams: clone(context.serializeStartParams()) });
    reopened.context.syncIngressDomainStartParams();
    assert.equal(reopened.context.form.ingress[0].domainParam, 'DOMAIN_URL_ADMIN');
    stop(); reopened.stop();
});

test('domain group parameter allocation does not overwrite custom URL parameters', () => {
    const { context, stop } = editor({ ingress: [{name:'web', routes:[route()]}], startParams: [{name:'DOMAIN_URL',values_text:'custom-value',module_name:''}] });
    context.syncIngressDomainStartParams();
    assert.equal(context.form.ingress[0].domainParam, 'DOMAIN_URL_WEB');
    assert.equal(context.form.startParams.find(p=>p.name==='DOMAIN_URL').values_text, 'custom-value');
    stop();
});

test('grouped tables retain original rows, order and values while edits and deletion target the correct parameter', () => {
    const { context, stop } = editor();
    context.isBuiltInStartParam = item => ['PVC_NAME', 'IMAGE_VERSION'].includes(item.name);
    context.form.startParams = [
        {name:'CUSTOM_FIRST',values_text:'keep'},
        {name:'DOMAIN_URL',values_text:'%DOMAIN_URL%'},
        {name:'IMAGE_VERSION',values_text:'v1',type:'select',options:['v1','v2']},
        {name:'PVC_NAME',values_text:'%PVC_NAME%'},
        {name:'CUSTOM_LAST',values_text:'a,b',type:'multiselect',options:['a','b']},
    ];
    const before = clone(context.form.startParams);
    const sections = context.startParamSections();
    assert.deepEqual(clone(sections).map(s => s.title), ['域名配置','存储配置','基础配置','自定义参数']);
    assert.deepEqual(clone(context.form.startParams), before);
    const custom = sections.find(s => s.key === 'custom');
    assert.equal(custom.rows[1], context.form.startParams[4]);
    custom.rows[1].values_text = 'b';
    assert.equal(context.form.startParams[4].values_text, 'b');
    let changes = 0;
    context.getStart = () => changes++;
    context.removeStartParam(custom.rows[1]);
    assert.deepEqual(clone(context.form.startParams).map(p => p.name), ['CUSTOM_FIRST','DOMAIN_URL','IMAGE_VERSION','PVC_NAME']);
    context.removeStartParam(custom.rows[1]);
    assert.equal(changes, 1);
    stop();
});

test('empty system sections are hidden and custom add section stays available', () => {
    const { context, stop } = editor();
    context.isBuiltInStartParam = () => false;
    assert.deepEqual(clone(context.startParamSections()), [{key:'custom',title:'自定义参数',rows:[]}]);
    context.form.startParams.push({name:'',values_text:''});
    assert.equal(context.startParamSections()[0].rows[0], context.form.startParams[0]);
    stop();
});

test('storage modes replace PVC selection with capacity parameters and restore it without touching custom parameters', () => {
    for (const type of ['docker','tradition','system-image']) {
        const { context, stop } = editor();
        context.form.type = type;
        const custom = {name:'CUSTOM',values_text:'keep',options:['keep']};
        context.form.startParams = [custom,{name:'PVC_NAME',values_text:'%PVC_NAME%'}];
        context.json.platform.storage = {mode:'device'};
        context.syncStorageModeStartParams();
        assert.equal(context.form.startParams.some(p=>p.name==='PVC_NAME'), false);
        assert.equal(context.form.startParams.filter(p=>p.mark==='storage').length, 3);
        assert.deepEqual(clone(context.form.startParams[0]), custom);
        context.syncStorageModeStartParams();
        assert.equal(context.form.startParams.length, 4);
        context.json.platform.storage.mode='partition';
        context.syncStorageModeStartParams();
        assert.deepEqual(clone(context.form.startParams).map(p=>p.name), ['CUSTOM','PVC_NAME']);
        assert.equal(context.form.startParams[1].title,'存储分区');
        assert.deepEqual(clone(context.form.startParams[0]), custom);
        delete context.json.platform.storage;
        const before=clone(context.form.startParams);
        context.syncStorageModeStartParams();
        assert.deepEqual(clone(context.form.startParams),before);
        stop();
    }
});

test('storage modes preserve empty and explicitly configured mount paths', () => {
    for (const type of ['docker','tradition','system-image']) {
        for (const mode of ['device','partition']) {
            const { context, stop } = editor();
            context.form.type=type;
            context.json.platform.storage={mode};
            context.json.platform.volumes=[
                {name:'data',persistentVolumeClaim:{claimName:'%PVC_NAME%'}},
                {name:'fixed',persistentVolumeClaim:{claimName:'existing-fixed'}},
            ];
            const mounts=[
                {name:'data',mountPath:'/empty'},
                {name:'data',mountPath:'/site',subPath:'site/path'},
                {name:'data',mountPath:'/expr',subPathExpr:'$(POD_NAME)'},
                {name:'data',mountPath:'/random',subPath:'%RANDOM_DIR%'},
                {name:'fixed',mountPath:'/fixed'},
            ];
            const before=clone(mounts);
            context.form.containers=[{name:'app',volumeMounts:mounts}];
            context.json.platform['container-v2']=clone(context.form.containers);
            context.syncStorageModePVCReferences();
            assert.deepEqual(context.form.containers[0].volumeMounts,before);
            assert.deepEqual(context.json.platform['container-v2'][0].volumeMounts,before);
            assert.equal(context.json.platform.volumes[0].persistentVolumeClaim.claimName,'');
            assert.equal(context.json.platform.volumes[1].persistentVolumeClaim.claimName,'existing-fixed');
            stop();
        }
    }
});

test('route serialization removes blank header/query keys while retaining method, rewrite and empty values',()=>{
 const input={path:'/fdsgfdgs',backend:{port:'80',moreMatch:{
  header:[{key:'',type:'prefix',value:''},{key:'  ',type:'exact',value:'unused'},{key:' x-tenant ',type:'exact',value:''}],
  query:[{key:'',type:'prefix',value:''},{key:'version',type:'regex',value:'v.*'}],method:['GET']},rewrite:{path:'/target'}}};
 const before=clone(input);
 const [result]=application.applicationConfigManifestMethods.formatIngressRoutes([input]);
 assert.deepEqual(clone(result.backend.moreMatch.header),[{key:'x-tenant',type:'exact',value:''}]);
 assert.deepEqual(clone(result.backend.moreMatch.query),[{key:'version',type:'regex',value:'v.*'}]);
 assert.deepEqual(clone(result.backend.moreMatch.method),['GET']);
 assert.equal(result.backend.rewrite.path,'/target');
 assert.deepEqual(input,before);
});

test('first domain group is always required on normalization, remaining groups retain their settings',()=>{
 const {context,stop}=editor({ingress:[
  {name:'first',required:false,routes:[route()]},
  {name:'second',required:false,routes:[route()]},
  {name:'third',required:true,routes:[route()]},
 ]});
 context.normalizeIngressDomainGroups();
 assert.equal(context.form.ingress[0].required,true);
 assert.equal(context.form.ingress[1].required,false);
 assert.equal(context.form.ingress[2].required,true);
 context.form.ingress[0].required=false;context.normalizeIngressDomainGroups();
 assert.equal(context.form.ingress[0].required,true);stop();
});
test('domain editor enforces required on initial load and promotes next group when first is removed',()=>{
 const sfc=fs.readFileSync(path.join(__dirname,'../src/components/form-ingress.vue'),'utf8');
 const script=sfc.match(/<script>([\s\S]*?)<\/script>/)[1].replace(/^import .*;$/gm,'').replace('export default','module.exports =');
 const sandbox={...registryGlobals(),module:{exports:{}},ManifestConfigTable:{},ManifestConfigTableColumn:{}};
 vm.runInNewContext(script,sandbox);const component=sandbox.module.exports;
 const ctx={modelValue:[{name:'first',required:false,routes:[]},{name:'second',required:false,routes:[]},{name:'third',required:false,routes:[]}],activeTab:0,$emit(){}};
 Object.assign(ctx,component.methods);ctx.fillDefaultPorts=()=>{};
 component.watch.modelValue.handler.call(ctx,ctx.modelValue);
 assert.equal(ctx.modelValue[0].required,true);
 ctx.removeIngress(0);
 assert.equal(ctx.modelValue[0].name,'second');
 assert.equal(ctx.modelValue[0].required,true);
 assert.equal(ctx.modelValue[1].required,false);
 assert.match(sfc,/:disabled="index === 0"/);
});


test('domain parameter rename stays linked after save, reopen and SSL changes', () => {
    const { context, stop } = editor({ ingress: [
        { name: 'default', routes: [route()] },
        { name: 'admin', domainParam: 'DOMAIN_URL_2', routes: [route()] },
    ] });
    const param = context.form.startParams.find(p => p.name === 'DOMAIN_URL_2');
    assert.equal(context.canEditDomainParamName(param), true);
    context.changeStartParamName(param, 'ADMIN_URL');
    assert.equal(context.form.ingress[1].domainParam, 'ADMIN_URL');
    const reopened = editor({ ingress: clone(context.form.ingress), startParams: clone(context.serializeStartParams()) });
    reopened.context.form.ingress[1].autoSSL = true;
    const saved = reopened.context.serializeStartParams();
    assert.equal(saved.find(p => p.name === 'ADMIN_URL').values_text, '%DOMAIN_SSL_URL%');
    assert.equal(saved.some(p => p.name === 'DOMAIN_URL_2'), false);
    const errors = [];
    reopened.context.$message = { error: message => errors.push(message) };
    const renamed = reopened.context.form.startParams.find(p => p.name === 'ADMIN_URL');
    for (const name of ['', '1ADMIN', 'ADMIN-URL', 'DOMAIN_URL']) reopened.context.changeStartParamName(renamed, name);
    assert.equal(errors.length, 4);
    assert.equal(renamed.name, 'ADMIN_URL');
    assert.equal(reopened.context.form.ingress[1].domainParam, 'ADMIN_URL');
    stop(); reopened.stop();
});

test('English group names allocate readable unique names without changing existing names', () => {
    const { context, stop } = editor({ ingress: [
        { name: 'default', routes: [route()] },
        { name: 'admin', routes: [route()] },
        { name: 'ADMIN', routes: [route()] },
        { name: '后台', routes: [route()] },
        { name: 'existing', domainParam: 'DOMAIN_URL_9', routes: [route()] },
    ] });
    assert.deepEqual(clone(context.form.ingress.map(g => g.domainParam)), ['DOMAIN_URL', 'DOMAIN_URL_ADMIN', 'DOMAIN_URL_ADMIN_2', 'DOMAIN_URL_2', 'DOMAIN_URL_9']);
    context.form.ingress[1].name = 'renamed';
    context.syncIngressDomainStartParams();
    assert.equal(context.form.ingress[1].domainParam, 'DOMAIN_URL_ADMIN');
    stop();
});


test('primary domain parameter stays read-only while secondary parameters remain editable', () => {
    const { context, stop } = editor({ ingress: [
        { name: 'default', routes: [route()] },
        { name: 'admin', routes: [route()] },
    ] });
    const primary = context.form.startParams.find(p => p.name === 'DOMAIN_URL');
    assert.equal(context.canEditDomainParamName(primary), false);
    context.changeStartParamName(primary, 'PRIMARY_URL');
    assert.equal(primary.name, 'DOMAIN_URL');
    assert.equal(context.form.ingress[0].domainParam, 'DOMAIN_URL');
    assert.equal(context.canEditDomainParamName(context.form.startParams.find(p => p.name === 'DOMAIN_URL_ADMIN')), true);
    stop();
});

test('SSL passthrough clears automatic SSL and survives save and reload independently per group', () => {
    const { context, stop } = editor({ ingress: [
        { name: 'tls', sslPassthrough: true, autoSSL: true, routes: [route()] },
        { name: 'web', autoSSL: true, routes: [route()] },
    ] });
    context.applyIngressPlatform();
    const saved = clone(context.json.platform);
    assert.equal(saved.ingress[0].sslPassthrough, true);
    assert.equal(saved.ingress[0].autoSSL, false);
    assert.equal(saved.ingress[1].autoSSL, true);
    const reopened = editor(saved);
    assert.equal(reopened.context.form.ingress[0].sslPassthrough, true);
    assert.equal(reopened.context.form.ingress[0].autoSSL, false);
    reopened.context.form.ingress[0].sslPassthrough = false;
    reopened.context.applyIngressPlatform();
    assert.equal(reopened.context.json.platform.ingress[0].autoSSL, false);
    reopened.context.form.ingress[0].autoSSL = true;
    reopened.context.applyIngressPlatform();
    assert.equal(reopened.context.json.platform.ingress[0].autoSSL, true);
    stop(); reopened.stop();
});

test('domain dialog clears automatic SSL on enabling passthrough and disables its checkbox', () => {
    const source = fs.readFileSync(path.join(__dirname, '../src/components/form-ingress.vue'), 'utf8');
    const sandbox = { module: { exports: {} }, ManifestConfigTable: {}, ManifestConfigTableColumn: {} };
    vm.runInNewContext(source.match(/<script>([\s\S]*?)<\/script>/)[1]
        .replace(/^import .*;\n/gm, '').replace('export default', 'module.exports ='), sandbox);
    const component = sandbox.module.exports;
    const item = { autoSSL: true, sslPassthrough: true };
    const dialog = { modelValue: [item], $emit() {} };
    component.methods.emitUpdate.call(dialog);
    assert.equal(item.autoSSL, false);
    item.sslPassthrough = false;
    component.methods.emitUpdate.call(dialog);
    assert.equal(item.autoSSL, false);
    assert.match(source, /v-model="item.autoSSL" :disabled="item.sslPassthrough"/);
});
