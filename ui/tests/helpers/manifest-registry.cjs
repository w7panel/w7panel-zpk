const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// Load the real registrations without a bundler or network requests.
module.exports = function registryGlobals() {
    const context = { TextEncoder, clearTimeout, setTimeout, window: { TextEncoder,
        btoa: value => Buffer.from(value, 'binary').toString('base64') } };
    for (const name of ['../../utils/app-attributes', 'docker-manifest', 'tradition-manifest', 'system-image-manifest',
        'cloud-desktop-manifest', 'plugin-app-manifest', 'gateway-plugin-manifest', 'helm-manifest',
        'manifest-type-registry', 'manifest-types']) {
        const source = fs.readFileSync(path.join(__dirname, '../../src/components/manifest', `${name}.js`), 'utf8');
        vm.runInNewContext(source.replace(/^import[\s\S]*?;\n/gm, '').replace(/export /g, ''), context);
    }
    return vm.runInNewContext(`({ normalizeArtifactAnnotations, manifestTypes, getManifestType, createManifestTypeRegistry,
        traditionSysboxRuntimeClassName, traditionToolDependency, isTraditionAppDependency,
        applyPluginTraditionDependencyStartParams, withPluginTraditionStartParams })`, context);
};
