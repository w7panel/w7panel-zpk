const registryGlobals = require('./helpers/manifest-registry.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest/resource-manifest.js'), 'utf8');
const sandbox = { ...registryGlobals(), module: { exports: {} } };
vm.runInNewContext(source.replace(/export /g, '') + '\nmodule.exports = { resourceManifestMethods };', sandbox);
const methods = sandbox.module.exports.resourceManifestMethods;
const container = limits => ({ resources: { limits } });
function editor(containers, params = [], type = 'docker', option = {}) {
    const errors = [];
    const context = {
        ...methods,
        form: { type, startParams: params }, option,
        json: { platform: { 'container-v2': containers } },
        $message: { error: value => errors.push(value) }, errors,
    };
    return context;
}
const values = context => Object.fromEntries(context.form.startParams.map(item => [item.type, item.values_text]));

test('confirming native container limits enables types with summed defaults, excluding init containers', () => {
    const context = editor([
        container({ cpu: '500m', memory: '1Gi', 'nvidia.com/gpu': '1' }),
        container({ cpu: '1', memory: '512Mi', 'nvidia.com/gpu': '2' }),
        { ...container({ cpu: '10', memory: '10Gi', 'nvidia.com/gpu': '10' }), isInitContainer: true },
    ]);
    context.syncContainerResourceStartParams([]);
    assert.deepEqual(values(context), { 'resource-cpu': '1.5', 'resource-memory': '1536', 'resource-gpu': '3' });
    assert.deepEqual(Array.from(context.form.startParams, item => item.unit), ['核', 'MiB', '个']);
    context.syncContainerResourceStartParams([]);
    assert.equal(context.form.startParams.length, 3);
});

test('container changes update inherited defaults and preserve manual defaults', () => {
    const previous = [container({ cpu: '500m', memory: '1Gi' })];
    const context = editor(previous);
    context.syncContainerResourceStartParams([]);
    context.form.startParams.find(item => item.type === 'resource-memory').values_text = '2048';
    context.json.platform['container-v2'] = [container({ cpu: '1', memory: '3Gi' })];
    context.syncContainerResourceStartParams(previous);
    assert.deepEqual(values(context), { 'resource-cpu': '1', 'resource-memory': '2048' });
});

test('ordinary serialization preserves cleared resource types until container settings are confirmed again', () => {
    const containers = [container({ cpu: '1' })];
    const context = editor(containers);
    context.syncContainerResourceStartParams();
    assert.equal(context.form.startParams.length, 0);
    context.syncContainerResourceStartParams(containers);
    assert.equal(values(context)['resource-cpu'], '1');
    context.form.startParams = [];
    context.syncContainerResourceStartParams();
    assert.equal(context.form.startParams.length, 0);
});

test('unsupported application types and start-params-only editing do not enable resource types', () => {
    for (const [type, option] of [['tradition', {}], ['helm', {}], ['docker', { startParamsOnly: true }]]) {
        const context = editor([container({ cpu: '1' })], [], type, option);
        context.syncContainerResourceStartParams([]);
        assert.equal(context.form.startParams.length, 0);
    }
});

test('empty and zero limits do not enable types, and ordinary parameter names are preserved on collision', () => {
    const param = { name: 'W7_RESOURCE_CPU', type: 'text', values_text: 'custom' };
    const context = editor([container({ cpu: '1', memory: '0' })], [param]);
    context.syncContainerResourceStartParams([]);
    assert.equal(context.form.startParams.length, 1);
    assert.equal(context.form.startParams[0], param);
    assert.equal(context.errors.length, 1);
    const empty = editor([container({}), container({ cpu: '0' })]);
    empty.syncContainerResourceStartParams([]);
    assert.equal(empty.form.startParams.length, 0);
});

test('confirming the first container on an empty manifest generates resource defaults', () => {
    const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest/application-config-manifest.js'), 'utf8');
    const plugin = { ...registryGlobals(),
        module: { exports: {} },
        emitWujieEvent(name, data, complete) {
            assert.equal(name, 'containerPlugin');
            complete({ containers: [container({ cpu: '250m' })] });
        },
        jsyaml: { dump: JSON.stringify },
    };
    vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, '')
        + '\nmodule.exports = applicationConfigManifestMethods;', plugin);
    const context = editor(undefined);
    Object.assign(context, {
        containerPluginData: {}, fillDefaultShellContainer() {}, applyPlatformShells() {},
        applyIngressPlatform() {}, syncApplicationBuiltInStartParams() {}, computedAppPort() {},
        serializeStartParams() { return this.form.startParams; },
    });
    plugin.module.exports.openAppset.call(context);
    assert.equal(context.json.platform.startParams[0].type, 'resource-cpu');
    assert.equal(context.json.platform.startParams[0].values_text, '0.25');
});
