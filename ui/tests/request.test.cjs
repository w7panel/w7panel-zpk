const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');

// These dependency-free ES modules are loaded unchanged, without a bundler or browser.
function loadModule(name) {
    const source = readFileSync(resolve(__dirname, '../src/utils', name), 'utf8');
    return import(`data:text/javascript;base64,${Buffer.from(source).toString('base64')}`);
}

test('request base preserves deployment prefixes and avoids duplicate /zpk', async () => {
    const base = await loadModule('request-base.js');
    global.window = {};
    assert.equal(base.getZpkBaseURL(), '/zpk');
    for (const [props, expected] of [
        [{ frontend_props: { url: 'https://panel.example/proxy/site/' } }, 'https://panel.example/proxy/site/zpk'],
        [{ frontendProps: { url: '/proxy/zpk/' } }, '/proxy/zpk'],
        [{ roleConfig: { zpk: { frontend_props: { url: '/role' } } } }, '/role/zpk'],
        [{ url: '/fallback/' }, '/fallback/zpk'],
    ]) {
        window.$wujie = { props };
        assert.equal(base.getZpkBaseURL(), expected);
    }
    assert.equal(base.joinUrl('/prefix///', '///files'), '/prefix/files');
    assert.equal(base.joinUrl('', '/files'), '/files');
    delete global.window;
});

test('official origins require exact matching and auth removal preserves unrelated headers', async () => {
    const auth = await loadModule('request-auth.js');
    global.window = { location: { origin: 'https://private.example' } };
    for (const url of ['https://zpk.w7.cc/path', 'https://api.zm.w7.com/path']) {
        assert.equal(auth.isOfficialZpkRequest({ url }), true);
    }
    for (const url of ['/local', 'http://zpk.w7.cc/path', 'https://zpk.w7.cc.evil.example/path', 'https://zpk.w7.cc@evil.example/path', 'https://[invalid']) {
        assert.equal(auth.isOfficialZpkRequest({ url }), false, url);
    }
    assert.equal(auth.isOfficialZpkRequest({ baseURL: 'https://zpk.w7.cc/prefix/', url: '/files' }), true);
    const headers = { 'x-zpk-token': 'secret', 'X-ZPK-TOKEN': 'secret', 'x-w7panel-access-token': 'panel-secret', Authorization: 'keep', Accept: 'application/json' };
    auth.removeZpkAuthHeaders(headers);
    assert.deepEqual(headers, { Authorization: 'keep', Accept: 'application/json' });
    const deleted = [];
    auth.removeZpkAuthHeaders({ delete: name => deleted.push(name) });
    assert.deepEqual(deleted, ['X-Zpk-Token', 'X-W7Panel-Access-Token']);
    auth.removeZpkAuthHeaders(null);
    delete global.window;
});


test('local credentials stay within the configured ZPK origin and path', async () => {
    const auth = await loadModule('request-auth.js');
    global.window = { location: { origin: 'https://panel.example' } };
    const baseURL = 'https://panel.example/proxy/app/zpk';
    for (const url of ['/v2/api/user', 'v2/api/user', `${baseURL}/v2/api/user`]) {
        assert.equal(auth.isOwnZpkRequest({ baseURL, url }, baseURL), true, url);
    }
    for (const url of [
        'https://other.example/proxy/app/zpk/user',
        '//other.example/proxy/app/zpk/user',
        'https://panel.example/proxy/app/zpk-other/user',
        `${baseURL}/../../../other/user`,
    ]) {
        assert.equal(auth.isOwnZpkRequest({ baseURL, url }, baseURL), false, url);
    }
    assert.equal(auth.isOwnZpkRequest({ baseURL: 'https://other.example/zpk', url: '/user' }, baseURL), false);
    delete global.window;
});
