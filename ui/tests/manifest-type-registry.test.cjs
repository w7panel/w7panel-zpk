const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');
const registryGlobals = require('./helpers/manifest-registry.cjs');
const plain = value => JSON.parse(JSON.stringify(value));

test('registration rejects duplicate types and conflicting methods before changing the registry', () => {
    const { createManifestTypeRegistry } = registryGlobals();
    const registry = createManifestTypeRegistry([{ type: 'a', label: 'A', methods: { edit() {} } }]);
    assert.throws(() => registry.register({ type: 'a', label: 'duplicate' }), /重复注册/);
    assert.throws(() => registry.register({ type: 'b', label: 'B', methods: { edit() {} } }), /冲突/);
    registry.register({ type: 'with-form', label: 'form', formDefaults: () => ({ ownField: '' }) });
    assert.throws(() => registry.register({ type: 'other-form', label: 'other', formDefaults: () => ({ ownField: '' }) }), /表单字段.*冲突/);
    assert.equal(registry.list().length, 2);
});

function loadEditor(globals) {
    const context = { ...globals, module: { exports: {} }, clearTimeout, setTimeout, TextEncoder,
        jsyaml: require('../node_modules/js-yaml'),
        window: { TextEncoder, btoa: value => Buffer.from(value, 'binary').toString('base64') },
        myAxios: { post: async () => ({ data: { data: { list: [], base_info: {} } } }),
            get: async () => ({ data: { data: { manifest: 'platform:\n  depends: []\n' } } }) },
        messageError: error => { throw new Error(error); }, messageWarning() {}, messageSuccess() {},
    };
    for (const name of ['start-params-manifest', 'shell-manifest', 'dependency-manifest',
        'application-config-manifest', 'manifest-metadata', 'manifest-source', 'manifest-yaml']) {
        const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest', `${name}.js`), 'utf8');
        vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, ''), context);
    }
    for (const name of ['filesUpload', 'ManifestTypeFields', 'formIngress', 'w7Identifie',
        'ManifestConfigTable', 'ManifestConfigTableColumn', 'dependPicker', 'IconCheckCircleFill',
        'IconClose', 'IconExclamationCircleFill', 'IconLoading', 'IconPlus', 'IconUpload']) context[name] = {};
    context.normalizeDockerApplicationType = type => type === 'front' ? 'docker' : type || 'docker';
    const source = fs.readFileSync(path.join(__dirname, '../src/components/files-manifest.vue'), 'utf8')
        .split('<script>')[1].split('</script>')[0];
    vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm, '')
        .replace('export default', 'module.exports ='), context);
    const options = context.module.exports;
    const editor = { ...options.methods, option: { pureManifest: true }, info: {},
        $nextTick: callback => callback(), $emit() {}, identifie: 'demo-desktop' };
    Object.assign(editor, options.data.call(editor));
    for (const [name, get] of Object.entries(options.computed)) Object.defineProperty(editor, name, { get: () => get.call(editor) });
    editor.setYaml = () => { editor.yaml = context.jsyaml.dump(editor.json); };
    return editor;
}

