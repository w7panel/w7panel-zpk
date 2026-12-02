const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const MarkdownIt = require('markdown-it');
const markdownItTaskLists = require('markdown-it-task-lists');

function loadComponent(filename, globals = {}) {
    const source = fs.readFileSync(filename, 'utf8').split('<script>')[1].split('</script>')[0]
        .replace(/^import .*;\s*$/gm, '').replace('export default', 'module.exports =');
    const sandbox = {
        module: { exports: {} }, IconDelete: {}, IconEdit: {}, IconPlus: {}, MarkdownEditor: {},
        MarkdownIt, markdownItTaskLists, Message: { success() {}, error(error) { throw new Error(error); } },
        ...globals,
    };
    vm.runInNewContext(source, sandbox);
    const component = sandbox.module.exports;
    const state = { ...component.data(), ...component.methods, $emit() {} };
    for (const [name, getter] of Object.entries(component.computed || {})) {
        Object.defineProperty(state, name, { get: () => getter.call(state) });
    }
    return state;
}

test('artifact editor uses library paths for parsing, creation and ordering', async () => {
    const calls = [];
    const state = loadComponent(path.join(__dirname, '../src/views/description.vue'), {
        myAxios: { post: async (url, body) => { calls.push({ url, body }); return {}; } },
        messageSuccess() {}, messageWarning() {}, messageError() {},
    });
    state.identifie = 'example';
    state.docsFiles = state.parseDocsFiles({
        'guide.md': 'guide', 'manual/install.md': 'install', 'readme.md': 'library readme',
        'index.md': 'protected homepage', '.order': 'manual/install.md,guide.md,readme.md',
    });
    assert.deepEqual(Array.from(state.docsFiles, file => file.path), ['manual/install.md', 'guide.md', 'readme.md']);
    assert.equal(state.docsFiles[0].title, 'install');
    await state.postDocsOrderFile();
    assert.equal(calls[0].url, '/respo/document/file');
    assert.equal(calls[0].body.filename, '.order');
    assert.equal(calls[0].body.content, 'manual/install.md,guide.md,readme.md');

    state.createDialog.title = 'new guide';
    state.$nextTick = async () => {};
    state.selectDoc = () => {};
    await state.submitCreate();
    const saved = calls.find(call => call.body.filename === 'new guide.md');
    assert.equal(saved.url, '/respo/document/file');
    assert.equal(calls.some(call => call.url.includes('share-file')), false);

    state.renameDialog = { path: 'manual/install.md', title: 'setup', show: true };
    state.getFiles = async () => {};
    await state.submitRename();
    assert.equal(calls.some(call => call.body.filename === 'manual/setup.md'), true);
    assert.equal(calls.some(call => call.body.filename === 'setup.md'), false);
});

function workbench(post) {
    const state = loadComponent(path.join(__dirname, '../../modules/document/ui/src/components/workbench.vue'));
    state.client = { post };
    state.libraryRef = 'app/example';
    state.docsFiles = ['a.md', 'b.md'].map(filename => ({
        path: filename, title: filename, loaded: true, content: 'saved content', baseContent: 'saved content',
        dirty: false, can_write: true, can_delete: true,
    }));
    state.activeDocPath = 'a.md';
    state.mdtxt = 'unsaved draft';
    return state;
}

test('deleting another document preserves the current draft without saving it remotely', async () => {
    const calls = [];
    const state = workbench(async (url, body) => {
        calls.push({ url, body });
        if (url === '/file/list') return { can_create: true, files: [{ path: 'a.md', can_write: true, can_delete: true }] };
        if (url === '/file/read') return { content: 'saved content' };
        return {};
    });
    await state.deleteDoc('b.md');
    assert.equal(state.mdtxt, 'unsaved draft');
    assert.equal(state.activeDoc.content, 'unsaved draft');
    assert.equal(state.activeDoc.dirty, true);
    assert.equal(calls.some(call => call.url === '/file/read' || call.url === '/file/save'), false);
});

test('refresh preserves edits made while waiting for the file list', async () => {
    let complete;
    const state = workbench(() => new Promise(resolve => { complete = resolve; }));
    const pending = state.getFiles();
    state.mdtxt = 'newer unsaved draft';
    complete({ files: [{ path: 'a.md', can_write: true, can_delete: true }] });
    await pending;
    assert.equal(state.mdtxt, 'newer unsaved draft');
    assert.equal(state.activeDoc.dirty, true);
});
