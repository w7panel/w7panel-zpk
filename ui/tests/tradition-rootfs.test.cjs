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

for (const restore of [undefined, 'true', true, 'false', false]) {
    test(`traditional rootfs persists regardless of legacy restore=${restore}`, () => {
        const platform = { hostUsers: false, 'container-v2': [{ name: 'runtime' }] };
        const annotations = { 'w7panel.com/image_language': 'java', 'custom': 'keep' };
        if (restore !== undefined) annotations['w7.cc/system-reboot-restore'] = restore;
        const snapshot = JSON.stringify({ platform, annotations });
        const result = withTraditionAppSysbox(platform, annotations, 'demo');
        assert.equal(result.platform.runtimeClassName, 'sysbox-runc-lite');
        assert.equal(result.platform.hostUsers, undefined);
        assert.equal(result.annotations['w7.cc/system-reboot-restore'], undefined);
        assert.equal(result.annotations.custom, 'keep');
        const persistence = JSON.parse(result.annotations['sysbox/rootfs-rw-layer'])[0];
        assert.equal(persistence.name, 'runtime');
        assert.equal(persistence.volumeName, 'site-storage');
        assert.equal(persistence.path, 'www/${RELEASE_NAME}/server/system/${IMAGE_VERSION}');
        assert.equal(persistence.persistentSpecialMounts, true);
        assert.equal(JSON.stringify({ platform, annotations }), snapshot);
    });
}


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
