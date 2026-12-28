const { test } = require('node:test');
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { resolve } = require('node:path');
const vm = require('node:vm');

const source = readFileSync(resolve(__dirname, '../src/views/version.vue'), 'utf8');
const start = source.indexOf('normalizeVersionPrices() {');
const end = source.indexOf('getList(page = 1) {', start);
const flush = () => new Promise(resolve => setImmediate(resolve));

async function setup(saved = true) {
  const published = [];
  const methods = vm.runInNewContext('({' + source.slice(start, end) + '})', {
    myAxios: {
      async get() {
        return { data: { data: { ...state.info, version: { ...state.version, created_at: '2026-01-01' } } } };
      },
      async post(url) {
        if (url === '/respo/setting/get') {
          return { data: { data: { enable_service_package_fee: true } } };
        }
        assert.equal(url, '/respo/goods/set-service-fee');
        return saved ? { data: { code: 0 } } : undefined;
      },
    },
    messageSuccess() {},
    messageError: assert.fail,
  });
  const state = {
    ...methods, goods_id: 42, list: [], version: { id: 3, name: '1.0.0' },
    info: {
      install_service_fee: 12,
      service_packages: [{ id: 1, price: 9, month: 3, enabled: 2 }],
      version_prices: [{ id: 7, version: 2, price: 8 }],
    },
    versionsKV: { 2: '2.x' }, crossUpgrade: {}, instFee: {},
    $refs: { instFee: { validate: fn => fn() } },
    hydrateCrossUpgrade() {},
    toPublish(item) { published.push(item.name); },
  };
  state.getInstFee();
  await flush();
  return { state, published };
}

test('version fees retain their IDs when editing and sorting', async () => {
  const { state } = await setup();
  state.instFee.version_prices.push({ id: 4, version: 1, price: 0 });
  state.instFee.version_prices[0].price = '11';
  assert.deepEqual(Array.from(state.normalizeVersionPrices(), row => row.id), [4, 7]);
});

test('saving existing duplicate IDs republishes once and refreshes the assigned IDs', async () => {
  const { state, published } = await setup();
  state.info.service_packages.push({ id: 1, price: 16, month: 12, enabled: 2 });
  state.getInstFee();
  await flush();
  state.info.service_packages[1].id = 2;
  state.submitInstFee();
  await flush();
  assert.equal(state.instFee.service_packages[1].id, 2);
  state.submitInstFee();
  await flush();
  assert.deepEqual(published, ['1.0.0']);
});

for (const [label, edit] of Object.entries({
  'package price': fees => { fees.service_packages[0].price = '16'; },
  'package enabled': fees => { fees.service_packages[0].enabled = false; },
  'all packages disabled': fees => { fees.enable_service_package_fee = false; },
  'version prices': fees => { fees.version_prices[0].price = '17'; },
  'trial enabled': fees => { fees.trial_enabled = true; },
  'base price': fees => { fees.service_fee = '18'; },
})) {
  test('published goods refresh when only ' + label + ' changes, even on another page', async () => {
    const { state, published } = await setup();
    edit(state.instFee);
    state.submitInstFee();
    await flush();
    assert.deepEqual(published, ['1.0.0']);
  });
}

test('skip unchanged fees, unbound goods and failed saves', async () => {
  for (const mode of ['unchanged', 'new', 'failed']) {
    const { state, published } = await setup(mode !== 'failed');
    if (mode === 'new') state.goods_id = 0;
    state.instFee.service_packages[0].price = mode === 'unchanged' ? '9' : '19';
    state.submitInstFee();
    await flush();
    assert.deepEqual(published, [], mode);
  }
});
