const registryGlobals = require('./helpers/manifest-registry.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');
const clone = value => JSON.parse(JSON.stringify(value));
function load(file, names, extras = {}) {
    const source = fs.readFileSync(path.join(__dirname, '../src/components', file), 'utf8');
    const sandbox = { ...registryGlobals(), module: { exports: {} }, TextEncoder,
        window: { TextEncoder, btoa: value => Buffer.from(value, 'binary').toString('base64') }, ...extras };
    vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, '')
        + `\nmodule.exports = { ${names.join(',')} };`, sandbox);
    return sandbox.module.exports;
}
const tradition = load('manifest/tradition-manifest.js', ['traditionManifestMethods', 'traditionToolDependency', 'withTraditionStartParams', 'isTraditionBuiltInStartParamName']);
const application = load('manifest/application-config-manifest.js', ['applicationConfigManifestMethods'], tradition);
const start = load('manifest/start-params-manifest.js', ['startParamsManifestMethods'], tradition);
const docker = load('manifest/docker-manifest.js', ['dockerManifestMethods']);
function editor(ingress = []) {
    return {
        ...tradition.traditionManifestMethods, ...application.applicationConfigManifestMethods,
        ...start.startParamsManifestMethods, ...docker.dockerManifestMethods,
        form: { type: 'tradition', name: 'PHP', ingress: clone(ingress), containers: [{ ports: [{ containerPort: 9000 }] }],
            startParams: [], traditionImageVersion: ['8.3'], traditionPlugins: [], traditionNginxGateway: true },
        json: { application: { identifie: 'php' }, platform: { ingress: clone(ingress), custom: 'keep', 'container-v2': [{ name: 'php', ports: [{ containerPort: 9000 }] }] } },
        identifie: 'php', option: {}, normalizeApplicationVersions: value => value,
        setYaml() {}, ensureTraditionContainerDefaults() {},
        changeForm() {
            if (this.form.type === 'tradition') this.syncTraditionIngress();
            else this.applyIngressPlatform();
            this.json.platform.startParams = this.serializeStartParams();
        },
    };
}
const route = name => ({ name: 'default', autoSSL: false, required: true,
    routes: [{ path: '/', backend: { name, port: name === 'php' ? 9000 : 80, match: 'Prefix' } }] });

test('traditional tool remains named and selectable without manifest ports, preserving declared custom ports', () => {
    const ctx = editor();
    ctx.computedAppPort();
    const tool = ctx.app_names.find(item => item.id === 'w7-traditiontool');
    assert.equal(tool.title, '传统应用工具');
    assert.deepEqual(clone(ctx.app_ports['w7-traditiontool']), ['80']);
    assert.deepEqual(clone(ctx.app_ports.php), ['9000']);
    ctx.option.app_ports = [{ name: 'w7-traditiontool', title: '自定义工具', port: [8080] }];
    ctx.computedAppPort();
    assert.equal(ctx.app_names.filter(item => item.id === 'w7-traditiontool').length, 1);
    assert.equal(ctx.app_names.find(item => item.id === 'w7-traditiontool').title, '自定义工具');
    assert.deepEqual(clone(ctx.app_ports['w7-traditiontool']), ['8080']);
});

test('route editor can change from the tool to PHP and back, saving SSL and other routing fields', () => {
    const ctx = editor([route('w7-traditiontool')]);
    ctx.computedAppPort();
    const componentSource = fs.readFileSync(path.join(__dirname, '../src/components/form-ingress.vue'), 'utf8')
        .match(/<script>([\s\S]*?)<\/script>/)[1].replace(/^import .*;\n/gm, '').replace('export default', 'module.exports =');
    let event;
    const sandbox = { ...registryGlobals(), module: { exports: {} }, ManifestConfigTable: {}, ManifestConfigTableColumn: {}, emitWujieEvent: (name, payload) => { event = { name, payload }; } };
    vm.runInNewContext(componentSource, sandbox);
    const methods = sandbox.module.exports.methods;
    for (const name of ['php', 'w7-traditiontool']) {
        ctx.openDomainConfig();
        const dialog = { ...methods, modelValue: ctx.domainConfig.ingress, appNames: ctx.app_names,
            appPorts: ctx.app_ports, $emit() {} };
        dialog.openEdit(dialog.modelValue[0].routes[0], 0, 0);
        assert.equal(event.name, 'ingressEdit');
        assert.ok(event.payload.appList.find(item => item.id === name));
        const changed = clone(event.payload.ingress);
        changed.backend = { name, port: name === 'php' ? 9000 : 80, match: 'Exact', strategy: { custom: 'keep' } };
        event.payload.callback(changed);
        ctx.domainConfig.ingress[0].name = `group-${name}`;
        ctx.domainConfig.ingress[0].autoSSL = true;
        ctx.saveDomainConfig();
        assert.deepEqual(clone(ctx.json.platform.ingress[0].routes[0].backend), changed.backend);
        assert.equal(ctx.json.platform.ingress[0].name, `group-${name}`);
        assert.equal(ctx.json.platform.ingress[0].autoSSL, true);
        assert.equal(ctx.json.platform.custom, 'keep');
        assert.equal(ctx.form.startParams.find(item => item.name === 'DOMAIN_URL').values_text, '%DOMAIN_SSL_URL%');
        ctx.openDomainConfig();
        assert.equal(ctx.domainConfig.ingress[0].routes[0].backend.name, name);
        assert.equal(ctx.domainConfig.ingress[0].name, `group-${name}`);
        assert.equal(ctx.domainConfig.ingress[0].autoSSL, true);
        ctx.domainConfig.ingress[0].autoSSL = false;
        ctx.saveDomainConfig();
        assert.equal(ctx.form.startParams.find(item => item.name === 'DOMAIN_URL').values_text, '%DOMAIN_URL%');
        assert.equal(ctx.json.platform.ingress[0].autoSSL, false);
    }
});

