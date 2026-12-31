const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest/tradition-manifest.js'), 'utf8');
const sandbox = { module: { exports: {} } };
vm.runInNewContext(source.replace(/^import .*;\n/gm, '').replace(/export /g, '')
    + '\nmodule.exports = { withTraditionAppSysbox, withTraditionAppStorage };', sandbox);
const { withTraditionAppSysbox, withTraditionAppStorage } = sandbox.module.exports;

test('traditional Sysbox runtime returns structured rootfs without changing the platform', () => {
    const platform = { hostUsers: false, 'container-v2': [{ name: 'prepare', isInitContainer: true }, { name: 'runtime' }] };
    const snapshot = JSON.stringify(platform);
    const result = withTraditionAppSysbox(platform, 'demo');
    assert.equal(result.platform.runtimeClassName, 'sysbox-runc-lite');
    assert.equal(result.platform.hostUsers, undefined);
    assert.equal(result.annotations, undefined);
    const persistence = result.rootfs[0];
    assert.equal(persistence.name, 'runtime');
    assert.equal(persistence.volumeName, 'site-storage');
    assert.equal(persistence.path, 'www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}');
    assert.deepEqual(Object.keys(persistence).sort(), ['name', 'path', 'volumeName']);
    assert.equal(JSON.stringify(platform), snapshot);
});

test('traditional site storage uses the release and leaves the source unchanged', () => {
    const platform = { 'container-v2': [{ name: 'runtime', volumeMounts: [{ name: 'extra', mountPath: '/extra' }] }] };
    const snapshot = JSON.stringify(platform);
    const result = withTraditionAppStorage(platform);
    const mounts = result['container-v2'][0].volumeMounts;
    assert.equal(mounts[0].name, 'extra');
    assert.equal(mounts[1].subPath, 'www/{{ .Release.Name }}/wwwroot');
    assert.equal(mounts[1].mountPath, '/www/wwwroot');
    assert.equal(JSON.stringify(platform), snapshot);
});
