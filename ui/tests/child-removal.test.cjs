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

function typeSwitchFixture(options = {}) {
    const f = fixture(options);
    const draft = { application: { identifie: 'root', type: 'docker', name: '新名称' },
        platform: { depends: [{ identifie: 'keep', type: 'in' }], containers: [{ image: 'new:image' }] } };
    f.files['local-child/manifest.yaml'] = yaml.dump({ application: { identifie: 'local-child' },
        platform: { depends: [{ identifie: 'nested', type: 'in' }, { identifie: 'keep', type: 'in' }] } });
    f.files['nested/manifest.yaml'] = yaml.dump({ application: { identifie: 'nested' } });
    f.rootRef.json = draft;
    f.run = () => removeImportedChildren({ post: async (url, params) => {
        // Reuse the fixture's in-memory transport through a dedicated implementation.
        f.requests.push({ url, ...params });
        if (url.endsWith('path-tree')) return { status: 200, data: { data: { list: { ...f.files } } } };
        if (options.failDelete && params.filename === 'nested/manifest.yaml' && params.content === '') return undefined;
        if (params.content === '') delete f.files[params.filename];
        else f.files[params.filename] = params.content;
        return { status: 200 };
    } }, { rootRef: f.rootRef, rootIdentifie: 'root', versionId: '1.0',
        identifies: ['local-child'], manifestJSON: draft, removeUnreferencedTree: true });
    return f;
}

test('saving a new type removes the old tool tree, preserves shared children and saves current edits', async () => {
    const f = typeSwitchFixture();
    const result = await f.run();
    assert.equal(f.files['local-child/manifest.yaml'], undefined);
    assert.equal(f.files['nested/manifest.yaml'], undefined);
    assert.ok(f.files['keep/manifest.yaml']);
    const saved = yaml.load(f.files['manifest.yaml']);
    assert.equal(saved.application.type, 'docker');
    assert.equal(saved.application.name, '新名称');
    assert.equal(saved.platform.containers[0].image, 'new:image');
    assert.equal(result.rootManifest, f.files['manifest.yaml']);
});

test('failed type-switch cleanup restores files and persisted root while keeping the unsaved new type', async () => {
    const f = typeSwitchFixture({ failDelete: true });
    const tool = f.files['local-child/manifest.yaml'];
    await assert.rejects(f.run(), /保存或删除子应用文件失败/);
    assert.equal(f.files['manifest.yaml'], f.original);
    assert.equal(f.files['local-child/manifest.yaml'], tool);
    assert.ok(f.files['nested/manifest.yaml']);
    assert.equal(f.rootRef.json.application.type, 'docker');
});

test('a later save after cleanup performs no duplicate writes', async () => {
    const f = typeSwitchFixture();
    await f.run();
    f.requests.length = 0;
    assert.equal(await f.run(), null);
    assert.equal(f.requests.length, 1);
});

function saveFlowFixture(failCleanup = false) {
    const page = fs.readFileSync(path.join(__dirname, '../src/views/respo-edit.vue'), 'utf8');
    const methods = page.slice(page.indexOf('        async cleanupUnusedTraditionTool('), page.indexOf('        publish(noback)'));
    const calls = [], errors = [];
    const context = { module: { exports: {} }, jsyaml: yaml,
        traditionToolDependency: { identifie: 'w7-traditiontool' },
        myAxios: { post: async () => { calls.push('save'); return { status: 200 }; } },
        removeImportedChildren: async (client, params) => {
            calls.push('cleanup');
            assert.equal(params.manifestJSON.application.type, 'docker');
            if (failCleanup) throw new Error('cleanup failed');
            return { rootManifest: yaml.dump(params.manifestJSON) };
        }, messageSuccess: () => {}, messageError: error => errors.push(error) };
    vm.runInNewContext(`module.exports = { ${methods} };`, context);
    const json = { application: { type: 'docker' }, platform: { depends: [] } };
    const state = { ...context.module.exports, $refs: { form: { json, markManifestSaved: () => calls.push('marked') } },
        depends: [], applyRemovedChildrenResult: () => calls.push('applied'),
        ensureTraditionToolDependency: async () => { calls.push('import'); },
        getInfo: () => calls.push('publish') };
    return { state, json, calls, errors };
}

test('type-switch save waits for tool cleanup and does not write the root twice', async () => {
    const f = saveFlowFixture();
    await f.state.complete(f.json, yaml.dump(f.json), { stop: true }, () => f.calls.push('callback'));
    assert.deepEqual(f.calls, ['cleanup', 'applied', 'marked', 'callback']);
});

test('cleanup failure stops success callbacks and publishing', async () => {
    const f = saveFlowFixture(true);
    await f.state.complete(f.json, yaml.dump(f.json), {}, () => f.calls.push('callback'), () => f.calls.push('error'));
    assert.deepEqual(f.calls, ['cleanup', 'error']);
    assert.equal(f.errors[0], 'cleanup failed');
});

test('explicitly retained tool dependency and traditional saves keep the tool files', async () => {
    const f = saveFlowFixture();
    f.json.platform.depends.push({ identifie: 'w7-traditiontool', type: 'in' });
    await f.state.complete(f.json, yaml.dump(f.json), { stop: true });
    assert.deepEqual(f.calls, ['save', 'marked']);
    f.calls.length = 0;
    f.json.application.type = 'tradition';
    await f.state.complete(f.json, yaml.dump(f.json), { stop: true });
    assert.deepEqual(f.calls, ['import', 'save', 'marked']);
});
