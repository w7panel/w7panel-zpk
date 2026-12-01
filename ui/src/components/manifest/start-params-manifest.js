import jsyaml from 'js-yaml';
import {
    isTraditionBuiltInStartParamName,
} from '@/components/manifest/tradition-manifest';
import {
    isPluginTraditionStartParamName,
    withPluginTraditionStartParams,
} from '@/components/manifest/plugin-app-manifest';
import {
    isSystemImageBuiltInStartParamName,
} from '@/components/manifest/system-image-manifest';

const isDerivedDependencyReleaseStartParam = item => Boolean(
    item?.hidden && /_RELEASE_NAME$/.test(item?.name || ''),
);

const cloneManifestValue = value => JSON.parse(JSON.stringify(value));
const domainStartParam = () => ({
    mark: 'domain', name: 'DOMAIN_URL', title: '域名', required: true,
    values_text: '%DOMAIN_URL%', module_name: '',
});

export function startParamsFormDefaults() {
    return {
        startParams: [],
        mysql8: false,
        mysql5: false,
        redis: false,
        mongodb6: false,
        storage: false,
        domain: false,
    };
}

export function startParamsManifestState() {
    return {
        startParamsOnlySource: null,
        initializingStartParamsOnly: false,
        spEdit: {
            show: false,
            values: '',
        },
        spDesc: {
            show: false,
            item: null,
            value: '',
            type: 'text', unit: '', options: [], values_text: '',
        },
        disabledDomainStartParams: false,
        storageSettings: { show: false, mode: 'partition' },
    };
}

export const startParamsManifestWatch = {
    'form.storage'(value) {
        const params = this.form.type == 'tradition'
            ? []
            : [
                { mark: 'storage', name: 'global.cluster.storageRWmode', title: '读写模式', required: true, values_text: '%STORAGE_RW_MODE%', module_name: '' },
                { mark: 'storage', name: 'global.cluster.storageSize', title: '存储大小', required: true, values_text: '%STORAGE_SIZE%', module_name: '' },
                { mark: 'storage', name: 'global.cluster.storageClassName', title: '存储类', required: true, values_text: '%STORAGE_CLASS_NAME%', module_name: '' },
            ];
        this.checkStartParams(value, 'storage', params);
    },
    'form.mysql8'(value) {
        if (value && this.form.mysql5) this.form.mysql5 = false;
        this.checkStartParams(value, 'mysql8', [
            { mark: 'mysql8', name: 'MYSQL_DATABASE', title: 'mysql数据库', required: true, values_text: 'dbname_%RANDOM%', module_name: 'w7_mysql.DB_NAME' },
            { mark: 'mysql8', name: 'MYSQL_PASSWORD', title: 'mysql密码', required: true, values_text: '%MYSQL_ROOT_PASSWORD%', module_name: 'w7_mysql' },
            { mark: 'mysql8', name: 'MYSQL_USERNAME', title: 'mysql用户名', required: true, values_text: '%MYSQL_ROOT_USERNAME%', module_name: 'w7_mysql' },
            { mark: 'mysql8', name: 'MYSQL_PORT', title: 'mysql端口', required: true, values_text: '%PORT%', module_name: 'w7_mysql' },
            { mark: 'mysql8', name: 'MYSQL_HOST', title: 'mysql地址', required: true, values_text: '%HOST%', module_name: 'w7_mysql' },
        ]);
    },
    'form.mysql5'(value) {
        if (value && this.form.mysql8) this.form.mysql8 = false;
        this.checkStartParams(value, 'mysql5', [
            { mark: 'mysql5', name: 'MYSQL_DATABASE', title: 'mysql数据库', required: true, values_text: 'dbname_%RANDOM%', module_name: 'w7_mysql.DB_NAME' },
            { mark: 'mysql5', name: 'MYSQL_PASSWORD', title: 'mysql密码', required: true, values_text: '%MYSQL_ROOT_PASSWORD%', module_name: 'w7_mysql5' },
            { mark: 'mysql5', name: 'MYSQL_USERNAME', title: 'mysql用户名', required: true, values_text: '%MYSQL_ROOT_USERNAME%', module_name: 'w7_mysql5' },
            { mark: 'mysql5', name: 'MYSQL_PORT', title: 'mysql端口', required: true, values_text: '%PORT%', module_name: 'w7_mysql5' },
            { mark: 'mysql5', name: 'MYSQL_HOST', title: 'mysql地址', required: true, values_text: '%HOST%', module_name: 'w7_mysql5' },
        ]);
    },
    'form.redis'(value) {
        this.checkStartParams(value, 'redis', [
            { mark: 'redis', name: 'REDIS_PASSWORD', title: 'redis密码', required: true, values_text: '%REDIS_PASSWORD%', module_name: 'w7_redis' },
            { mark: 'redis', name: 'REDIS_PORT', title: 'redis端口', required: true, values_text: '%PORT%', module_name: 'w7_redis' },
            { mark: 'redis', name: 'REDIS_HOST', title: 'redis地址', required: true, values_text: '%HOST%', module_name: 'w7_redis' },
        ]);
    },
    'form.mongodb6'(value) {
        this.checkStartParams(value, 'mongodb6', [
            { mark: 'mongodb6', name: 'MONGO_PORT', title: '端口', required: true, values_text: '%PORT%', module_name: 'w7_mongodb' },
            { mark: 'mongodb6', name: 'MONGO_HOST', title: '内网域名', required: true, values_text: '%HOST%', module_name: 'w7_mongodb' },
            { mark: 'mongodb6', name: 'MONGO_INITDB_ROOT_PASSWORD', title: '密码', required: true, values_text: '%MONGO_INITDB_ROOT_PASSWORD%', module_name: 'w7_mongodb' },
            { mark: 'mongodb6', name: 'MONGO_INITDB_ROOT_USERNAME', title: '用户名', required: true, values_text: '%MONGO_INITDB_ROOT_USERNAME%', module_name: 'w7_mongodb' },
        ]);
    },
    'form.domain'(value) {
        if (this.initializingStartParamsOnly || this.option?.startParamsOnly) return;
        if (this.supportsDomainConfig()) {
            this.syncIngressDomainStartParams();
            this.getStart();
            return;
        }
        this.checkStartParams(value, 'domain', [
            domainStartParam(),
        ]);
    },
};

