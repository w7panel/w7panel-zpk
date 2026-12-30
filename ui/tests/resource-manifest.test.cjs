const registryGlobals = require('./helpers/manifest-registry.cjs');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const container = limits => ({ resources: { limits } });
test('native container resources stay independent of ordinary startup parameters', () => {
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
    const param = { name: 'W7_RESOURCE_CPU', type: 'text', values_text: 'custom' };
    const context = { form: { type: 'docker', startParams: [param] }, option: {}, json: { platform: {} } };
    Object.assign(context, {
        containerPluginData: {}, fillDefaultShellContainer() {}, applyPlatformShells() {},
        applyIngressPlatform() {}, syncApplicationBuiltInStartParams() {}, computedAppPort() {},
        serializeStartParams() { return this.form.startParams; },
    });
    plugin.module.exports.openAppset.call(context);
    assert.deepEqual(context.json.platform.startParams, [param]);
    assert.equal(context.json.platform['container-v2'][0].resources.limits.cpu, '250m');
});
