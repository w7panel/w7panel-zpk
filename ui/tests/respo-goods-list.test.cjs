const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');

function setup(post) {
  const source = readFileSync(resolve(__dirname, '../src/views/respo.vue'), 'utf8');
  const start = source.indexOf('loadGoodsAuditStatus(list, requestId) {');
  const end = source.indexOf('    addRespo() {', start);
  const methods = vm.runInNewContext(`({ ${source.slice(start, end)} })`, {
    myAxios: {
      get: async () => ({ data: { data: { list: [{ identifie: 'test-app', goods_id: 7 }], total: 1 } } }),
      post,
    },
  });
  return { ...methods, listRequestId: 0, page: 1, paginate: 10, search: {} };
}
const flush = () => new Promise(resolve => setImmediate(resolve));

test('formula list becomes usable while goods service is pending and stays usable on failure', async () => {
  let rejectGoods;
  const state = setup(() => new Promise((resolve, reject) => { rejectGoods = reject; }));
  state.getData();
  await flush();
  assert.equal(state.loading, false);
  assert.equal(state.list[0].identifie, 'test-app');
  assert.equal(state.total, 1);
  rejectGoods(new Error('goods service unavailable'));
  await flush();
  assert.equal(state.list.length, 1);
  assert.equal(state.loading, false);
});

test('goods success fills audit fields and an obsolete response is ignored', async () => {
  let complete;
  const state = setup(() => new Promise(resolve => { complete = resolve; }));
  state.getData();
  await flush();
  complete({ data: { data: { 7: { audit_status: 3, audit_remark: 'reason' } } } });
  await flush();
  assert.equal(state.list[0].audit_status, 3);
  assert.equal(state.list[0].audit_remark, 'reason');
  state.loadGoodsAuditStatus(state.list, state.listRequestId);
  state.listRequestId++;
  complete({ data: { data: { 7: { audit_status: 2 } } } });
  await flush();
  assert.equal(state.list[0].audit_status, 3);
});

test('free formulas do not query goods service', () => {
  const state = setup(() => assert.fail('unexpected goods request'));
  state.loadGoodsAuditStatus([{ identifie: 'free-app', goods_id: 0 }], 0);
});