test('a new module registered once participates in the real editor lifecycle and type switches', async () => {
    const globals = registryGlobals();
    const calls = [];
    globals.manifestTypes.register({
        type: 'test-runtime', label: '测试运行环境', category: '测试分类', once: false,
        formDefaults: () => ({ testImage: '' }),
        configuration: { title: '测试运行配置', fields: [{ key: 'testImage', label: '镜像地址' }] },
        runtimeKey: 'testRuntime',
        capabilities: { source: false, frontend: false, domain: false },
        hooks: {
            init(c, manifest) { calls.push('init'); c.form.testImage = manifest.platform?.testRuntime?.image || ''; },
            apply() { calls.push('apply'); },
            runtimeConfig(c) { return { image: c.form.testImage }; },
            startParams(c) { c.form.startParams = c.form.startParams.filter(param => param.name !== 'TEST_IMAGE');
                c.form.startParams.push({ name: 'TEST_IMAGE', type: 'text', values_text: c.form.testImage }); },
            isBuiltInParam(c, name) { return name === 'TEST_IMAGE'; },
            validate(c) { return c.form.testImage ? '' : '镜像不能为空'; },
            submit() { calls.push('submit'); },
        },
    });
    const editor = loadEditor(globals);
    editor.init('application:\n  type: test-runtime\n  annotation:\n    custom/keep: value\n  identifie: demo-desktop\nplatform:\n  testRuntime:\n    image: example:v1\n');
    assert.equal(editor.manifestTypeOptions.some(type => type.type === 'test-runtime'), true);
    assert.equal(editor.getDefaultTypeCategoryName(), '测试分类');
    assert.equal(editor.form.once, false);
    assert.equal(editor.manifestType.configuration.fields[0].key, 'testImage');
    editor.updateManifestTypeField('testImage', 'example:v2');
    editor.syncImageTypeConfig();
    assert.equal(editor.json.platform.testRuntime.image, 'example:v2');
    assert.equal(editor.json.platform.startParams.find(param => param.name === 'TEST_IMAGE').values_text, 'example:v2');
    assert.equal(editor.isBuiltInStartParam({ name: 'TEST_IMAGE' }), true);
    assert.deepEqual(plain(editor.json.application.annotation), { 'custom/keep': 'value' });
    assert.equal(editor.invokeManifestType('validate'), '');
    editor.$refs = { formref: { validate: callback => callback() } };
    const saved = await new Promise((resolve, reject) => {
        editor.$emit = (event, manifest) => { if (event === 'complete') resolve(plain(manifest)); };
        editor.submit({}, () => {}, () => reject(new Error('submit failed')));
    });
    assert.equal(saved.platform.testRuntime.image, 'example:v2');
    assert.deepEqual(saved.application.annotation, { 'custom/keep': 'value' });
    editor.applyFormTypeChange('test-runtime', 'docker');
    assert.equal(editor.json.platform.testRuntime, undefined);
    assert.equal(editor.form.testImage, '');
    assert.deepEqual(plain(editor.json.application.annotation), { 'custom/keep': 'value' });
    editor.applyFormTypeChange('docker', 'test-runtime');
    assert.equal(editor.form.testImage, '');
    assert.equal(editor.invokeManifestType('validate'), '镜像不能为空');
    assert.ok(calls.includes('init') && calls.includes('apply') && calls.includes('submit'));
});

test('registered form defaults are fresh for each editor and unknown imported annotations survive', () => {
    const { manifestTypes } = registryGlobals();
    const first = manifestTypes.collect('formDefaults');
    const second = manifestTypes.collect('formDefaults');
    first.cloudDesktopVersions.push('changed');
    assert.deepEqual(plain(second.cloudDesktopVersions), []);
    const editor = loadEditor(registryGlobals());
    editor.init('application:\n  type: unknown\n  annotation:\n    external/field: keep\nplatform: {}\n');
    editor.changeForm();
    assert.deepEqual(plain(editor.json.application.annotation), { 'external/field': 'keep' });
});

const fixtures = [
    { type: 'docker', platform: { 'container-v2': [{ name: 'web', image: 'nginx:1', ports: [{ containerPort: 8080 }] }] },
        verify: editor => assert.equal(editor.json.platform['container-v2'][0].ports[0].containerPort, 8080) },
    { type: 'system-image',
        platform: { systemImage: { imageVersions: ['24.04'] }, 'container-v2': [{ name: 'system', image: 'ubuntu:{version}', command: ['/sbin/init'] }] },
        verify: editor => { assert.equal(editor.json.platform.runtimeClassName, undefined);
            assert.equal(editor.json.platform['container-v2'][0].command[0], '/sbin/init'); } },
    { type: 'cloud-desktop',
        platform: { cloudDesktop: { imageVersions: ['v1'] }, 'container-v2': [{ name: 'desktop', image: 'desktop:{version}', ports: [{ containerPort: 6901 }] }] },
        verify: editor => { assert.equal(editor.json.platform['container-v2'][0].ports[0].containerPort, 6901);
            assert.equal(editor.form.cloudDesktopVersions[0], 'v1'); assert.equal(editor.form.systemImageVersions.length, 0); } },
    { type: 'tradition',
        platform: { tradition: { imageLanguage: 'php', imageVersions: ['8.3'] }, 'container-v2': [{ name: 'main', image: 'php:{version}' }] },
        verify: editor => { assert.equal(editor.form.traditionImageVersion[0], '8.3');
            assert.equal(editor.json.platform.runtimeClassName, undefined); } },
    { type: 'app-plugin', platform: { plugin: { traditionName: 'demo-php', traditionVersion: '8.3' } },
        verify: editor => assert.equal(editor.json.platform.plugin.traditionName, 'demo-php') },
    ...['helm', 'metrics-plugin'].map(type => ({ type, platform: { helm: { chartName: 'file:///chart.tgz', kv: [{ name: 'x', value: 'y' }] } },
        verify: editor => { assert.equal(editor.json.platform.helm.chartName, 'file:///chart.tgz');
            assert.equal(editor.json.platform.helm.kv[0].value, 'y'); assert.equal(editor.json.platform['container-v2'], undefined); } })),
    { type: 'gateway-plugin', platform: {}, verify: editor => {
        assert.equal(editor.form.once, true); assert.ok(editor.json.platform.gatewayPlugin);
        assert.equal(editor.json.platform['container-v2'], undefined);
    } },
];

