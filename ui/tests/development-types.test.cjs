const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');
const { createRouter, createMemoryHistory } = require('vue-router');
const registryGlobals = require('./helpers/manifest-registry.cjs');

const menus = [
    ['docker', '云原生应用'], ['tradition', '建站应用'], ['app-plugin', '建站插件'],
    ['system-image', '轻虚拟机'], ['cloud-desktop', '轻云桌面'],
    ['gateway-plugin', '网关插件'], ['metrics-plugin', '监控插件'],
];

function load(file, context) {
    const source = readFileSync(resolve(__dirname, '../src', file), 'utf8');
    const script = file.endsWith('.vue') ? source.split('<script>')[1].split('</script>')[0] : source;
    const module = {};
    vm.runInNewContext(script.replace(/^import [^;]+;/gm, '').replace('export default', 'module.exports ='),
        { ...context, module });
    return module.exports;
}

test('Wujie menu navigation accepts hash routes and releases the handler on unmount', async () => {
    const routes = [], handlers = new Set();
    const bus = {
        $on(event, handler) { assert.equal(event, 'routeChange'); handlers.add(handler); },
        $off(event, handler) { assert.equal(event, 'routeChange'); handlers.delete(handler); },
    };
    const options = load('App.vue', { window: { $wujie: { bus } } });
    for (const path of ['#/zpk/tradition', '/zpk/docker']) {
        const app = { $router: { push: route => routes.push(route) }, loginWithWujieAccessToken() {}, getUserInfo() {} };
        app.onRouteChange = options.methods.onRouteChange.bind(app);
        await options.created.call(app);
        handlers.forEach(handler => handler(path));
        options.beforeUnmount.call(app);
        assert.equal(handlers.size, 0);
    }
    assert.deepEqual(routes, ['/zpk/tradition', '/zpk/docker']);
});

test('saving a new application replaces the creation page unless the user has left', async () => {
    for (const result of ['success', 'left']) {
        const routes = [], errors = [];
        const options = load('views/respo-edit.vue', {
            filesManifest: {}, dependPicker: {}, IconArrowLeft: {}, IconDownload: {}, IconExclamationCircleFill: {}, IconPlus: {},
            messageSuccess() {}, messageError: message => errors.push(message),
            myAxios: { post: async url => {
                if (url === '/respo/manifest/file') return { status: 200 };
                assert.equal(url, '/respo/publish');
                if (result === 'left') page.$route = { name: 'zpk-tradition' };
                return { data: { code: 200 } };
            } },
        });
        const page = {
            ...options.methods, creating: true, $route: { query: { type: 'docker' } },
            $router: { replace: route => routes.push(route) }, $refs: {}, identifie: 'demo-app', version_id: '1.0.0',
            async cleanupUnusedTraditionTool() {}, getInfo(id, ready) { ready(); },
        };
        await page.complete({ application: { type: 'helm', name: 'Demo' } }, 'application: {type: helm}');
        await new Promise(resolve => setImmediate(resolve));
        assert.equal(errors.length, 0);
        assert.equal(routes.length, result === 'success' ? 1 : 0);
        if (result === 'success') {
            assert.equal(routes[0].name, 'zpk-version');
            assert.deepEqual({ ...routes[0].query }, { id: 'demo-app', type: 'docker', title: 'Demo' });
        }
    }
});

test('front package menus resolve to exactly seven lists without renaming market tags', () => {
    const types = registryGlobals();
    const router = load('router/index.js', { ...types, createRouter, createWebHashHistory: createMemoryHistory });
    assert.deepEqual(Array.from(types.manifestTypes.developmentTypes(), item => [item.type, item.label]), menus);
    for (const [type, label] of menus) {
        const list = types.developmentList(type);
        assert.equal(list.label, label);
        assert.equal(list.path, '/zpk/' + type);
        assert.equal(router.resolve(list.path).meta.applicationType, type);
    }
    assert.equal(router.hasRoute('zpk'), false);
    assert.equal(router.getRoutes().some(route => route.path === '/zpk'), false);
    for (const path of ['/', '/zpk']) {
        const redirect = router.resolve(path).matched.at(-1).redirect;
        assert.equal(redirect, '/zpk/docker');
        assert.equal(router.resolve(redirect).meta.applicationType, 'docker');
    }
    assert.equal(types.developmentList('helm').path, '/zpk/docker');
    assert.equal(types.developmentList('light').path, '/');
    assert.deepEqual(['tradition', 'app-plugin', 'system-image'].map(type => types.getManifestType(type).category),
        ['传统应用', '应用插件', '系统镜像']);
});

function listPage(type, post) {
    const requests = [], routes = [], errors = [];
    const options = load('views/respo.vue', {
        ...registryGlobals(), dfimg: '', w7Identifie: {}, IconPlus: {}, IconSearch: {}, IconCopy: {}, IconExclamationCircleFill: {},
        myAxios: { post, get: async (url, config) => {
            requests.push(config.params);
            return { data: { data: { list: [], total: 0 } } };
        } },
        messageError: error => errors.push(error),
    });
    const page = { ...options.data(), ...options.methods, $route: { meta: { applicationType: type } },
        $refs: { form: { validate: async () => undefined } }, $router: { push: route => routes.push(route) } };
    Object.defineProperty(page, 'applicationType', { get: () => options.computed.applicationType.call(page) });
    page.add = { title: 'demo-app', show: true, loading: false };
    return { page, requests, routes, errors, unmount: () => options.beforeUnmount.call(page) };
}

test('list and creation use the same menu type and open the initial editor', async () => {
    for (const [type] of menus) {
        const { page, requests, routes } = listPage(type, async (url, data) => {
            assert.equal(url, '/respo/add');
            assert.equal(data.formula_type, type);
            assert.equal(data.identifie, 'demo-app');
            return { data: { code: 200 } };
        });
        page.getData(2);
        assert.equal(requests[0].formula_type, type);
        assert.equal(requests[0].owner, true);
        assert.equal(requests[0].page, 2);
        await page.addRespo();
        assert.equal(routes[0].name, 'zpk-edit');
        assert.deepEqual({ ...routes[0].query }, { id:'demo-app', versionid:'1.0.0', type, create:'1' });
    }
});

test('failed requests and menu changes cannot open an unintended editor', async () => {
    for (const response of [undefined, { data: { code: 500 } }]) {
        const { page, routes, errors } = listPage('tradition', async () => response);
        await page.addRespo();
        assert.equal(routes.length, 0);
        assert.equal(errors.length, 1);
        assert.equal(page.add.loading, false);
    }
    let finish;
    const { page, routes, unmount } = listPage('docker', () => new Promise(resolve => { finish = resolve; }));
    const request = page.addRespo();
    await new Promise(resolve => setImmediate(resolve));
    unmount();
    finish({ data: { code: 200 } });
    await request;
    assert.equal(routes.length, 0);
});
