const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const { test } = require('node:test');
const source = fs.readFileSync(require('node:path').join(__dirname, '../src/components/files-manifestfront.vue'), 'utf8');
function method(name) {
    const match = source.match(new RegExp('^        ' + name + '\\([^]*?^        },', 'm'));
    assert.ok(match, name);
    return vm.runInNewContext('({' + match[0] + '})')[name];
}
function editor() {
    return {
        form: { type: 'docker' },
        systemVarOptions: [],
        wrapConfigVariable: method('wrapConfigVariable'),
        unwrapConfigVariable: method('unwrapConfigVariable'),
        parseConfigValue: method('parseConfigValue'),
        serializeConfigValue: method('serializeConfigValue'),
        serializeParamEntries: method('serializeParamEntries'),
    };
}
test('old system variable references survive loading and saving unchanged', () => {
    const ctx = editor();
    const original = Object.fromEntries(['group', 'openid', 'nickname', 'cloud_uid'].map(name => [name, '${system.' + name + '}']));
    const rows = Object.entries(original).map(([key, value]) => ({ key, ...ctx.parseConfigValue(value) }));
    assert.equal(JSON.stringify(ctx.serializeParamEntries(rows)), JSON.stringify(original));
});
test('configuration offers the new names and descriptions', () => {
    const ctx = editor();
    const options = method('systemBuiltinVarOptions').call(ctx).map(item => item.value);
    for (const name of ['appgroup', 'cloud_userinfo', 'oidc_endpoint']) assert.ok(options.includes('system.' + name));
    for (const name of ['group', 'openid', 'nickname', 'cloud_uid']) assert.ok(!options.includes('system.' + name));
    const descriptions = Object.fromEntries(method('frontendDefaultProps').call(ctx).map(item => [item.key, item.description]));
    assert.equal(descriptions.access_token, '面板登录用户的 token，用于与面板接口通信');
    assert.equal(descriptions.cloud_userinfo, '微擎云端用户信息');
    assert.equal(descriptions.oidc_endpoint, 'oidc发现端点，用于oidc登录对接');
    assert.ok(!descriptions.role.includes('technician'));
});