for (const fixture of fixtures) {
    test(`${fixture.type}: real editor loading, save and reload retain its runtime contract`, () => {
        const globals = registryGlobals();
        const editor = loadEditor(globals);
        const yaml = require('../node_modules/js-yaml');
        editor.init(yaml.dump({ application: { type: fixture.type, identifie: 'demo-runtime', annotation: { 'custom/key': 'keep' } }, platform: fixture.platform }));
        editor.changeForm();
        editor.invokeManifestType('submit');
        globals.manifestTypes.saveRuntime(editor);
        assert.deepEqual(plain(editor.json.application.annotation), { 'custom/key': 'keep' });
        fixture.verify(editor);
        const reopened = loadEditor(globals);
        reopened.init(yaml.dump(editor.json));
        fixture.verify(reopened);
    });
}

for (const [type, key] of [['tradition', 'tradition'], ['system-image', 'systemImage'], ['cloud-desktop', 'cloudDesktop']]) {
    test(type + ': save normalized runtime config separately from shared annotations', async () => {
        const yaml = require('../node_modules/js-yaml');
        const editor = loadEditor(registryGlobals());
        const annotation = { 'w7panel.com/core-app': 'true', 'custom/key': 'keep' };
        const platform = { 'container-v2': [
            { name: 'init', isInitContainer: true, image: 'prepare:v1' },
            { name: 'main', image: 'runtime:{version}' },
        ] };
        platform[key] = { imageVersions: ['01', '02'] };
        if (type === 'system-image') platform.systemImage.category = 'enterprise-app';
        if (type === 'tradition') platform.tradition = { ...platform.tradition, imageLanguage: 'php', nginxGateway: false, plugins: [{ identifie: 'demo-plugin', name: 'Plugin', goodsId: 2 }] };
        editor.init(yaml.dump({ application: { type, identifie: 'demo-main', annotation }, platform }));
        editor.$refs = { formref: { validate: callback => callback() } };
        const saved = await new Promise((resolve, reject) => {
            editor.$emit = (event, manifest, content) => { if (event === 'complete') resolve(yaml.load(content)); };
            editor.submit({}, () => {}, () => reject(new Error('submit failed')));
        });
        assert.deepEqual(saved.application.annotation, annotation);
        assert.deepEqual(saved.platform[key].imageVersions, ['01', '02']);
        assert.equal(saved.platform[key].rootfs[0].name, 'main');
        assert.equal(saved.platform.runtimeClassName, undefined);
        assert.equal(saved.platform.hostUsers, undefined);
        const runtime = saved.platform.depends.filter(d => d.identifie === 'w7panel-sysrunc');
        assert.equal(runtime.length, 1);
        assert.equal(runtime[0].type, 'out');
        assert.equal(runtime[0].required, true);
        assert.equal(runtime[0].from, 'https://zpk.w7.cc');
        assert.equal(saved.platform[key].imageTemplate, undefined);
        assert.deepEqual(saved.platform['container-v2'].map(item => item.image), ['prepare:v1', 'runtime:{version}']);
        if (type === 'tradition') {
            assert.equal(saved.platform.tradition.imageLanguage, 'php');
            assert.equal(saved.platform.tradition.nginxGateway, false);
            assert.equal(saved.platform.tradition.plugins[0].identifie, 'demo-plugin');
        }
        if (type === 'system-image') assert.equal(saved.platform.systemImage.category, 'enterprise-app');
        const reopened = loadEditor(registryGlobals());
        reopened.init(yaml.dump(saved));
        reopened.applyFormulaSetting({ annotation: { 'w7panel.com/image_version': 'stale', 'w7.cc/nginx-gateway': 'true' } });
        reopened.changeForm();
        assert.deepEqual(plain(reopened.json.platform[key]), saved.platform[key]);
        reopened.applyFormTypeChange(type, 'docker');
        assert.equal(reopened.json.platform[key], undefined);
        assert.equal(reopened.json.application.annotation['custom/key'], 'keep');
    });
}

