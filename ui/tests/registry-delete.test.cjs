const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');

function loadDelete(post) {
    const source = readFileSync(resolve(__dirname, '../src/views/registry-detail.vue'), 'utf8');
    const start = source.indexOf('async batchDelTags()');
    const end = source.indexOf('reloadTagsAfterDelete(deletedCount) {', start);
    const success = [], errors = [], reloads = [];
    const methods = vm.runInNewContext(`({ ${source.slice(start, end)} })`, {
        myAxios: { post },
        messageSuccess: text => success.push(text),
        messageError: text => errors.push(text),
    });
    const context = {
        selectedTagKeys: ['v1', 'latest'], batchDeleting: false,
        $route: { params: { id: '12' } },
        reloadTagsAfterDelete: async count => reloads.push(count),
    };
    return { run: () => methods.batchDelTags.call(context), context, success, errors, reloads };
}

test('batch delete sends one request and waits before unlocking and refreshing', async () => {
    let complete;
    const calls = [];
    const state = loadDelete((...args) => {
        calls.push(JSON.parse(JSON.stringify(args)));
        return new Promise(resolve => { complete = resolve; });
    });
    const pending = state.run();
    assert.equal(state.context.batchDeleting, true);
    assert.equal(state.reloads.length, 0);
    await state.run(); // A second click must not issue another request.
    assert.equal(calls.length, 1);
    assert.deepEqual(calls[0], ['/v2/api/repository/tags/batch-del', { id: 12, tags: ['v1', 'latest'] }, { timeout: 0 }]);
    complete({ data: { data: { deleted_tags: ['v1'], failed_tags: [{ tag: 'latest', error: 'denied' }] } } });
    await pending;
    assert.deepEqual(state.reloads, [1]);
    assert.equal(state.context.batchDeleting, false);
    assert.equal(state.context.selectedTagKeys.length, 0);
    assert.equal(state.success.length, 1);
    assert.equal(state.errors.length, 1);
});

for (const [name, post] of [
    ['request rejection', async () => { throw new Error('network failure'); }],
    ['undefined response', async () => undefined],
]) {
    test(name + ' refreshes partial changes without announcing success', async () => {
        const state = loadDelete(post);
        await state.run();
        assert.deepEqual(state.reloads, [0]);
        assert.equal(state.success.length, 0);
        assert.equal(state.context.batchDeleting, false);
    });
}

test('refresh failure still releases deletion lock', async () => {
    const state = loadDelete(async () => ({ data: { data: { deleted_tags: ['v1', 'latest'], failed_tags: [] } } }));
    state.context.reloadTagsAfterDelete = async () => { throw new Error('reload failed'); };
    await assert.rejects(state.run(), /reload failed/);
    assert.equal(state.context.batchDeleting, false);
});
