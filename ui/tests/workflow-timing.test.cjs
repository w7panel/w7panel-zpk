const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');
const { reactive } = require('vue');

function fixture(http = { post: async () => ({ data: { data: { list: [] } } }) }, reactiveState = false) {
    const text = readFileSync(resolve(__dirname, '../src/components/workflow/image-tasks.vue'), 'utf8');
    const script = text.split('<script>')[1].split('</script>')[0].replace(/^import .*;\n/gm, '').replace('export default', 'module.exports =');
    const errors = [], timers = new Map(); let timerID = 0;
    const sandbox = { module: { exports: {} }, userMixin: {}, IconFullscreen: {}, IconFullscreenExit: {}, IconClose: {}, markRaw: value => value, myAxios: http, messageError: value => errors.push(value), messageSuccess: () => {}, AbortController,
        setTimeout: callback => { timers.set(++timerID, callback); return timerID; }, clearTimeout: id => timers.delete(id) };
    vm.runInNewContext(script, sandbox);
    const component = sandbox.module.exports, state = reactiveState ? reactive(component.data()) : component.data();
    state.isFounder = true;
    state.$refs = {}; state.$nextTick = callback => callback();
    Object.entries(component.methods).forEach(([key, method]) => { state[key] = method.bind(state); });
    state.request = async () => ({});
    Object.entries(component.computed).forEach(([key, getter]) => {
        if (typeof getter === 'function') Object.defineProperty(state, key, { get: () => getter.call(state) });
    });
    state.config.tasks = [
        { id: 'base', name: '基础构建', stage: 1, action: 'build', source: 'original', tag_name: 'latest' },
        { id: 'cloud', name: '安装 cloud-init', stage: 2, action: 'build', source: 'task', source_task: 'base', tag_name: 'latest' },
        { id: 'tools', name: '安装工具', stage: 2, action: 'build', source: 'task', source_task: 'base', tag_name: 'latest' },
        { id: 'deploy', name: '部署应用', stage: 3, action: 'deploy', source: 'task', source_task: 'cloud', tag_name: 'latest' },
    ];
    return { state, errors, timers, component };
}

test('task history queries the selected task and ignores another task’s stale response', async () => {
    const { state } = fixture();
    const pending = [];
    state.request = (action, params) => new Promise(resolve => pending.push({ action, params, resolve }));
    state.showRuns(state.config.tasks[0]);
    state.showRuns(state.config.tasks[1]);
    assert.equal(pending[0].params.task_id, 'base');
    assert.equal(pending[1].params.task_id, 'cloud');
    pending[1].resolve({ list: [{ run_id: 'new-run', task_id: 'cloud' }] });
    await new Promise(resolve => setImmediate(resolve));
    pending[0].resolve({ list: [{ run_id: 'old-run', task_id: 'base' }] });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(state.runs.length, 1);
    assert.equal(state.runs[0].task_id, 'cloud');
    assert.equal(state.loadingRuns, false);
});

test('closing history invalidates pending results and logs request only the selected task', async () => {
    const { state } = fixture();
    let finish;
    state.request = () => new Promise(resolve => { finish = resolve; });
    state.showRuns(state.config.tasks[0]);
    state.closeRuns();
    finish({ list: [{ run_id: 'closed' }] });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(state.runs.length, 0);
    const calls = [];
    state.request = async (action, params) => { calls.push({ action, params }); return { log: 'cloud log' }; };
    await state.showLogs({ run_id: 'whole-run', task_id: 'cloud' });
    assert.equal(calls[0].action, 'logs');
    assert.equal(calls[0].params.run_id, 'whole-run');
    assert.equal(calls[0].params.task_id, 'cloud');
    assert.equal(state.logs, 'cloud log');
});

