const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { test } = require('node:test');

function loadPage() {
    const dialogs = [], events = [], opened = [];
    let source = fs.readFileSync(path.join(__dirname, '../src/views/respo.vue'), 'utf8').match(/<script>([\s\S]*?)<\/script>/)[1];
    source = source.replace(/^import .*$/gm, '').replace('export default', 'module.exports =');
    const sandbox = {
        module: { exports: {} }, dfimg: '', w7Identifie: {},
        IconCopy: {}, IconExclamationCircleFill: {}, IconPlus: {}, IconSearch: {},
        modalConfirm: options => dialogs.push(options),
        emitWujieEvent: (...args) => events.push(args),
        window: { open: (...args) => opened.push(args) },
    };
    vm.runInNewContext(source, sandbox);
    return { page: { ...sandbox.module.exports.methods, webUrl: 'https://example.com/zpk' }, dialogs, events, opened };
}

test('unpublished artifacts keep direct installation', () => {
    const { page, dialogs, events } = loadPage();
    page.installEvent({ goods_id: 0, identifie: 'test-app' });
    assert.equal(dialogs.length, 0);
    assert.deepEqual(events[0], ['toStoreInstall', encodeURIComponent('https://example.com/zpk/respo/info/test-app')]);
});

for (const status of [0, 2, 3, 4, 5]) {
    test(`market artifact status ${status} redirects purchase before installation`, () => {
        const { page, dialogs, events, opened } = loadPage();
        page.installEvent({ goods_id: '123', audit_status: String(status), identifie: 'test-app' });
        assert.equal(events.length, 0);
        assert.equal(opened.length, 0);
        assert.equal(dialogs.length, 1);
        assert.match(dialogs[0].content, /已购买/);
        if (status !== 4) assert.match(dialogs[0].content, /我的发布/);
        dialogs[0].onOk();
        assert.equal(opened[0][0], status === 4 ? 'https://zm.w7.com/#/site-detail/123' : 'https://zm.w7.com/#/user-center/published');
        assert.equal(opened[0][2], 'noopener,noreferrer');
    });
}
