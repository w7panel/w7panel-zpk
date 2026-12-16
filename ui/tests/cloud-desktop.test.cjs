const registryGlobals = require('./helpers/manifest-registry.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const context = { ...registryGlobals(), clearTimeout, setTimeout, module: { exports: {} } };
for (const file of ['tradition-manifest.js', 'system-image-manifest.js', 'cloud-desktop-manifest.js', 'application-config-manifest.js', 'start-params-manifest.js', 'manifest-source.js', 'manifest-metadata.js']) {
    const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest', file), 'utf8');
    vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, ''), context);
}
const componentSource = fs.readFileSync(path.join(__dirname, '../src/components/files-manifest.vue'), 'utf8');
const routingSource = componentSource.slice(componentSource.indexOf('        syncImageTypeConfig('), componentSource.indexOf('        init(data)'));
vm.runInNewContext(`const typeRoutingMethods = { ${routingSource} };`, context);
vm.runInNewContext('module.exports = { withCloudDesktopRuntime, cloudDesktopFormDefaults, systemImageFormDefaults, traditionFormDefaults, manifestSourceState, manifestSourceMethods, manifestMetadataMethods, cloudDesktopManifestMethods, systemImageManifestMethods, traditionManifestMethods, typeRoutingMethods, applicationConfigManifestMethods, startParamsManifestMethods };', context);
const api = context.module.exports;
const plain = value => JSON.parse(JSON.stringify(value));

function platformFixture() {
    return {
        'container-v2': [
            { name: 'prepare', isInitContainer: true, image: 'custom-init:v1' },
            { name: 'desktop', image: 'other:{version}', command: ['/other/start'], args: ['--serve'],
                ports: [{ name: 'web', containerPort: 6901, protocol: 'TCP' }],
                env: [{ name: 'MY_PASSWORD', value: '${LOGIN_SECRET}' }],
                volumeMounts: [{ name: 'custom-shm', mountPath: '/dev/shm' }],
            },
        ],
        volumes: [{ name: 'custom-shm', emptyDir: { medium: 'Memory', sizeLimit: '384Mi' } }],
        workload: { type: 'Deployment', updateStrategy: { type: 'Recreate' } },
    };
}

function editor() {
    return {
        ...api.cloudDesktopManifestMethods,
        get manifestType() { return context.getManifestType(this.form.type); },
        invokeManifestType(hook, ...args) { return context.manifestTypes.invoke(this.form.type, hook, this, ...args); },
        ...api.applicationConfigManifestMethods, ...api.startParamsManifestMethods,
        form: { type: 'cloud-desktop', author: 'demo', identifie: 'desktop', cloudDesktopTemplate: 'other:{version}', cloudDesktopVersions: ['v1', 'v2'], startParams: [], ingress: [], cmd: [''] },
        json: { application: { identifie: 'demo-desktop', type: 'cloud-desktop' }, platform: {} },
        containerPluginData: {}, normalizeApplicationVersions: value => Array.isArray(value) ? value : String(value || '').split(',').filter(Boolean),
    };
}

test('cloud desktop retains user-defined containers, environment, ports, commands and volumes', () => {
    const source = platformFixture();
    const snapshot = JSON.stringify(source);
    const result = api.withCloudDesktopRuntime(source, 'demo-desktop', 'other:{version}');
    const main = result.platform['container-v2'][1];
    assert.deepEqual(plain(main), {
        ...source['container-v2'][1],
        securityContext: { appArmorProfile: { type: 'Unconfined' } },
    });
    assert.deepEqual(plain(result.platform['container-v2'][0]), source['container-v2'][0]);
    assert.deepEqual(plain(result.platform.volumes.find(v => v.name === 'custom-shm')), source.volumes[0]);
    assert.equal(result.platform.runtimeClassName, 'sysbox-runc');
    assert.equal(result.platform.hostUsers, false);
    assert.equal(result.annotations, undefined);
    assert.equal(result.rootfs[0].name, 'desktop');
    assert.equal(JSON.stringify(source), snapshot);
});

