const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const source = fs.readFileSync(path.join(__dirname, '../src/components/manifest/system-image-manifest.js'), 'utf8');
const sandbox = { module: { exports: {} } };
vm.runInNewContext(source.replace(/^import .*;\n/gm, '').replace(/export /g, '') + '\nmodule.exports = { withSystemImageRuntime };', sandbox);
const { withSystemImageRuntime } = sandbox.module.exports;

for (const legacy of [false, true]) {
    test(`system image keeps Sysrunc persistence without exposing rootfs (legacy=${legacy})`, () => {
        const platform = legacy ? {
            'container-v2': [{ name: 'ubuntu', volumeMounts: [{ name: 'system-rootfs', mountPath: '/system-rootfs' }] }],
        } : {};
        const snapshot = JSON.stringify(platform);
        const result = withSystemImageRuntime(platform, 'demo-ubuntu', 'ubuntu:{version}', ['/sbin/init']);
        const container = result.platform['container-v2'][0];
        assert.equal(container.volumeMounts, undefined);
        assert.equal(container.image, 'ubuntu:{version}');
        assert.equal(container.command[0], '/sbin/init');
        assert.equal(result.platform.volumes[0].name, 'system-rootfs');
        assert.equal(result.platform.volumes[0].persistentVolumeClaim.claimName, '');
        assert.equal(result.annotations, undefined);
        const persistence = result.rootfs[0];
        assert.deepEqual(Object.keys(persistence).sort(), ['name', 'path', 'volumeName']);
        assert.equal(persistence.volumeName, 'system-rootfs');
        assert.equal(persistence.name, container.name);
        assert.equal(persistence.path, 'system-rootfs/${RELEASE_NAME}/demo-ubuntu-${IMAGE_VERSION}/system');
        assert.equal(result.platform.runtimeClassName, undefined);
        assert.equal(result.platform.hostUsers, undefined);
        assert.equal(JSON.stringify(platform), snapshot);
    });
}
