const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const vm = require('node:vm');

function loadClient(props = {}, adapter = async () => ({ status: 200, data: { data: {} } })) {
    const storage = new Map();
    const calls = [];
    const origin = 'https://panel.example';
    const context = vm.createContext({
        URL, window: { location: { origin }, $wujie: { props } }, location: { origin },
        localStorage: { getItem: (key) => storage.get(key) || null, setItem: (key, value) => storage.set(key, value) },
        axios: { create(defaults) {
            let prepare = (value) => value;
            const getUri = (options) => {
                const url = String(options.url || '');
                return /^(?:https?:)?\/\//.test(url) ? url : (options.baseURL || defaults.baseURL).replace(/\/+$/, '') + '/' + url.replace(/^\/+/, '');
            };
            async function transport(options) {
                const config = prepare({ ...defaults, ...options, headers: { ...options.headers } });
                calls.push(config);
                return adapter(config, calls);
            }
            transport.getUri = getUri;
            transport.post = (url, data) => transport({ method: 'POST', url, data });
            transport.interceptors = { request: { use(handler) { prepare = handler; } } };
            return transport;
        } },
    });
    for (const name of ['request-base.js', 'panel-token.js', 'client.js']) {
        const source = readFileSync(join(__dirname, '../src/utils', name), 'utf8')
            .replace(/^import .*;\r?\n/gm, '').replace(/export function /g, 'function ');
        vm.runInContext(source, context);
    }
    return { context, storage, calls, client: context.createStandaloneClient() };
}
function unauthorized(message = 'token 错误') {
    return Object.assign(new Error(message), { response: { status: 401, data: { error: message } } });
}
const props = { frontend_props: { url: '/panel-api/v1/microapp/document/proxy' }, access_token: 'panel-oidc', paneltoken: 'panel-proxy' };

test('document base preserves proxy prefixes and existing API suffixes', () => {
    for (const [input, expected] of [
        [{}, '/doc'],
        [props, props.frontend_props.url + '/doc'],
        [{ frontendProps: { url: '/proxy/' } }, '/proxy/doc'],
        [{ roleConfig: { founder: { frontend_props: { url: 'https://panel.example/proxy/app/' } } } }, 'https://panel.example/proxy/app/doc'],
        [{ url: '/proxy/doc/' }, '/proxy/doc'],
    ]) {
        assert.equal(loadClient(input).context.getDocumentBaseURL(), expected);
    }
});

test('panel proxy login carries panel token, then business requests carry document JWT', async () => {
    const { client, calls } = loadClient(props, async (config) => config.url === '/login'
        ? { status: 200, data: { data: { token: 'document-jwt' } } }
        : { status: 200, data: { data: { id: 7 } } });
    const user = await client.start();
    assert.equal(user.id, 7);
    assert.equal(calls.length, 2);
    assert.equal(calls[0].baseURL, props.frontend_props.url + '/doc');
    assert.equal(calls[0].headers['X-W7Panel-Token'], 'panel-proxy');
    assert.equal(calls[0].data.access_token, 'panel-oidc');
    assert.equal(calls[0].headers['X-Document-Token'], undefined);
    assert.equal(calls[1].url, '/user');
    assert.equal(calls[1].headers['X-W7Panel-Token'], 'panel-proxy');
    assert.equal(calls[1].headers['X-Document-Token'], 'document-jwt');
});

test('panel token falls back to localStorage; credentials do not leave configured service paths', async () => {
    const { client, storage, calls } = loadClient({ frontend_props: props.frontend_props });
    storage.set('X-W7Panel-Token', 'stored-panel');
    await client.post('/file/list');
    assert.equal(calls[0].headers['X-W7Panel-Token'], 'stored-panel');
    for (const path of ['https://other.example/user', '//other.example/user', 'https://panel.example/panel-api/v1/microapp/other/proxy/user', '../../../other/user']) {
        await client.post(path);
        assert.equal(calls.at(-1).headers['X-W7Panel-Token'], undefined);
        assert.equal(calls.at(-1).headers['X-Document-Token'], undefined);
    }
    const direct = loadClient({ ...props, frontend_props: { ...props.frontend_props, document_url: 'https://document.example/doc' } });
    await direct.client.post('/user');
    assert.equal(direct.calls[0].headers['X-W7Panel-Token'], undefined);
});

test('concurrent expired document tokens share login and replay each request once', async () => {
    let loggedIn = false;
    const { client, calls } = loadClient(props, async (config) => {
        if (config.url === '/login') {
            await new Promise((resolve) => setImmediate(resolve));
            loggedIn = true;
            return { status: 200, data: { data: { token: 'renewed-jwt' } } };
        }
        if (!loggedIn) throw unauthorized();
        return { status: 200, data: { data: { ok: true } } };
    });
    await Promise.all([client.post('/library/list'), client.post('/user')]);
    assert.equal(calls.filter((call) => call.url === '/login').length, 1);
    assert.equal(calls.filter((call) => call.url === '/library/list').length, 2);
    assert.equal(calls.filter((call) => call.url === '/user').length, 2);
    assert(calls.slice(-2).every((call) => call.headers['X-Document-Token'] === 'renewed-jwt'));
});

test('panel 401 and failed login do not recursively retry document login', async () => {
    const proxy = loadClient(props, async () => { throw unauthorized('panel login required'); });
    await assert.rejects(proxy.client.post('/library/list'), /panel login required/);
    assert.equal(proxy.calls.length, 1);
    const login = loadClient(props, async () => { throw unauthorized(); });
    await assert.rejects(login.client.start());
    assert.equal(login.calls.length, 1);
    const retried = loadClient(props, async (config) => {
        if (config.url === '/login') return { status: 200, data: { data: { token: 'jwt' } } };
        throw unauthorized();
    });
    await assert.rejects(retried.client.post('/user'), /token 错误/);
    assert.equal(retried.calls.filter((call) => call.url === '/login').length, 1);
    assert.equal(retried.calls.length, 3);
});