test('log line selection restarts follow, cancels old request and ignores stale output', async () => {
    const { state, timers } = fixture();
    const requests = [];
    state.request = (action, params, options) => new Promise(resolve => requests.push({ params, options, resolve }));
    const first = state.showLogs({ run_id: 'run-a' });
    assert.equal(requests[0].params.tail_lines, 100);
    assert.equal(timers.size, 0);
    state.logTailLines = 2000;
    const second = state.reloadLogs();
    assert.equal(requests[0].options.signal.aborted, true);
    assert.equal(requests[1].params.tail_lines, 2000);
    requests[1].resolve({ log: 'current', archived: false }); await second;
    assert.equal(timers.size, 1);
    requests[0].resolve({ log: 'stale' }); await first;
    assert.equal(state.logs, 'current');
    state.closeLogs();
    assert.equal(timers.size, 0);
    assert.equal(state.logsVisible, false);
});

test('follow off reads once; archived logs stop tracking and preserve archive notice', async () => {
    const { state, timers } = fixture();
    state.request = async () => ({ log: 'live', archived: false });
    await state.showLogs({ run_id: 'run-a' });
    assert.equal(timers.size, 1);
    state.logFollow = false; await state.reloadLogs();
    assert.equal(timers.size, 0);
    state.logFollow = true;
    state.request = async () => ({ log: 'saved fragment', archived: true, truncated: false });
    await state.reloadLogs();
    assert.equal(state.logArchived, true);
    assert.equal(state.logFollow, false);
    assert.equal(timers.size, 0);
});

test('follow failure pauses updates without replacing previously displayed logs', async () => {
    const { state, errors, timers } = fixture();
    state.request = async () => ({ log: 'previous lines' });
    await state.showLogs({ run_id: 'run-a' });
    state.request = async () => { throw new Error('network unavailable'); };
    await state.reloadLogs();
    assert.equal(state.logs, 'previous lines');
    assert.equal(state.logFollow, false);
    assert.equal(errors.length, 1);
    assert.equal(timers.size, 0);
});

test('saving a task commits the candidate only after success and blocks duplicate submissions', async () => {
    const { state } = fixture();
    state.editTask(state.config.tasks[3]);
    state.form.name = '新部署名称';
    const calls = []; let finish;
    state.request = (action, params) => { calls.push({ action, params }); return new Promise(resolve => { finish = resolve; }); };
    const pending = state.applyTask();
    assert.equal(state.saving, true);
    assert.equal(state.visible, true);
    assert.equal(state.config.tasks[3].name, '部署应用');
    assert.equal(calls[0].action, 'save');
    assert.equal(calls[0].params.config.tasks[3].name, '新部署名称');
    await state.applyTask();
    await state.removeTask(state.config.tasks[3]);
    assert.equal(calls.length, 1);
    finish({}); await pending;
    assert.equal(state.saving, false);
    assert.equal(state.visible, false);
    assert.equal(state.config.tasks[3].name, '新部署名称');
});

test('failed save keeps original list and editable draft for retry', async () => {
    const { state, errors } = fixture();
    state.editTask(state.config.tasks[3]);
    state.form.name = '待保存内容';
    state.request = async () => { throw new Error('保存失败'); };
    await state.applyTask();
    assert.equal(state.visible, true);
    assert.equal(state.saving, false);
    assert.equal(state.form.name, '待保存内容');
    assert.equal(state.config.tasks[3].name, '部署应用');
    assert.equal(errors.length, 1);
    state.request = async () => ({});
    await state.applyTask();
    assert.equal(state.config.tasks[3].name, '待保存内容');
    assert.equal(state.visible, false);
});

test('delete saves immediately and preserves the task when saving fails', async () => {
    const { state } = fixture();
    const task = state.config.tasks[3];
    state.request = async () => { throw new Error('保存失败'); };
    await state.removeTask(task);
    assert.equal(state.config.tasks.length, 4);
    const calls = [];
    state.request = async (action, params) => { calls.push({ action, params }); return {}; };
    await state.removeTask(task);
    assert.equal(calls[0].action, 'save');
    assert.equal(calls[0].params.config.tasks.length, 3);
    assert.equal(state.config.tasks.length, 3);
});