test('desktop defaults preserve explicit AppArmor profiles and other security settings', () => {
    const source = platformFixture();
    source['container-v2'][1].securityContext = { runAsUser: 1000 };
    const snapshot = JSON.stringify(source);
    const result = api.withCloudDesktopRuntime(source);
    assert.deepEqual(plain(result.platform['container-v2'][1].securityContext), {
        runAsUser: 1000, appArmorProfile: { type: 'Unconfined' },
    });
    assert.equal(JSON.stringify(source), snapshot);
    source['container-v2'][1].securityContext.appArmorProfile = { type: 'Localhost', localhostProfile: 'desktop' };
    const configured = api.withCloudDesktopRuntime(source);
    assert.deepEqual(plain(configured.platform['container-v2'][1].securityContext), source['container-v2'][1].securityContext);
});

test('an unconfigured desktop does not receive vendor, credentials, Web ports, ingress or menus', () => {
    const state = editor();
    state.applyCloudDesktopManifest();
    const main = state.json.platform['container-v2'][0];
    assert.equal(main.env, undefined);
    assert.equal(main.ports, undefined);
    assert.equal(main.command, undefined);
    assert.equal(main.volumeMounts, undefined);
    assert.equal(state.json.platform.volumes.length, 1);
    assert.equal(state.json.platform.ingress.length, 0);
    assert.equal(state.json.bindings, undefined);
    assert.equal(state.form.startParams.some(p => /PASSWORD|SELKIES/.test(p.name)), false);
});

test('save and reload retain authored ingress, menu, frontend and authentication parameters', () => {
    const state = editor();
    state.json.platform = platformFixture();
    state.form.startParams = [{ name: 'LOGIN_SECRET', type: 'text', values_text: '', required: true }];
    state.form.ingress = [{ name: '入口', domainParam: 'DOMAIN_URL', autoSSL: false, required: true, routes: [{ path: '/desktop', backend: { name: 'demo-desktop', port: 6901, match: 'Prefix' } }] }];
    state.json.bindings = [{ name: 'founder', load_mode: 'iframe', backend_config: { type: 'external', backend_url: 'http://custom.example/desktop' }, menu: [{ title: '用户菜单', do: 'home' }] }];
    state.json.web = { type: 'zip', url: 'file:///Storage/custom.zip' };
    state.applyCloudDesktopManifest();
    assert.deepEqual(plain(state.json.platform.cloudDesktop.imageVersions), ['v1', 'v2']);
    assert.equal(state.json.application.annotation?.['w7panel.com/image_version'], undefined);
    state.json.platform.startParams = state.serializeStartParams();
    const saved = plain(state.json);
    const reopened = editor();
    reopened.json = saved;
    reopened.form.cloudDesktopVersions = [];
    reopened.initCloudDesktopManifest(saved.platform);
    reopened.initApplicationConfig(saved.platform);
    reopened.form.startParams = saved.platform.startParams;
    reopened.applyCloudDesktopManifest();
    reopened.applyCloudDesktopManifest();
    assert.equal(reopened.form.cloudDesktopTemplate, 'other:{version}');
    assert.deepEqual(plain(reopened.form.cloudDesktopVersions), ['v1', 'v2']);
    assert.equal(reopened.json.platform.volumes.length, 2);
    assert.equal(reopened.form.containers[1].ports[0].containerPort, 6901);
    assert.equal(reopened.json.platform.ingress[0].routes[0].path, '/desktop');
    assert.equal(reopened.json.bindings[0].backend_config.backend_url, 'http://custom.example/desktop');
    assert.equal(reopened.json.web.url, 'file:///Storage/custom.zip');
    assert.equal(reopened.form.startParams.filter(p => p.name === 'LOGIN_SECRET').length, 1);
});

test('start-parameter-only submit retains imported desktop fields and attachments', () => {
    const state = editor();
    const source = { application: { type: 'cloud-desktop' }, platform: { unknown: { keep: true }, startParams: [{ name: 'CUSTOM', type: 'text', values_text: 'old' }] }, web: { url: 'keep.zip' } };
    state.option = { startParamsOnly: true };
    state.beginStartParamsInitialization(source);
    state.form.startParams = [{ name: 'CUSTOM', type: 'text', values_text: 'new' }];
    state.$emit = (_event, manifest) => {
        assert.equal(manifest.platform.unknown.keep, true);
        assert.equal(manifest.web.url, 'keep.zip');
        assert.equal(manifest.platform.startParams[0].values_text, 'new');
        assert.equal(manifest.platform['container-v2'], undefined);
    };
    context.jsyaml = { dump: JSON.stringify };
    assert.equal(state.submitStartParamsOnly({}, () => {}), true);
    assert.equal(source.platform.startParams[0].values_text, 'old');
});