test('only an explicit gateway switch replaces an existing backend', () => {
    const ctx = editor([route('php')]);
    ctx.syncTraditionIngress();
    assert.equal(ctx.form.ingress[0].routes[0].backend.name, 'php');
    ctx.syncTraditionIngress(true);
    assert.equal(ctx.form.ingress[0].routes[0].backend.name, 'w7-traditiontool');
    ctx.form.traditionNginxGateway = false;
    ctx.syncTraditionIngress(true);
    assert.equal(ctx.form.ingress[0].routes[0].backend.name, 'php');
    assert.equal(ctx.form.ingress[0].routes[0].backend.port, 9000);
});

for (const type of ['docker', 'tradition']) {
    test(`${type} shares domain parameter binding, group titles, SSL, required settings and route serialization`, () => {
        const ctx = editor([route('php'), { ...route('php'), name: 'admin', autoSSL: true, required: false }]);
        ctx.form.type = type;
        ctx.changeForm();
        const groups = ctx.json.platform.ingress;
        assert.equal(groups[0].domainParam, 'DOMAIN_URL');
        assert.equal(groups[1].domainParam, 'DOMAIN_URL_ADMIN');
        assert.equal(groups[0].required, true);
        assert.equal(groups[1].required, false);
        const params = ctx.json.platform.startParams;
        assert.equal(params.find(item => item.name === 'DOMAIN_URL').values_text, '%DOMAIN_URL%');
        assert.equal(params.find(item => item.name === 'DOMAIN_URL_ADMIN').values_text, '%DOMAIN_SSL_URL%');
        ctx.openDomainConfig();
        ctx.domainConfig.ingress[0].name = 'Public website';
        ctx.domainConfig.ingress[1].name = 'Admin website';
        ctx.domainConfig.ingress[1].autoSSL = false;
        ctx.domainConfig.ingress[1].required = true;
        ctx.saveDomainConfig();
        assert.equal(ctx.json.platform.ingress[1].domainParam, 'DOMAIN_URL_ADMIN');
        assert.equal(ctx.json.platform.ingress[1].required, true);
        assert.equal(ctx.form.startParams.find(item => item.name === 'DOMAIN_URL_ADMIN').title, 'Admin website');
        assert.equal(ctx.form.startParams.find(item => item.name === 'DOMAIN_URL_ADMIN').values_text, '%DOMAIN_URL%');
        const reopened = editor(ctx.json.platform.ingress);
        reopened.form.type = type;
        reopened.form.startParams = clone(ctx.json.platform.startParams);
        reopened.changeForm();
        assert.equal(reopened.json.platform.ingress[0].domainParam, 'DOMAIN_URL');
        assert.equal(reopened.json.platform.ingress[1].domainParam, 'DOMAIN_URL_ADMIN');
        assert.equal(reopened.form.startParams.filter(item => item.name === 'DOMAIN_URL').length, 1);
        reopened.form.ingress.pop();
        reopened.changeForm();
        assert.equal(reopened.form.startParams.some(item => item.name === 'DOMAIN_URL_ADMIN'), false);
    });
}

test('traditional defaults enter the shared domain flow and preserve old DOMAIN_URL without duplication', () => {
    const ctx = editor();
    ctx.form.startParams = [{ mark: 'environment-site', name: 'DOMAIN_URL', values_text: '%DOMAIN_SSL_URL%', module_name: '' }];
    ctx.initStartParams({ startParams: clone(ctx.form.startParams) });
    ctx.changeForm();
    assert.equal(ctx.json.platform.ingress.length, 1);
    assert.equal(ctx.json.platform.ingress[0].routes[0].backend.name, 'w7-traditiontool');
    assert.equal(ctx.json.platform.ingress[0].domainParam, 'DOMAIN_URL');
    assert.equal(ctx.form.startParams.filter(item => item.name === 'DOMAIN_URL').length, 1);
    assert.equal(ctx.form.startParams.find(item => item.name === 'DOMAIN_URL').values_text, '%DOMAIN_SSL_URL%');
});
