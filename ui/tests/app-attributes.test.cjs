const { test } = require('node:test');
const assert = require('node:assert/strict');

test('application switches save without dropping custom annotations or unknown attributes', async () => {
    const { readAppAttributes, withAppAttributes, customAnnotations } = await import('../src/utils/app-attributes.js');
    const annotation = {
        'w7panel.com/core-app': true, 'w7panel.com/deny-delete': 'true',
        'addon.w7panel.com/app-attribute': '["other"]', 'custom/key': 'text',
    };
    const form = readAppAttributes(annotation);
    assert.equal(form.coreApp, true);
    assert.equal(form.denyDelete, true);
    assert.deepEqual(customAnnotations(annotation), { 'custom/key': 'text' });
    form.coreApp = false;
    const saved = withAppAttributes(annotation, form);
    assert.deepEqual(saved, { 'w7panel.com/deny-delete': 'true', 'addon.w7panel.com/app-attribute': '["other"]', 'custom/key': 'text' });
    assert.deepEqual(readAppAttributes(saved), form);
    assert.deepEqual(withAppAttributes({}, readAppAttributes()), {});
    const disabled = { 'w7panel.com/core-app': false, 'w7panel.com/deny-delete': 'false' };
    assert.deepEqual(withAppAttributes(disabled, readAppAttributes(disabled)), {});
    assert.deepEqual(customAnnotations(disabled), {});
    const official = { 'addon.w7panel.com/official-app': 'true' };
    const migrated = withAppAttributes(official, readAppAttributes(official));
    assert.deepEqual(migrated, { 'addon.w7panel.com/official-app': 'true' });
    assert.deepEqual(customAnnotations(migrated), { 'addon.w7panel.com/official-app': 'true' });
    assert.deepEqual(withAppAttributes({}, readAppAttributes(migrated)), {});
    const attributes = { 'addon.w7panel.com/app-attribute': '["deny-delete","custom"]' };
    assert.equal(readAppAttributes(attributes).denyDelete, false);
    assert.deepEqual(withAppAttributes(attributes, readAppAttributes(attributes)), attributes);
    assert.throws(() => readAppAttributes({ 'addon.w7panel.com/app-attribute': '{}' }));
});

test('editor preserves Pod settings and independent application extensions', async () => {
    const { customAnnotations } = await import('../src/utils/app-attributes.js');
    const source = { 'app.w7panel.com/inject-root-ca': 'false', 'addon.w7panel.com/parent': 'suite', 'custom/key': '001' };
    assert.deepEqual(customAnnotations(source), source);
});

test('editor leaves historical keys untouched', async () => {
    const { readAppAttributes, customAnnotations } = await import('../src/utils/app-attributes.js');
    const source = { 'w7.cc/core-app': 'true', 'w7.cc/lxcfs': 'false' };
    assert.equal(readAppAttributes(source).coreApp, false);
    assert.deepEqual(customAnnotations(source), source);
});