test('desktop version and rootfs stay on platform and shared settings survive a type switch', async () => {
    const state = switchingEditor();
    const annotation = { 'w7panel.com/core-app': 'true', 'custom/keep': 'yes' };
    state.json.application.annotation = { ...annotation };
    state.json.platform = platformFixture();
    state.applyCloudDesktopManifest();
    assert.deepEqual(plain(state.json.platform.cloudDesktop.imageVersions), ['v1', 'v2']);
    assert.equal(state.json.platform.cloudDesktop.rootfs[0].name, 'desktop');
    assert.deepEqual(state.json.application.annotation, annotation);
    const baseInfo = { once: true, annotation: { 'custom/base': 'keep' } };
    state.identifie = 'demo-desktop';
    state.loadFormulaSetting = async () => baseInfo;
    state.shouldSaveFormulaTypeSetting = api.manifestMetadataMethods.shouldSaveFormulaTypeSetting;
    let saved;
    context.myAxios = { post: async (url, data) => { assert.equal(url, '/respo/setting/set'); saved = plain(data.base_info); } };
    await api.manifestMetadataMethods.saveFormulaTypeSetting.call(state);
    assert.deepEqual(saved, { ...baseInfo, once: false });
    assert.equal(baseInfo.once, true);
    state.cleanupTypeSpecificManifest('cloud-desktop', 'system-image');
    assert.equal(state.json.platform.cloudDesktop, undefined);
    assert.deepEqual(state.json.application.annotation, annotation);
});

test('leaving desktop cleans its runtime and entering desktop clears incompatible configuration', () => {
    const state = editor();
    state.json.platform = platformFixture();
    state.form.startParams = [{ name: 'CUSTOM', values_text: 'keep' }];
    state.applyCloudDesktopManifest();
    state.cleanupCloudDesktopType('cloud-desktop', 'docker');
    assert.equal(state.json.platform.runtimeClassName, undefined);
    assert.equal(state.json.platform.hostUsers, undefined);
    assert.equal(state.json.platform['container-v2'], undefined);
    assert.equal(state.json.platform.volumes.some(volume => volume.name === 'system-rootfs'), false);
    assert.deepEqual(plain(state.form.startParams), [{ name: 'CUSTOM', values_text: 'keep' }]);
    for (const previous of ['docker', 'system-image', 'tradition']) {
        state.json.source = { url: 'old-source' };
        state.json.platform.ingress = [{ domain: 'old-domain' }];
        state.cleanupCloudDesktopType(previous, 'cloud-desktop');
        assert.equal(state.json.source, undefined);
        assert.equal(state.json.platform.ingress, undefined);
        assert.deepEqual(plain(state.form.containers), []);
        state.applyCloudDesktopManifest();
        assert.equal(state.json.platform.runtimeClassName, 'sysbox-runc');
    }
});

test('image configuration changes dispatch only to the selected type', () => {
    const calls = [];
    const state = {
        form: { type: 'cloud-desktop' },
        get manifestType() { return context.getManifestType(this.form.type); },
        invokeManifestType(hook) { return context.manifestTypes.invoke(this.form.type, hook, this); },
        changeForm() {},
        syncCloudDesktopConfig: () => calls.push('desktop'),
        syncSystemImageConfig: () => calls.push('system'),
    };
    api.typeRoutingMethods.syncImageTypeConfig.call(state);
    state.form.type = 'system-image';
    api.typeRoutingMethods.syncImageTypeConfig.call(state);
    state.form.type = 'tradition';
    api.typeRoutingMethods.syncImageTypeConfig.call(state);
    assert.deepEqual(calls, ['desktop', 'system']);
});

function switchingEditor() {
    const state = editor();
    Object.assign(state, api.systemImageManifestMethods, api.traditionManifestMethods,
        api.manifestSourceMethods, api.typeRoutingMethods, api.manifestSourceState(), {
            cleanupAppPluginType() {}, cleanupHelmType() {}, cleanupGatewayPluginType() {},
        });
    Object.assign(state.form, api.systemImageFormDefaults(), api.traditionFormDefaults(), {
        depends: [], dependsIn: [],
    });
    return state;
}