for (const [type, key, config] of [
    ['gateway-plugin', 'gatewayPlugin', {
        category: 'auth', supports: { global: false, rule: true }, defaultEnabled: false,
        runtime: { driver: 'higress-wasm/v1', config: { url: 'oci://example.org/demo', phase: 'AUTHN', priority: 10 } },
        defaultConfig: { mode: 'local' }, configSchema: { type: 'object' },
    }],
    ['app-plugin', 'plugin', {
        traditionName: 'demo-php', traditionVersion: '8.3', traditionLanguage: 'php', traditionImageTemplate: 'php:{version}',
    }],
]) {
    test(type + ': platform settings stay separate from generic annotations', async () => {
        const editor = loadEditor(registryGlobals());
        const yaml = require('../node_modules/js-yaml');
        const keep = { 'w7.cc/plugin-custom': 'keep', 'example.org/image_version': 'custom' };
        editor.init(yaml.dump({ application: { type, identifie: 'demo-plugin', annotation: keep }, platform: { [key]: config } }));
        editor.$refs = { formref: { validate: callback => callback() } };
        const saved = await new Promise((resolve, reject) => {
            editor.$emit = (event, manifest, content) => { if (event === 'complete') resolve(yaml.load(content)); };
            editor.submit({}, () => {}, () => reject(new Error('submit failed')));
        });
        assert.deepEqual(saved.application.annotation, keep);
        assert.deepEqual(saved.platform[key], config);
        assert.equal(saved.platform['container-v2'], undefined);
        const reopened = loadEditor(registryGlobals());
        reopened.init(yaml.dump(saved));
        reopened.changeForm();
        assert.deepEqual(plain(reopened.json.platform[key]), config);
        reopened.applyFormTypeChange(type, 'docker');
        assert.equal(reopened.json.platform[key], undefined);
    });
}

test('main editor locks the development type and keeps K8sYaml as a cloud native mode', () => {
    const yaml = require('js-yaml');
    const editor = loadEditor(registryGlobals());
    editor.option = { mainapp: true };
    editor.init('application: {identifie: demo-main}\nplatform: {}');
    assert.equal(editor.form.type, 'docker');
    assert.equal(editor.developmentType.label, '云原生应用');
    assert.deepEqual(Array.from(editor.configurationModes, entry => entry.type), ['docker', 'helm']);
    editor.applyFormTypeChange('docker', 'tradition');
    assert.equal(editor.form.type, 'docker');
    editor.applyFormTypeChange('docker', 'helm');
    editor.form.helm.depend_yamls.push({ nameInput: 'service', yaml: 'kind: Service' });
    editor.changeForm();
    editor.invokeManifestType('submit');
    assert.equal(editor.json.application.type, 'helm');
    const reopened = loadEditor(registryGlobals());
    reopened.option = { mainapp: true };
    reopened.init(yaml.dump(editor.json));
    assert.equal(reopened.form.type, 'helm');
    assert.equal(reopened.developmentType.label, '云原生应用');
    assert.equal(reopened.form.helm.depend_yamls[0].yaml, 'kind: Service');
    reopened.applyFormTypeChange('helm', 'metrics-plugin');
    assert.equal(reopened.form.type, 'helm');
    reopened.applyFormTypeChange('helm', 'docker');
    assert.equal(reopened.json.application.type, 'docker');
    assert.equal(reopened.json.platform.helm, undefined);
});

test('other main types and imported child applications cannot switch configuration modes', () => {
    const editor = loadEditor(registryGlobals());
    editor.option = { mainapp: true };
    for (const type of ['environment', 'app-plugin', 'system-image', 'cloud-desktop', 'gateway-plugin', 'metrics-plugin']) {
        editor.init(`application: {identifie: demo-main, type: ${type}}\nplatform: {}`);
        assert.equal(editor.configurationModes.length, 1);
        assert.equal(editor.canChangeType(editor.form.type, 'docker'), false);
        assert.equal(editor.canChangeType(editor.form.type, 'helm'), false);
    }
    editor.option = { pureManifest: true, startParamsOnly: true };
    editor.init('application: {identifie: demo-imported, type: helm}\nplatform: {}');
    editor.applyFormTypeChange('helm', 'docker');
    assert.equal(editor.form.type, 'helm');
});

test('creation writes the chosen name to the manifest without changing the reserved identifier', () => {
    const editor = loadEditor(registryGlobals());
    editor.option = { mainapp: true, creating: true };
    editor.init('application: {identifie: demo-main, name: demo-main, type: docker}\nplatform: {}');
    editor.form.name = '博客';
    editor.form.description = '站点介绍';
    editor.changeForm();
    assert.equal(editor.json.application.name, '博客');
    assert.equal(editor.json.application.description, '站点介绍');
    assert.equal(editor.json.application.identifie, 'demo-main');
});
