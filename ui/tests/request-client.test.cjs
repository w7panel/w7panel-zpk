const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');

async function loadClient() {
    const authSource = readFileSync(resolve(__dirname, '../src/utils/request-auth.js'), 'utf8');
    const auth = await import(`data:text/javascript;base64,${Buffer.from(authSource).toString('base64')}`);
    const client = {
        defaults: { baseURL: 'https://panel.example/proxy/app/zpk' },
        interceptors: {
            request: { use(handler) { client.prepare = handler; } },
            response: { use(success, failure) { client.accept = success; client.reject = failure; } },
        },
        getUri(config) { return `${config.baseURL}/${config.url.replace(/^\/+/, '')}`; },
    };
    let savedToken = '';
    const context = vm.createContext({
        axios: { create() { return client; } },
        ...auth,
        getMicroAppProxyBase: () => '',
        getZpkBaseURL: () => client.defaults.baseURL,
        getPanelToken: () => '',
        getWujieAccessToken: () => 'panel-access-token',
        getZpkToken: () => 'local-jwt',
        setZpkToken: token => { if (token) savedToken = token; },
        alert() {}, message() {},
        URL,
        window: global.window,
    });
    const source = readFileSync(resolve(__dirname, '../src/utils/index.js'), 'utf8')
        .replace(/^import .*;\r?\n/gm, '')
        .replace('export function loginWithWujieAccessToken', 'function loginWithWujieAccessToken')
        .replace('export default myAxios;', '');
    vm.runInContext(source, context);
    return { client, savedToken: () => savedToken };
}

test('request client forwards panel credentials only to the configured ZPK', async () => {
    global.window = { location: { origin: 'https://panel.example' } };
    try {
        const { client, savedToken } = await loadClient();
        const local = { baseURL: client.defaults.baseURL, url: '/respo/add', headers: {} };
        client.prepare(local);
        assert.equal(local.headers['X-Zpk-Token'], 'local-jwt');
        assert.equal(local.headers['X-W7Panel-Access-Token'], 'panel-access-token');
        for (const request of [
            { url: 'https://zpk.w7.cc/respo/list' },
            { url: '//other.example/respo/list' },
            { baseURL: 'https://other.example/zpk', url: '/respo/list' },
            { url: '/oidc/w7panel/login' },
            { url: '/respo/list', _skipZpkAuth: true },
            { url: '/respo/list', _skipZpkTokenRefresh: true },
        ]) {
            const config = { baseURL: client.defaults.baseURL, headers: { 'X-Zpk-Token': 'old', 'X-W7Panel-Access-Token': 'old' }, ...request };
            client.prepare(config);
            assert.equal(config.headers['X-Zpk-Token'], undefined);
            assert.equal(config.headers['X-W7Panel-Access-Token'], undefined);
        }
        client.accept({ config: local, status: 200, headers: { 'x-zpk-token': 'renewed-jwt' } });
        assert.equal(savedToken(), 'renewed-jwt');
        client.accept({ config: { url: 'https://other.example/user' }, status: 200, headers: { 'x-zpk-token': 'foreign' } });
        assert.equal(savedToken(), 'renewed-jwt');
    } finally {
        delete global.window;
    }
});
