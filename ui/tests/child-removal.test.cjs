const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const yaml = require('js-yaml');
const source = fs.readFileSync(path.join(__dirname, '../src/utils/child-app-import.js'), 'utf8')
    .replace(/^import .*;\n/gm, '').replace(/export /g, '');
const sandbox = { module: { exports: {} }, jsyaml: yaml };
vm.runInNewContext(source + '\nmodule.exports = { removeImportedChildren };', sandbox);
const { removeImportedChildren } = sandbox.module.exports;

function fixture({ failDelete = false, failRead = false, missing = false } = {}) {
    const root = { application: { identifie: 'root' }, platform: { depends: [
        { identifie: 'local-child', type: 'in' },
        { identifie: 'keep', type: 'in' },
    ] } };
    const original = yaml.dump(root);
    const child = yaml.dump({ application: { identifie: 'local-child', order: 1 } });
    const files = { 'manifest.yaml': original, 'keep/manifest.yaml': yaml.dump({ application: { identifie: 'keep', order: 2 } }) };
    if (!missing) files['local-child/manifest.yaml'] = child;
    const requests = [];
    const rootRef = {
        json: JSON.parse(JSON.stringify(root)),
        getSavedManifest() { return JSON.parse(JSON.stringify(root)); },
        removeChildDependencies(ids) { this.json.platform.depends = this.json.platform.depends.filter(item => !ids.includes(item.identifie)); },
        replaceZpk(json) { this.json = json; },
    };
    const client = { async post(url, params) {
        requests.push({ url, ...params });
        if (url.endsWith('path-tree')) return failRead ? undefined : { status: 200, data: { data: { list: { ...files } } } };
        if (failDelete && params.filename === 'local-child/manifest.yaml' && params.content === '') return undefined;
        if (params.content === '') delete files[params.filename];
        else files[params.filename] = params.content;
        return { status: 200 };
    } };
    return { rootRef, files, requests, original, child,
        run: () => removeImportedChildren(client, { rootRef, rootIdentifie: 'root', versionId: '1.0', list: {}, identifies: ['local-child'] }) };
}

test('normal locally added child is deleted even when editor file cache misses its manifest', async () => {
    const f = fixture();
    await f.run();
    assert.equal(f.files['local-child/manifest.yaml'], undefined);
    assert.equal(yaml.load(f.files['manifest.yaml']).platform.depends.length, 1);
    assert.equal(yaml.load(f.files['keep/manifest.yaml']).application.order, 1);
});

test('missing local child file still receives an idempotent delete request', async () => {
    const f = fixture({ missing: true });
    await f.run();
    assert.ok(f.requests.some(r => r.filename === 'local-child/manifest.yaml' && r.content === ''));
});

test('swallowed delete failure restores dependency and original local child file', async () => {
    const f = fixture({ failDelete: true });
    await assert.rejects(f.run(), /保存或删除子应用文件失败/);
    assert.equal(f.files['manifest.yaml'], f.original);
    assert.equal(f.files['local-child/manifest.yaml'], f.child);
    assert.equal(f.rootRef.json.platform.depends.length, 2);
    assert.equal(yaml.load(f.files['keep/manifest.yaml']).application.order, 2);
});

test('failed file snapshot leaves local child and main dependency untouched', async () => {
    const f = fixture({ failRead: true });
    await assert.rejects(f.run(), /读取子应用文件列表失败/);
    assert.equal(f.requests.length, 1);
    assert.equal(f.files['manifest.yaml'], f.original);
    assert.equal(f.rootRef.json.platform.depends.length, 2);
});