test('cluster selection restores current cluster for founder and remote config when editing', () => {
    const { state } = fixture();
    state.editTask();
    assert.equal(state.targetCluster, 'current');
    state.editTask({ ...state.config.tasks[3], k8s_config: 'remote-config' });
    assert.equal(state.targetCluster, 'remote');
    state.isFounder = false;
    state.editTask();
    assert.equal(state.targetCluster, 'remote');
});

test('target options remain populated and reopening reuses loaded options', async () => {
    const calls = [];
    const { state } = fixture({ post: async (url, params) => {
        calls.push({ url, params });
        return { data: { data: { list: ['default', 'apps'] } } };
    } });
    state.editTask();
    await state.loadTargets('namespaces');
    state.form.k8s_app_name = 'php';
    await state.loadTargets('namespaces');
    assert.equal(calls.length, 1);
    assert.deepEqual([...state.namespaces], ['default', 'apps']);
    state.targetCluster = 'remote';
    state.changeCluster();
    await state.loadTargets('namespaces');
    assert.equal(calls.length, 1, 'empty remote config must not query the current cluster');
});

test('kubeconfig import reads local file and loads remote namespaces', async () => {
    const calls = [];
    const { state } = fixture({ post: async (url, params) => {
        calls.push(params.k8s_config);
        return { data: { data: { list: ['remote-ns'] } } };
    } });
    state.editTask();
    state.targetCluster = 'remote';
    state.changeCluster();
    const input = { files: [{ text: async () => 'remote-config' }], value: 'config' };
    await state.importKubeconfig({ target: input });
    assert.equal(state.form.k8s_config, 'remote-config');
    assert.deepEqual(calls, ['remote-config']);
    assert.deepEqual([...state.namespaces], ['remote-ns']);
    assert.equal(input.value, '');
    assert.equal(state.importingConfig, false);
});

test('a late file read cannot overwrite another task editor', async () => {
    const { state } = fixture();
    state.editTask();
    state.targetCluster = 'remote';
    let resolve;
    const imported = state.importKubeconfig({ target: { files: [{ text: () => new Promise(done => { resolve = done; }) }], value: '' } });
    state.editTask();
    resolve('stale-config');
    await imported;
    assert.equal(state.form.k8s_config, '');
    assert.equal(state.importingConfig, false);
});


test('order dialog isolates draft and lists every eligible earlier build source', () => {
    const { state } = fixture(); state.loaded = true; state.openOrder();
    assert.equal(state.orderVisible, true);
    const deploy = state.orderTasks.find(t => t.id === 'deploy');
    assert.deepEqual(Array.from(state.orderSourceOptions(deploy), o => o.value), ['', 'base', 'cloud', 'tools']);
    state.changeOrderStage(deploy, 2);
    assert.deepEqual(Array.from(state.orderSourceOptions(deploy), o => o.value), ['', 'base']);
    assert.equal(state.orderSourceValue(deploy), '');
    assert.equal(deploy.source, 'original');
    assert.equal(deploy.source_task, '');
    assert.equal(state.config.tasks[3].stage, 3);
    state.setOrderSource(deploy, 'base');
    assert.equal(state.orderError, '');
    state.openOrder();
    assert.equal(state.orderTasks.find(t => t.id === 'deploy').stage, 3);
});

test('source options exclude self, concurrent, later and different trigger tasks', () => {
    const { state } = fixture(); state.loaded = true;
    state.config.tasks.push({ id: 'other', name: 'other', action: 'build', stage: 1, tag_name: 'v*', source: 'original' });
    state.openOrder();
    const cloud = state.orderTasks.find(t => t.id === 'cloud');
    assert.deepEqual(Array.from(state.orderSourceOptions(cloud), o => o.value), ['', 'base']);
    assert.equal(state.orderGroups.length, 2);
    state.changeOrderStage(state.orderTasks.find(t => t.id === 'base'), 3);
    assert.equal(state.orderError, '');
    assert.equal(cloud.source, 'original');
    assert.equal(cloud.source_task, '');
    state.setOrderSource(cloud, '');
    assert.equal(cloud.source, 'original');
    assert.equal(cloud.source_task, '');
});