for (const [previous, next] of [
    ['cloud-desktop', 'system-image'], ['system-image', 'cloud-desktop'],
    ['cloud-desktop', 'docker'], ['docker', 'cloud-desktop'],
    ['cloud-desktop', 'tradition'], ['tradition', 'cloud-desktop'],
]) {
    test(`type change ${previous} → ${next} cannot restore the previous image, versions or attachments`, () => {
        const state = switchingEditor();
        Object.assign(state.form, {
            type: next, cloudDesktopTemplate: 'desktop:{version}', cloudDesktopVersions: ['desktop-v1'],
            systemImageTemplate: 'ubuntu:{version}', systemImageVersions: ['system-v1'],
            traditionImageTemplate: 'php:{version}', traditionImageVersion: ['tradition-v1'],
        });
        state.json.platform = platformFixture();
        state.json.platform.ingress = [{ domain: 'old.example' }];
        state.form.ingress = plain(state.json.platform.ingress);
        state.zip.url = 'file:///old-source.zip';
        state.web.url = 'file:///old-web.zip';
        state.json.source = { type: 'zip', url: state.zip.url };
        state.json.web = { type: 'zip', url: state.web.url };
        state.cleanupTypeSpecificManifest(previous, next);
        state.syncManifestSourceForType();
        assert.equal(state.json.source, undefined);
        assert.equal(state.json.web, undefined);
        assert.equal(state.zip.url, '');
        assert.equal(state.web.url, '');
        assert.equal(state.form.cloudDesktopTemplate, '');
        assert.deepEqual(plain(state.form.cloudDesktopVersions), []);
        if ([previous, next].includes('system-image')) {
            assert.equal(state.form.systemImageTemplate, '');
            assert.deepEqual(plain(state.form.systemImageVersions), []);
        }
        if ([previous, next].includes('tradition')) {
            assert.equal(state.form.traditionImageTemplate, '');
            assert.deepEqual(plain(state.form.traditionImageVersion), []);
        }
        if (next === 'cloud-desktop') {
            state.applyCloudDesktopManifest();
            assert.equal(state.json.platform['container-v2'][0].image, '');
        } else if (next === 'system-image') {
            state.applySystemImageManifest();
            assert.equal(state.json.platform['container-v2'][0].image, '');
        }
        state.cleanupTypeSpecificManifest(next, previous);
        state.syncManifestSourceForType();
        assert.equal(state.json.web, undefined);
        assert.equal(state.form.cloudDesktopTemplate, '');
    });
}

test('opening another manifest resets missing source and frontend attachments', () => {
    const state = switchingEditor();
    state.initManifestSource({ source: { type: 'zip', url: 'file:///source.zip' }, web: { type: 'zip', url: 'file:///web.zip' } });
    state.initManifestSource({});
    state.form.type = 'docker';
    state.syncManifestSourceForType();
    assert.equal(state.json.source, undefined);
    assert.equal(state.json.web, undefined);
    assert.equal(state.zip.name, '');
    assert.equal(state.web.name, '');
});

test('delayed settings cannot repopulate a type after switching away and back', async () => {
    let finish;
    context.myAxios = { post: () => new Promise(resolve => { finish = resolve; }) };
    const state = switchingEditor();
    state.identifie = 'demo-desktop';
    state.loadFormulaSetting = api.manifestMetadataMethods.loadFormulaSetting;
    state.applyFormulaSetting = api.manifestMetadataMethods.applyFormulaSetting;
    const pending = state.loadFormulaSetting();
    state.form.type = 'system-image';
    state.cleanupTypeSpecificManifest('cloud-desktop', 'system-image');
    state.form.type = 'cloud-desktop';
    state.cleanupTypeSpecificManifest('system-image', 'cloud-desktop');
    finish({ data: { data: { base_info: { annotation: { 'w7panel.com/image_version': 'old-v1' } } } } });
    await pending;
    assert.deepEqual(plain(state.form.cloudDesktopVersions), []);
    assert.equal(state.formulaSettingLoaded, true);
});
