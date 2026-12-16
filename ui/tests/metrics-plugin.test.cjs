const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

const source = readFileSync(resolve(__dirname, '../src/components/manifest/helm-manifest.js'), 'utf8')
    .replace(/^import .*;\n/gm, '').replace(/export /g, '');
const sandbox = { module: { exports: {} } };
vm.runInNewContext(source + '\nmodule.exports = { helmManifestMethods, helmFormDefaults };', sandbox);
const { helmManifestMethods: methods, helmFormDefaults } = sandbox.module.exports;

test('monitoring chart saves, reloads and cleans native configuration', () => {
    const state = {
        form: { type: 'metrics-plugin', helm: { ...helmFormDefaults(), useHelm: true, repository: 'https://example.test/charts', chartName: 'prometheus', version: '1.0.0', kv: [{ name: 'retention', value: '15d' }] } },
        json: { source: {}, platform: { 'container-v2': [{ image: 'unused' }], volumes: [], ingress: [], shells: [], volumeClaimTemplates: [] } },
        getChartInfo() {},
    };
    assert.equal(methods.validateMetricsChart.call(state), true);
    methods.applyHelmPlatform.call(state);
    methods.cleanupHelmPlatformForSubmit.call(state);
    assert.equal(state.json.source, undefined);
    assert.equal(state.json.platform['container-v2'], undefined);
    assert.equal(state.json.platform.shells, undefined);
    assert.equal(state.json.platform.ingress, undefined);
    const saved = JSON.parse(JSON.stringify(state.json.platform));
    methods.applyHelmManifestForm.call(state, saved);
    assert.equal(state.form.helm.chartName, 'prometheus');
    assert.equal(state.form.helm.version, '1.0.0');
    assert.equal(state.form.helm.kv[0].value, '15d');
    state.form.helm.helmtype = '2';
    state.form.helm.chartName2 = 'file:///Storage/monitor.tgz';
    methods.applyHelmPlatform.call(state);
    methods.applyHelmManifestForm.call(state, state.json.platform);
    assert.equal(state.form.helm.chartName2, 'file:///Storage/monitor.tgz');
    assert.equal(methods.validateMetricsChart.call(state), true);
    state.form.helm.chartName2 = '  ';
    assert.equal(methods.validateMetricsChart.call(state), false);
});

test('switching between Helm and monitoring keeps chart; switching to containers removes it', () => {
    const state = { json: { platform: { helm: { chartName: 'monitor' } } } };
    methods.cleanupHelmType.call(state, 'helm', 'metrics-plugin');
    assert.equal(state.json.platform.helm.chartName, 'monitor');
    methods.cleanupHelmType.call(state, 'metrics-plugin', 'helm');
    assert.equal(state.json.platform.helm.chartName, 'monitor');
    methods.cleanupHelmType.call(state, 'metrics-plugin', 'docker');
    assert.equal(state.json.platform.helm, undefined);
});


for (const type of ['helm', 'metrics-plugin']) {
    test(type + ': disabled Helm saves only YAML and restores chart when re-enabled', () => {
        const state = {
            form: { type, helm: { ...helmFormDefaults(), useHelm: false, repository: 'https://example.test/charts', chartName: 'prometheus',
                kv: [{ name: 'stale', value: 'true' }], depend_yamls: [{ nameInput: 'monitor', yaml: 'apiVersion: v1\nkind: ConfigMap' }] } },
            json: { platform: {} }, getChartInfo() {},
        };
        methods.applyHelmPlatform.call(state);
        assert.deepEqual(JSON.parse(JSON.stringify(state.json.platform.helm)), { depend_yamls: [{ name: 'monitor.yaml', yaml: 'apiVersion: v1\nkind: ConfigMap' }] });
        const saved = JSON.parse(JSON.stringify(state.json.platform));
        state.form.helm.useHelm = true;
        methods.applyHelmPlatform.call(state);
        assert.equal(state.json.platform.helm.chartName, 'prometheus');
        assert.equal(state.json.platform.helm.depend_yamls.length, 1);
        methods.applyHelmManifestForm.call(state, saved);
        assert.equal(state.form.helm.useHelm, false);
        assert.equal(state.form.helm.depend_yamls[0].nameInput, 'monitor');
    });
}