test('batch save resets invalid sources and blocks duplicates, commits only after success', async () => {
    const { state } = fixture(); state.loaded = true; state.openOrder();
    const deploy = state.orderTasks.find(t => t.id === 'deploy');
    state.changeOrderStage(deploy, 1);
    assert.equal(deploy.source, 'original');
    let calls = 0, finish;
    state.request = () => { calls++; return new Promise(resolve => { finish = resolve; }); };
    deploy.stage = 4; state.setOrderSource(deploy, 'tools');
    const pending = state.applyOrder(); await state.applyOrder();
    assert.equal(calls, 1); assert.equal(state.config.tasks[3].stage, 3);
    finish({}); await pending;
    assert.equal(state.orderVisible, false); assert.equal(state.config.tasks[3].stage, 4);
    assert.equal(state.config.tasks[3].source_task, 'tools');
});

test('failed batch save preserves draft for retry and existing sparse stages', async () => {
    const { state } = fixture(); state.loaded = true; state.config.tasks[3].stage = 20;
    state.openOrder();
    assert.ok(state.orderStageOptions(state.orderTasks).some(o => o.value === 20));
    state.orderTasks[3].stage = 21;
    state.request = async () => { throw Error('failed'); };
    await state.applyOrder();
    assert.equal(state.orderVisible, true); assert.equal(state.config.tasks[3].stage, 20);
    assert.equal(state.orderTasks[3].stage, 21);
    state.request = async () => ({}); await state.applyOrder();
    assert.equal(state.config.tasks[3].stage, 21);
});

test('task editing preserves scheduling and new tasks default to original image', async () => {
    const { state } = fixture();
    state.editTask(); state.form.name = 'new'; state.form.tag_name = 'latest';
    await state.applyTask();
    const created = state.config.tasks.at(-1);
    assert.equal(created.source, 'original'); assert.equal(created.source_task, ''); assert.equal(created.stage, 1);
    state.editTask(state.config.tasks[3]); state.form.name = 'renamed';
    await state.applyTask();
    assert.equal(state.config.tasks[3].source_task, 'cloud'); assert.equal(state.config.tasks[3].stage, 3);
});

test('task rule changes cannot silently clear or invalidate image references', async () => {
    const { state, errors } = fixture();
    state.editTask(state.config.tasks[1]); state.form.tag_name = 'other';
    await state.applyTask();
    assert.equal(state.config.tasks[1].tag_name, 'latest'); assert.equal(state.config.tasks[1].source_task, 'base');
    assert.match(errors[0], /调整执行顺序/);
    state.form.tag_name = 'latest'; await state.applyTask(); assert.equal(state.visible, false);
});


test('changing a build order resets all invalid consumers but preserves valid references', () => {
    const { state } = fixture(); state.loaded = true; state.openOrder();
    state.changeOrderStage(state.orderTasks.find(t => t.id === 'cloud'), 3);
    const deploy = state.orderTasks.find(t => t.id === 'deploy');
    assert.equal(deploy.source, 'original'); assert.equal(deploy.source_task, '');
    assert.equal(state.orderTasks.find(t => t.id === 'tools').source_task, 'base');
    assert.equal(state.config.tasks[3].source_task, 'cloud');
    state.changeOrderStage(state.orderTasks.find(t => t.id === 'cloud'), 2);
    assert.equal(deploy.source, 'original');
    state.setOrderSource(deploy, 'cloud'); assert.equal(deploy.source_task, 'cloud');
    state.setOrderSource(state.orderTasks[0], 'deploy'); assert.equal(state.orderTasks[0].source, 'original');
});

test('manual execution lists the entire trigger group and preserves its order', async () => {
    const { state } = fixture();
    state.config.tasks.push({ id: 'other-group', name: '其他条件', stage: 1, action: 'build', source: 'original', tag_name: 'other' });
    state.request = async () => { assert.fail('opening manual execution must not fetch tags'); };
    await state.openManualRun(state.config.tasks[1]);
    assert.deepEqual(Array.from(state.manualTasks, task => task.id), ['base', 'cloud', 'tools', 'deploy']);
    assert.equal(state.manualForm.image, '');
});