export const startParamsManifestMethods = {
    supportsDomainConfig() {
        return !['helm', 'metrics-plugin', 'app-plugin', 'gateway-plugin', 'system-image'].includes(this.form.type);
    },
    beginStartParamsInitialization(manifest) {
        this.initializingStartParamsOnly = Boolean(this.option?.startParamsOnly);
        this.startParamsOnlySource = this.option?.startParamsOnly
            ? cloneManifestValue(manifest || {})
            : null;
    },
    finishStartParamsInitialization() {
        if (!this.option?.startParamsOnly) {
            this.initializingStartParamsOnly = false;
            return false;
        }
        this.json = cloneManifestValue(this.startParamsOnlySource || {});
        this.json.platform = this.json.platform || {};
        this.form.startParams = this.markStartParamsForEditor(cloneManifestValue(
            this.startParamsOnlySource?.platform?.startParams || [],
        ));
        this.json.platform.startParams = this.serializeStartParamsOnly();
        this.yaml = jsyaml.dump(this.json);
        this.$nextTick(() => {
            this.initializingStartParamsOnly = false;
        });
        return true;
    },
    submitStartParamsOnly(otherData, callback) {
        if (!this.option?.startParamsOnly) return false;
        const manifest = cloneManifestValue(this.startParamsOnlySource || {});
        manifest.platform = manifest.platform || {};
        manifest.platform.startParams = this.serializeStartParamsOnly();
        this.json = manifest;
        this.yaml = jsyaml.dump(manifest);
        this.$emit('complete', manifest, this.yaml, otherData, callback);
        return true;
    },
    syncApplicationBuiltInStartParams() {
        if (this.option?.startParamsOnly) return;
        this.syncContainerResourceStartParams?.();
        if (this.form.type == 'app-plugin') {
            this.form.startParams = withPluginTraditionStartParams(
                this.form.startParams,
                this.form.traditionName,
            );
        } else if (this.form.type == 'tradition') {
            this.form.startParams = this.traditionStartParams();
        } else if (this.form.type === 'cloud-desktop') {
            this.form.startParams = this.cloudDesktopStartParams();
        } else if (this.form.type === 'system-image') {
            this.form.startParams = this.systemImageStartParams();
        } else if (this.form.type == 'docker') {
            this.syncDockerBuiltInStartParams();
        }
        this.syncIngressDomainStartParams();
        this.syncStorageModeStartParams();
        this.syncStorageModePVCReferences();
    },
    openStorageSettings() {
        this.storageSettings.mode = this.json?.platform?.storage?.mode || 'partition';
        this.storageSettings.show = true;
    },
    saveStorageSettings() {
        if (this.json?.platform?.volumeClaimTemplates?.length) {
            this.$message.error('已有 StatefulSet 存储声明模板，不能同时配置应用存储模式');
            return;
        }
        this.json.platform = this.json.platform || {};
        this.json.platform.storage = { mode: this.storageSettings.mode };
        this.storageSettings.show = false;
        this.getStart();
    },
    syncStorageModePVCReferences() {
        if (this.option?.startParamsOnly || !['docker', 'tradition', 'system-image', 'cloud-desktop'].includes(this.form.type)) return;
        const platform = this.json?.platform;
        const mode = platform?.storage?.mode;
        if (!['device', 'partition'].includes(mode)) return;
        for (const volume of platform.volumes || []) {
            const claim = volume.persistentVolumeClaim;
            if (!claim || !['', '%PVC_NAME%', '{{ .Values.PVC_NAME }}'].includes(String(claim.claimName || '').trim())) continue;
            claim.claimName = '';
        }

    },
    syncStorageModeStartParams() {
        if (!['docker', 'tradition', 'system-image', 'cloud-desktop'].includes(this.form.type)) return;
        const mode = this.json?.platform?.storage?.mode;
        if (!mode) return;
        const names = ['PVC_NAME', 'global.cluster.storageSize', 'global.cluster.storageClassName', 'global.cluster.storageRWmode', 'storage.size', 'storage.className', 'storage.accessMode'];
        this.form.startParams = this.form.startParams.filter(item => !names.includes(item.name) || item.module_name);
        const params = mode === 'device' ? [
            ['storage.size', '存储容量', '%STORAGE_SIZE%'],
            ['storage.className', '存储类', '%STORAGE_CLASS_NAME%'],
            ['storage.accessMode', '读写模式', '%STORAGE_RW_MODE%'],
        ] : [['PVC_NAME', '存储分区', '%PVC_NAME%']];
        this.form.startParams.push(...params.map(([name, title, values_text]) => ({
            mark: 'storage', name, title, values_text, required: true, module_name: '', type: 'text',
        })));
    },
    syncIngressDomainStartParams() {
        if (this.option?.startParamsOnly || !this.supportsDomainConfig()) return;
        this.normalizeIngressDomainGroups();
        const groups = (this.form.ingress || []).filter(item => this.formatIngressRoutes(item.routes || []).length > 0);
        const enabled = groups.length > 0;
        this.form.domain = enabled;
        this.disabledDomainStartParams = enabled;
        if (enabled) {
            const names = new Set(groups.map(item => item.domainParam));
            this.form.startParams = this.form.startParams.filter(item => !this.isDomainStartParam(item) || names.has(item.name));
            for (const group of groups) {
                const existing = this.form.startParams.find(item => item.name === group.domainParam);
                const param = {
                    ...domainStartParam(), name: group.domainParam, title: group.name || '域名',
                    required: group.required, values_text: group.autoSSL ? '%DOMAIN_SSL_URL%' : '%DOMAIN_URL%',
                };
                if (!existing) this.form.startParams.push(param);
                else if (this.isDomainStartParam(existing)) Object.assign(existing, param);
            }
        } else {
            this.form.startParams = this.form.startParams.filter(item => !this.isDomainStartParam(item));
        }
    },
    normalizeIngressDomainGroups() {
        if (this.option?.startParamsOnly || !this.supportsDomainConfig()) return;
        const used = new Set([...(this.form.ingress || []).map(item => item.domainParam), ...this.form.startParams.filter(item => !this.isDomainStartParam(item)).map(item => item.name)].filter(Boolean));
        let next = 2;
        (this.form.ingress || []).forEach((item, index) => {
            if (!item.domainParam && this.formatIngressRoutes(item.routes || []).length) {
                if (!used.has('DOMAIN_URL')) item.domainParam = 'DOMAIN_URL';
                else if (/^[A-Za-z][A-Za-z0-9_-]*$/.test(item.name || '')) {
                    const base = `DOMAIN_URL_${item.name.replace(/-/g, '_').toUpperCase()}`;
                    let name = base;
                    let suffix = 2;
                    while (used.has(name)) name = `${base}_${suffix++}`;
                    item.domainParam = name;
                } else {
                    while (used.has(`DOMAIN_URL_${next}`)) next++;
                    item.domainParam = `DOMAIN_URL_${next++}`;
                }
                used.add(item.domainParam);
            }
            if (index === 0) item.required = true;
            else if (typeof item.required !== 'boolean') item.required = false;
            if (typeof item.autoSSL !== 'boolean') {
                item.autoSSL = this.form.startParams.some(param => param.name === item.domainParam && param.values_text === '%DOMAIN_SSL_URL%');
            }
        });
    },
    initStartParams(platform = {}) {
        this.form.domain = false;
        this.disabledDomainStartParams = false;
        this.form.startParams = JSON.parse(JSON.stringify(platform.startParams || []))
            .filter(item => item?.mark !== 'environment-release'
                && !isDerivedDependencyReleaseStartParam(item));

        if (this.form.type === 'cloud-desktop') {
            this.form.startParams = this.cloudDesktopStartParams();
            this.form.storage = false;
            this.ensureCloudDesktopContainer();
        } else if (this.form.type === 'system-image') {
            this.form.startParams = this.systemImageStartParams();
            this.form.storage = false;
            this.ensureSystemImageContainer();
        } else if (this.form.type == 'tradition') {
            this.ensureTraditionContainerDefaults();
            this.syncTraditionIngress();
            this.form.startParams = this.traditionStartParams();
        }

        this.syncApplicationBuiltInStartParams();
        this.markStartParamsForEditor(this.form.startParams).forEach(item => {
            if (item.mark == 'mysql8' || item.mark == 'mysql5') this.form[item.mark] = true;
            if (item.mark == 'domain' && this.form.type !== 'docker') this.form.domain = true;
            if (item.mark == 'redis') this.form.redis = true;
            if (item.mark == 'mongodb6') this.form.mongodb6 = true;
            if (item.mark == 'storage') this.form.storage = true;
        });
        if (!['helm', 'metrics-plugin'].includes(this.form.type) && this.form.type != 'app-plugin'
            && (this.form.ingress || []).some(item => this.formatIngressRoutes(item.routes || []).length)) {
            this.form.domain = true;
            this.disabledDomainStartParams = true;
        }
    },
    isDomainStartParam(item) {
        return item?.mark === 'domain'
            || (!item?.module_name && (this.form.ingress || []).some(group => group.domainParam === item?.name)
                && ['%DOMAIN_URL%', '%DOMAIN_SSL_URL%'].includes(item?.values_text))
            || (!item?.module_name && /^DOMAIN_URL(?:_\d+)?$/.test(item?.name || '') && ['%DOMAIN_URL%', '%DOMAIN_SSL_URL%'].includes(item?.values_text));
    },
    canEditDomainParamName(item) {
        return !this.option?.startParamsOnly && this.supportsDomainConfig()
            && this.isDomainStartParam(item)
            && item.name !== 'DOMAIN_URL'
            && (this.form.ingress || []).findIndex(group => group.domainParam === item.name) > 0;
    },
    changeStartParamName(item, value) {
        if (!this.canEditDomainParamName(item)) {
            if (this.computedSpDisabled(item)) return;
            item.name = value;
            this.getStart();
            return;
        }
        const name = String(value || '').trim();
        if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) {
            this.$message.error('标识只能包含英文字母、数字和下划线，且不能以数字开头');
            return;
        }
        if (this.form.startParams.some(param => param !== item && param.name === name)
            || this.form.ingress.some(group => group.domainParam !== item.name && group.domainParam === name)) {
            this.$message.error('标识已存在，请使用其他标识');
            return;
        }
        for (const group of this.form.ingress) {
            if (group.domainParam === item.name) group.domainParam = name;
        }
        item.name = name;
        this.changeForm();
    },
    isBuiltInStartParam(item) {
        const name = String(item?.name || '').trim();
        if (this.form.type == 'tradition') return isTraditionBuiltInStartParamName(name);
        if (['system-image', 'cloud-desktop'].includes(this.form.type)) return isSystemImageBuiltInStartParamName(name);
        if (this.form.type == 'app-plugin') return isPluginTraditionStartParamName(name);
        return this.form.type == 'docker' && this.isDockerBuiltInStartParam(name);
    },
    isFixedStartParam(item) {
        return String(item.type || '').startsWith('resource-') || this.isBuiltInStartParam(item) || Boolean(this.json?.platform?.storage?.mode && item.mark === 'storage');
    },
    startParamSections() {
        const sections = [
            { key: 'domain', title: '域名配置', rows: [] },
            { key: 'storage', title: '存储配置', rows: [] },
            { key: 'basic', title: '基础配置', rows: [] },
            { key: 'custom', title: '自定义参数', rows: [] },
        ];
        for (const item of this.form.startParams || []) {
            if (String(item.type || '').startsWith('resource-')) continue;
            let section = 'custom';
            if (this.isDomainStartParam(item)) section = 'domain';
            else if (item.mark === 'storage' || (item.name === 'PVC_NAME' && this.isBuiltInStartParam(item))) section = 'storage';
            else if (item.mark || this.isBuiltInStartParam(item)) section = 'basic';
            sections.find(group => group.key === section).rows.push(item);
        }
        return sections.filter(section => section.rows.length || section.key === 'custom');
    },
    removeStartParam(item) {
        const index = this.form.startParams.indexOf(item);
        if (index < 0) return;
        this.form.startParams.splice(index, 1);
        this.getStart();
    },
    computedSpDisabled(item) {
        return this.isFixedStartParam(item)
            || ((this.disabledDomainStartParams || this.form.type == 'app-plugin') && this.isDomainStartParam(item))
            || (this.json?.platform?.volumeClaimTemplates?.length && item.mark === 'storage');
    },
    serializeStartParams() {
        this.syncApplicationBuiltInStartParams();
        const params = (this.form.startParams || []).filter(item => item?.mark !== 'environment-release'
            && !isDerivedDependencyReleaseStartParam(item));
        const startParams = params.filter(item => item.name).map(item => ({
            type: item.type || 'text',
            options: item.options || [],
            unit: item.unit || '',
            name: item.name,
            title: item.title,
            required: item.required,
            values_text: item.values_text,
            module_name: item.module_name,
            description: item.description || '',
            hidden: Boolean(item.hidden),
            lock: Boolean(item.lock),
        }));
        return this.form.type == 'app-plugin'
            ? withPluginTraditionStartParams(startParams, this.form.traditionName)
            : startParams;
    },
    serializeStartParamsOnly() {
        return (this.form.startParams || [])
            .filter(item => item?.name)
            .map(item => {
                const startParam = { ...item };
                delete startParam.mark;
                return {
                    ...startParam,
                    type: item.type || 'text',
                    description: item.description || '',
                    hidden: Boolean(item.hidden),
                };
            });
    },
    markStartParamsForEditor(params = []) {
        params.forEach((item, index) => {
            item.options = item.options || [];
            if (item.module_name == 'w7_mysql' || item.module_name == 'w7_mysql5') {
                item.mark = item.module_name == 'w7_mysql' ? 'mysql8' : 'mysql5';
                const next = params[index + 1];
                if (next?.name == 'MYSQL_DATABASE' && !next.module_name) next.mark = item.mark;
            }
            if (this.isDomainStartParam(item)) item.mark = 'domain';
            if (item.module_name == 'w7_redis') item.mark = 'redis';
            if (item.module_name == 'w7_mongodb') item.mark = 'mongodb6';
            if (['global.cluster.storageRWmode', 'global.cluster.storageSize', 'global.cluster.storageClassName'].includes(item.name)) {
                item.mark = 'storage';
            }
        });
        return params;
    },
    checkDomainStartParams(value) {
        this.form.domain = value;
        this.disabledDomainStartParams = Boolean(value);
    },
    openSpEdit() {
        this.spEdit.show = true;
        const values = this.form.startParams
            .filter(item => !this.isFixedStartParam(item))
            .map(item => `${item.name || ''}=${item.values_text || ''} #${item.title || ' '}:${item.description || ' '}:${item.required ? 1 : 0}:${item.module_name || ''}`);
        this.spEdit.values = values.join('\n');
    },
    submitSpEdit() {
        const fixedParams = this.form.startParams.filter(item => this.isFixedStartParam(item));
        const params = [];
        this.spEdit.values.split('\n').forEach(value => {
            const match = value.match(/^([^\s=#]+)\s*=\s*([^\s=#]+)\s*(#([^:：\s]*)\s*[:：]\s*([^:：\s]*)\s*[:：]\s*([^:：\s]*)\s*[:：]\s*([^:：\s]*))?$/);
            if (!match) return;
            const item = {
                name: match[1],
                values_text: match[2],
                title: match[4] || '',
                description: match[5] || '',
                required: match[6] == '1',
                module_name: match[7] || '',
                type: this.form.startParams.find(p => p.name === match[1])?.type || 'text',
                options: this.form.startParams.find(p => p.name === match[1])?.options || [],
                unit: this.form.startParams.find(p => p.name === match[1])?.unit || '',
            };
            if (!this.isFixedStartParam(item)) params.push(item);
        });
        this.form.startParams = [...fixedParams, ...params];
        this.markStartParamsForEditor(this.form.startParams).forEach(item => {
            if (item.mark == 'mysql8' || item.mark == 'mysql5') this.form[item.mark] = true;
            if (item.mark == 'redis') this.form.redis = true;
            if (item.mark == 'mongodb6') this.form.mongodb6 = true;
        });
        this.spEdit.show = false;
        this.getStart();
    },
    openSpDesc(item) {
        this.spDesc.show = true;
        this.spDesc.item = item;
        this.spDesc.value = item.description || '';
        this.spDesc.type = item.type || 'text';
        this.spDesc.unit = item.unit || '';
        this.spDesc.options = [...(item.options || [])];
        this.spDesc.values_text = item.values_text ?? '';
    },
    submitSpDesc() {
        if (this.spDesc.item) {
            const options = this.spDesc.options.map(v => v.trim());
            if (['select', 'multiselect'].includes(this.spDesc.type) && (!options.length || options.some(v => !v || (this.spDesc.type === 'multiselect' && v.includes(','))) || new Set(options).size !== options.length)) {
                this.$message.error('请配置不重复的非空选项，多选选项值不能包含逗号');
                return;
            }
            // Initialization can replace row objects while the dialog is open.
            const item = this.form.startParams.find(param => param === this.spDesc.item)
                || (this.spDesc.item.name && this.form.startParams.find(param => param.name === this.spDesc.item.name));
            if (!item) {
                this.$message.error('启动参数已变更，请重新打开高级设置');
                return;
            }
            item.values_text = this.spDesc.values_text ?? '';
            item.description = this.spDesc.value || '';
            item.type = this.spDesc.type;
            item.unit = this.spDesc.unit;
            item.options = ['select', 'multiselect'].includes(item.type) ? options : [];
            if (item.type === 'select' && !options.includes(item.values_text)) item.values_text = '';
            if (item.type === 'multiselect') item.values_text = (item.values_text || '').split(',').filter(v => options.includes(v)).join(',');
            this.getStart();
        }
        this.spDesc.show = false;
    },
    checkStartParams(check, mark, params) {
        if (this.initializingStartParamsOnly) return;
        if (check) {
            const exists = this.form.startParams.some(item => item.mark == mark);
            if (!exists) params.forEach(item => this.form.startParams.unshift(item));
        } else {
            this.form.startParams = this.form.startParams.filter(item => item.mark != mark);
        }
        this.getStart();
    },
    getStart() {
        this.json.platform.startParams = this.option?.startParamsOnly
            ? this.serializeStartParamsOnly()
            : this.serializeStartParams();
        this.setYaml();
    },
};
