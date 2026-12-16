const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const { pathToFileURL } = require('node:url');

function dataURL(source) {
    return `data:text/javascript;base64,${Buffer.from(source).toString('base64')}`;
}
async function loadImportModule() {
    const base = dataURL(readFileSync(resolve(__dirname, '../src/utils/request-base.js'), 'utf8'));
    const yaml = pathToFileURL(require.resolve('js-yaml')).href;
    const source = readFileSync(resolve(__dirname, '../src/utils/child-app-import.js'), 'utf8')
        .replace("from 'js-yaml'", `from '${yaml}'`)
        .replace("from '@/utils/request-base'", `from '${base}'`);
    return import(dataURL(source));
}

test('child import includes multi-install applications; dependency selector remains install-once', async () => {
    global.window = { location: { origin: 'https://local.example' } };
    try {
        const api = await loadImportModule();
        const list = [
            { identifie: 'once', install_only_once: true },
            { identifie: 'seller', install_only_once: false },
            { name: 'invalid' },
        ];
        assert.deepEqual(api.normalizeChildImportList(list).map(row => row.identifie), ['once']);
        assert.deepEqual(api.normalizeChildImportList(list, '', false).map(row => row.identifie), ['once', 'seller']);
        for (const tab of ['local', 'official']) {
            const requests = [];
            const client = { get: async (url, options) => {
                requests.push({ url, ...options });
                return { data: { data: { list, total: 2, page: 1, limit: 8 } } };
            } };
            const children = await api.fetchChildImportList(client, tab, { keyword: 'seller', page: 1 }, false);
            assert.equal(requests[0].params.install_only_once, false);
            assert.equal(requests[0].params.keyword, 'seller');
            assert.equal(children.list.length, 2);
            assert.equal(children.list[1].install_only_once, false);
            const dependencies = await api.fetchChildImportList(client, tab);
            assert.equal(requests[1].params.install_only_once, true);
            assert.deepEqual(dependencies.list.map(row => row.identifie), ['once']);
            await api.fetchChildImportListFromSource(client, 'https://repository.example/zpk', { keyword: 'seller' });
            assert.equal(requests[2].params.install_only_once, false);
            assert.equal(requests[2].params.keyword, 'seller');
        }
    } finally {
        delete global.window;
    }
});