test('manual execution submits the trimmed image once and opens existing history after enqueue', async () => {
    const { state } = fixture();
    state.request = async () => ({ list: ['ubuntu-24.04'] });
    await state.openManualRun(state.config.tasks[1]);
    state.manualForm.image = '  oowy/systemd:ubuntu-24.04  ';
    const calls = []; let finish, historyTask;
    state.request = (action, params) => { calls.push({ action, params }); return new Promise(resolve => { finish = resolve; }); };
    state.showRuns = task => { historyTask = task; };
    const pending = state.runManualTask();
    assert.equal(state.running, true);
    await state.runManualTask();
    assert.equal(calls.length, 1);
    assert.equal(calls[0].action, 'run');
    assert.equal(calls[0].params.image, 'oowy/systemd:ubuntu-24.04');
    assert.equal(calls[0].params.task_id, 'cloud');
    assert.equal(state.manualVisible, true);
    finish({ run_id: 'queued-run' }); await pending;
    assert.equal(state.running, false);
    assert.equal(state.manualVisible, false);
    assert.equal(historyTask.id, 'cloud');
});

test('manual execution rejects empty images and retains input after enqueue failure', async () => {
    const { state, errors } = fixture();
    state.request = async () => ({ list: ['ubuntu-24.04'] });
    await state.openManualRun(state.config.tasks[0]);
    let calls = 0;
    state.request = async () => { calls++; throw new Error('读取镜像版本失败'); };
    await state.runManualTask();
    assert.equal(calls, 0);
    state.manualForm.image = '  oowy/systemd:ubuntu-24.04  ';
    await state.runManualTask();
    assert.equal(calls, 1);
    assert.equal(state.manualVisible, true);
    assert.equal(state.manualForm.image, '  oowy/systemd:ubuntu-24.04  ');
    assert.equal(state.running, false);
    assert.equal(errors.length, 2);
});

test('closing or reopening manual execution clears image input without fetching tags', () => {
    const { state } = fixture();
    state.request = async () => { assert.fail('tag selector was removed'); };
    state.openManualRun(state.config.tasks[0]);
    state.manualForm.image = 'oowy/systemd:debian-bookworm';
    state.closeManualRun();
    assert.equal(state.manualTask, null);
    assert.equal(state.manualForm.image, '');
    state.openManualRun(state.config.tasks[1]);
    assert.equal(state.manualTask.id, 'cloud');
    assert.equal(state.manualForm.image, '');
});

test('history paginates and resets page when changing task or page size', async () => {
    const { state } = fixture();
    const calls = [];
    state.request = async (action, params) => { calls.push({ action, ...params }); return { list: [{ id: params.page }], total: 67 }; };
    await state.showRuns(state.config.tasks[0]);
    assert.deepEqual(calls[0], { action: 'runs', task_id: 'base', page: 1, page_size: 10 });
    assert.equal(state.runsPage.total, 67);
    await state.changeRunsPage(3);
    assert.equal(calls[1].page, 3);
    assert.equal(state.runs[0].id, 3);
    await state.changeRunsPageSize(20);
    assert.equal(calls[2].page, 1);
    assert.equal(calls[2].page_size, 20);
    await state.changeRunsPage(2);
    await state.showRuns(state.config.tasks[1]);
    assert.equal(calls.at(-1).task_id, 'cloud');
    assert.equal(calls.at(-1).page, 1);
});

test('late history page cannot replace the latest page or its total', async () => {
    const { state } = fixture();
    const pending = [];
    state.request = (action, params) => new Promise(resolve => pending.push({ params, resolve }));
    const first = state.showRuns(state.config.tasks[0]);
    const second = state.changeRunsPage(2);
    pending[1].resolve({ list: [{ id: 2 }], total: 25 }); await second;
    pending[0].resolve({ list: [{ id: 1 }], total: 24 }); await first;
    assert.equal(state.runs[0].id, 2);
    assert.equal(state.runsPage.page, 2);
    assert.equal(state.runsPage.total, 25);
});
