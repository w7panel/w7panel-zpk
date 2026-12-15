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
        'application-config-manifest', 'manifest-metadata', 'manifest-source', 'manifest-yaml', 'resource-manifest']) {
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
        annotationKeys: ['test/runtime'],
        capabilities: { source: false, frontend: false, domain: false },
        hooks: {
            init(c, manifest) { calls.push('init'); c.form.testImage = manifest.platform?.testRuntime?.image || ''; },
            apply(c) { calls.push('apply'); c.json.platform.testRuntime = { image: c.form.testImage }; },
            annotations(c, annotations) { return { ...annotations, 'test/runtime': c.form.testImage }; },
            startParams(c) { c.form.startParams = c.form.startParams.filter(param => param.name !== 'TEST_IMAGE');
                c.form.startParams.push({ name: 'TEST_IMAGE', type: 'text', values_text: c.form.testImage }); },
            isBuiltInParam(c, name) { return name === 'TEST_IMAGE'; },
            cleanup(c, previous) { if (previous === 'test-runtime') delete c.json.platform.testRuntime; },
            validate(c) { return c.form.testImage ? '' : '镜像不能为空'; },
            submit() { calls.push('submit'); },
        },
    });
    const editor = loadEditor(globals);
    editor.init('application:\n  type: test-runtime\n  identifie: demo-desktop\nplatform:\n  testRuntime:\n    image: example:v1\n');
    assert.equal(editor.manifestTypeOptions.some(type => type.type === 'test-runtime'), true);
    assert.equal(editor.getDefaultTypeCategoryName(), '测试分类');
    assert.equal(editor.form.once, false);
    assert.equal(editor.manifestType.configuration.fields[0].key, 'testImage');
    editor.updateManifestTypeField('testImage', 'example:v2');
    editor.syncImageTypeConfig();
    assert.equal(editor.json.platform.testRuntime.image, 'example:v2');
    assert.equal(editor.json.platform.startParams.find(param => param.name === 'TEST_IMAGE').values_text, 'example:v2');
    assert.equal(editor.isBuiltInStartParam({ name: 'TEST_IMAGE' }), true);
    assert.equal(editor.filterAnnotationsForType({ 'custom/keep': 'yes' })['test/runtime'], 'example:v2');
    assert.equal(editor.invokeManifestType('validate'), '');
    editor.$refs = { formref: { validate: callback => callback() } };
    const saved = await new Promise((resolve, reject) => {
        editor.$emit = (event, manifest) => { if (event === 'complete') resolve(plain(manifest)); };
        editor.submit({}, () => {}, () => reject(new Error('submit failed')));
    });
    assert.equal(saved.platform.testRuntime.image, 'example:v2');
    assert.equal(saved.application.annotation['test/runtime'], 'example:v2');
    editor.applyFormTypeChange('test-runtime', 'docker');
    assert.equal(editor.json.platform.testRuntime, undefined);
    assert.equal(editor.form.testImage, '');
    assert.equal(editor.filterAnnotationsForType({ 'test/runtime': 'old', 'custom/keep': 'yes' })['test/runtime'], undefined);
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
    assert.deepEqual(plain(manifestTypes.filterAnnotations('unknown', {}, { 'external/field': 'keep' })), { 'external/field': 'keep' });
});

const fixtures = [
    { type: 'docker', platform: { 'container-v2': [{ name: 'web', image: 'nginx:1', ports: [{ containerPort: 8080 }] }] },
        verify: editor => assert.equal(editor.json.platform['container-v2'][0].ports[0].containerPort, 8080) },
    { type: 'system-image', annotation: { 'w7panel.com/image_version': '24.04' },
        platform: { 'container-v2': [{ name: 'system', image: 'ubuntu:{version}', command: ['/sbin/init'] }] },
        verify: editor => { assert.equal(editor.json.platform.runtimeClassName, 'sysbox-runc');
            assert.equal(editor.json.platform['container-v2'][0].command[0], '/sbin/init'); } },
    { type: 'cloud-desktop', annotation: { 'w7panel.com/image_version': 'v1' },
        platform: { 'container-v2': [{ name: 'desktop', image: 'desktop:{version}', ports: [{ containerPort: 6901 }] }] },
        verify: editor => { assert.equal(editor.json.platform['container-v2'][0].ports[0].containerPort, 6901);
            assert.equal(editor.form.cloudDesktopVersions[0], 'v1'); assert.equal(editor.form.systemImageVersions.length, 0); } },
    { type: 'tradition', annotation: { 'w7panel.com/image_language': 'php', 'w7panel.com/image_template': 'php:{version}', 'w7panel.com/image_version': '8.3' },
        platform: {}, verify: editor => { assert.equal(editor.form.traditionImageVersion[0], '8.3');
            assert.equal(editor.json.platform.runtimeClassName, 'sysbox-runc-lite'); } },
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
        editor.init(yaml.dump({ application: { type: fixture.type, identifie: 'demo-runtime', annotation: fixture.annotation || {} }, platform: fixture.platform }));
        editor.changeForm();
        editor.json.application.annotation = editor.filterAnnotationsForType(editor.json.application.annotation);
        editor.invokeManifestType('submit');
        fixture.verify(editor);
        const reopened = loadEditor(globals);
        reopened.init(yaml.dump(editor.json));
        fixture.verify(reopened);
    });
}
