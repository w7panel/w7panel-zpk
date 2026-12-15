import { normalizeArtifactAnnotations } from '@/utils/app-attributes';
import { confirm, messageSuccess } from '@/utils/ui-feedback';
import myAxios from '@/utils/index';

export const traditionToolDependency = Object.freeze({
    identifie: 'w7-traditiontool',
    name: 'w7-traditiontool',
    source: 'https://zpk.w7.cc',
});

export const traditionStorageVolumeName = 'site-storage';
export const traditionToolIdentifie = traditionToolDependency.identifie;
export const traditionSystemRebootRestoreAnnotation = 'w7.cc/system-reboot-restore';
export const traditionSysboxRootfsAnnotation = 'sysbox/rootfs-rw-layer';
export const traditionSysboxRuntimeClassName = 'sysbox-runc-lite';

const traditionGatewayStartParamName = 'gatewayEnabled';
const traditionPluginPolicyStartParamName = 'TRADITION_PLUGIN_POLICY';
const traditionPluginDefaultPriority = 0;

function normalizeIdentifie(value) {
    return String(value || '').trim().toLowerCase().replaceAll('_', '-');
}

function normalizeTraditionPluginPriority(value) {
    const priority = Number(value);
    if (!Number.isFinite(priority)) return traditionPluginDefaultPriority;
    return Math.min(1000, Math.max(0, Math.trunc(priority)));
}

function encodeBase64Utf8(value) {
    const bytes = new window.TextEncoder().encode(value);
    const binary = Array.from(bytes, byte => String.fromCharCode(byte)).join('');
    return window.btoa(binary);
}

export function normalizeTraditionPlugins(plugins = []) {
    const normalized = [];
    const seen = new Set();
    (plugins || []).forEach(plugin => {
        const identifie = String(plugin?.identifie || plugin?.identify || '').trim();
        const key = normalizeIdentifie(identifie);
        if (!key || seen.has(key)) return;
        seen.add(key);
        normalized.push({
            identifie: key,
            name: String(plugin?.name || identifie).trim(),
            goodsId: Number(plugin?.goodsId || plugin?.goods_id || 0),
            priority: normalizeTraditionPluginPriority(plugin?.priority),
        });
    });
    return normalized;
}

function traditionPluginPolicyValue(plugins = []) {
    const policy = JSON.stringify({
        platform: {
            tradition: {
                plugins: normalizeTraditionPlugins(plugins).map(plugin => ({
                    identifie: plugin.identifie,
                    priority: plugin.priority,
                })),
            },
        },
    });
    return encodeBase64Utf8(policy);
}

function marketPluginDependsOnTradition(plugin, traditionIdentifie) {
    const target = normalizeIdentifie(traditionIdentifie);
    return Boolean(target) && (plugin?.dependencies || []).some(dependency => (
        normalizeIdentifie(dependency?.identifie || dependency?.identify) == target
    ));
}

const traditionBuiltInStartParamNames = Object.freeze([
    'IMAGE_VERSION',
    traditionGatewayStartParamName,
    traditionPluginPolicyStartParamName,
    'PVC_NAME',
    'global.cluster.storageRWmode',
    'global.cluster.storageSize',
    'global.cluster.storageClassName',
]);

export function isTraditionBuiltInStartParamName(name) {
    const normalizedName = String(name || '').trim().toUpperCase();
    return traditionBuiltInStartParamNames
        .some(item => item.toUpperCase() === normalizedName);
}

export function withTraditionStartParams(
    startParams = [],
    versions = [],
    gatewayEnabled = false,
    plugins = [],
) {
    const customParams = (startParams || [])
        .filter(item => !isTraditionBuiltInStartParamName(item?.name));
    return [
        { mark: 'tradition', name: 'IMAGE_VERSION', title: '传统应用版本', required: true, options: [...(versions || [])], values_text: versions?.[0] || '', module_name: '', description: '选择要安装的传统应用版本', type: 'select' },
        { mark: 'tradition-gateway', name: traditionGatewayStartParamName, title: '开启网关服务', required: true, values_text: String(Boolean(gatewayEnabled)), module_name: '', description: '启用传统应用网关服务', type: 'text', hidden: true },
        { mark: 'tradition-plugin-policy', name: traditionPluginPolicyStartParamName, title: '插件文件优先级配置', required: true, values_text: traditionPluginPolicyValue(plugins), module_name: '', description: '供应用插件安装工具读取的 Base64 策略', type: 'text', hidden: true },
        { name: 'PVC_NAME', title: '存储', required: true, values_text: '%PVC_NAME%', module_name: '', description: '安装时选择的站点存储空间，代码按应用 Release 名称分开保存', type: 'text', hidden: false },
        ...customParams,
    ];
}

export function isTraditionAppDependency(record) {
    return record?.identifie == traditionToolDependency.identifie;
}

export function removeTraditionAppCodeStorage(json) {
    const platform = json?.platform;
    if (!platform) return;
    platform.volumes = (platform.volumes || [])
        .filter(item => item?.name != traditionStorageVolumeName);
    (platform['container-v2'] || []).forEach(container => {
        container.volumeMounts = (container.volumeMounts || [])
            .filter(item => item?.name != traditionStorageVolumeName);
    });
}

export function traditionAppRootfsAnnotation(
    applicationIdentifie = '',
    containerName = '',
) {
    const identifie = String(applicationIdentifie || '').trim()
        .replace(/[^A-Za-z0-9._-]+/g, '-')
        .replace(/^-+|-+$/g, '');
    const name = String(containerName || '').trim().replaceAll('_', '-');
    if (!identifie || !name) return '';
    const version = '${IMAGE_VERSION}';
    const releaseName = '${RELEASE_NAME}';
    return JSON.stringify([{
        name,
        volumeName: traditionStorageVolumeName,
        path: `www/${releaseName}/server/system/${version}`,
        persistentSpecialMounts: true,
    }]);
}

export function withTraditionAppSysbox(
    platform = {},
    sourceAnnotations = {},
    applicationIdentifie = '',
) {
    const nextPlatform = { ...(platform || {}) };
    const annotations = { ...(sourceAnnotations || {}) };
    delete annotations[traditionSystemRebootRestoreAnnotation];
    delete annotations[traditionSysboxRootfsAnnotation];
    delete nextPlatform.hostUsers;
    nextPlatform.runtimeClassName = traditionSysboxRuntimeClassName;
    const containers = nextPlatform['container-v2'] || [];
    const container = containers[0];
    const rootfs = traditionAppRootfsAnnotation(applicationIdentifie, container?.name);
    if (rootfs) {
        annotations[traditionSysboxRootfsAnnotation] = rootfs;
    }
    return { platform: nextPlatform, annotations };
}

export function withTraditionAppStorage(platform = {}) {
    const nextPlatform = { ...(platform || {}) };
    const containers = Array.isArray(nextPlatform['container-v2'])
        ? nextPlatform['container-v2'].map(container => ({
            ...container,
            volumeMounts: [...(container?.volumeMounts || [])],
        }))
        : [];
    const volumes = (nextPlatform.volumes || [])
        .filter(item => item?.name !== traditionStorageVolumeName);
    volumes.push({
        name: traditionStorageVolumeName,
        persistentVolumeClaim: { claimName: '' },
    });
    nextPlatform.volumes = volumes;

    const container = containers[0];
    if (container) {
        container.volumeMounts = container.volumeMounts
            .filter(item => item?.name !== traditionStorageVolumeName);
        container.volumeMounts.push({
            name: traditionStorageVolumeName,
            mountPath: '/www/wwwroot',
            subPath: 'www/{{ .Release.Name }}/wwwroot',
        });
    }
    nextPlatform['container-v2'] = containers;
    return nextPlatform;
}

function firstPort(value) {
    if (value === undefined || value === null || value === '') return 0;
    if (typeof value === 'number' || typeof value === 'string') {
        const port = Number(value);
        return Number.isFinite(port) && port > 0 ? port : 0;
    }
    if (Array.isArray(value)) {
        for (const item of value) {
            const port = firstPort(item);
            if (port) return port;
        }
        return 0;
    }
    if (typeof value !== 'object') return 0;
    for (const candidate of [
        value.containerPort,
        value.port,
        value.targetPort,
        value.servicePort,
    ]) {
        const port = firstPort(candidate);
        if (port) return port;
    }
    return firstPort(value.ports);
}

export function traditionAppDefaultContainerPort(source = {}, fallback = 80) {
    const value = source?.platform || source || {};
    const port = firstPort(value['container-v2']?.[0]);
    if (port) return port;
    const legacyPort = firstPort(value.container) || firstPort(value.port);
    return legacyPort || fallback;
}

export function withTraditionAppIngress(
    platform = {},
    applicationIdentifie = '',
    nginxGateway = false,
    forceBackend = true,
) {
    const nextPlatform = { ...(platform || {}) };
    const containerPort = traditionAppDefaultContainerPort(nextPlatform);
    const defaultBackend = nginxGateway
        ? { name: traditionToolIdentifie, port: 80, match: 'Prefix' }
        : { name: applicationIdentifie, port: containerPort, match: 'Prefix' };
    nextPlatform.ingress = (platform?.ingress || []).map(item => ({
        ...item,
        routes: (item?.routes || []).map(route => ({
            ...route,
            backend: { ...(route?.backend || {}) },
        })),
    }));
    if (!nextPlatform.ingress.length) {
        nextPlatform.ingress = [{ name: '/', routes: [{ path: '/', backend: { ...defaultBackend } }] }];
        return nextPlatform;
    }

    nextPlatform.ingress.forEach(item => {
        if (!item.routes.length) {
            item.routes.push({ path: '/', backend: { ...defaultBackend } });
        }
        item.routes.forEach(route => {
            const backend = route.backend;
            if (!forceBackend && backend.name) return;
            if (nginxGateway) {
                backend.name = traditionToolIdentifie;
                backend.port = 80;
                backend.match = backend.match || 'Prefix';
                return;
            }
            backend.name = applicationIdentifie;
            backend.port = containerPort;
            backend.match = backend.match || 'Prefix';
        });
    });
    return nextPlatform;
}

export const traditionAnnotationKeys = Object.freeze({
    imageLanguage: 'w7panel.com/image_language',
    imageTemplate: 'w7panel.com/image_template',
    imageVersion: 'w7panel.com/image_version',
    nginxVhostTemplate: 'w7panel.com/nginx_vhost_template',
    nginxGateway: 'w7panel.com/nginx-gateway',
    systemRebootRestore: traditionSystemRebootRestoreAnnotation,
});

const traditionLanguagePresets = Object.freeze([
    { label: 'PHP', value: 'php' },
    { label: 'Java', value: 'java' },
    { label: 'Node.js', value: 'nodejs' },
    { label: 'Python', value: 'python' },
    { label: 'Go', value: 'go' },
    { label: '.NET', value: 'dotnet' },
    { label: 'Ruby', value: 'ruby' },
    { label: 'Rust', value: 'rust' },
]);

export const nginxTemplatePlaceholders = Object.freeze([
    '{SERVER_NAME}',
    '{LOG_DIR}',
    '{ROOT_DIR}',
    '{K8S_DOMAIN}',
    '{UPSTREAM_APP_NAME}',
]);

export const nginxTemplateExample = String.raw`server {
    listen 80 default_server;
    server_name {SERVER_NAME};

    root {ROOT_DIR};
    index index.php index.html index.htm;

    access_log /dev/stdout;
    error_log /dev/stderr;

    # 静态文件处理
    location ~* \.(js|css|png|jpg|jpeg|gif|ico|svg|woff|woff2)$ {
        expires 1y;
        add_header Cache-Control "public, immutable";
        try_files $uri =404;
    }

    # 隐藏文件保护
    location ~ /\. {
        deny all;
        access_log off;
        log_not_found off;
    }

    # PHP 代理配置
    location ~ ^/(.+\.php)(/.*)?$ {
        # 使用 FastCGI 连接到 PHP-FPM
        fastcgi_pass {K8S_DOMAIN}:9000;

        set $real_scheme $http_x_forwarded_proto;
        if ($real_scheme = "") {
            set $real_scheme $scheme;
        }

        # 关键 FastCGI 参数
        include fastcgi_params;
        fastcgi_split_path_info ^(.+\.php)(/.+)$;
        fastcgi_param DOCUMENT_ROOT /www/wwwroot;
        fastcgi_param SCRIPT_FILENAME /www/wwwroot$fastcgi_script_name;
        fastcgi_param SCRIPT_NAME $fastcgi_script_name;
        fastcgi_param PATH_INFO $fastcgi_path_info;
        fastcgi_param PATH_TRANSLATED /www/wwwroot$fastcgi_path_info;
        fastcgi_param PHP_ADMIN_VALUE "open_basedir=/www/wwwroot:/home/:/tmp/:/usr/tmp/:/proc/";
        fastcgi_index index.php;

        # 必要的请求头
        fastcgi_param HTTP_X_REAL_IP $remote_addr;
        fastcgi_param HTTP_X_FORWARDED_FOR $proxy_add_x_forwarded_for;
        fastcgi_param HTTP_X_FORWARDED_PROTO $real_scheme;
        fastcgi_param REQUEST_SCHEME $real_scheme;
        fastcgi_param HTTPS $real_scheme;

        # FastCGI 超时设置
        fastcgi_connect_timeout 30s;
        fastcgi_send_timeout 60s;
        fastcgi_read_timeout 60s;
    }

    # 主路由配置（支持前端控制器）
    location / {
        try_files $uri $uri/ /index.php?$query_string;
    }
}`;

export function traditionFormDefaults() {
    return {
        traditionImageLanguage: '',
        traditionImageTemplate: '',
        traditionImageVersion: [],
        traditionNginxGateway: false,
        traditionNginxVhostTemplate: '',
        traditionPlugins: [],
    };
}

export function traditionManifestState() {
    return {
        nginxTemplatePlaceholders,
        nginxTemplateExample,
        nginxTemplateExampleVisible: false,
        traditionNginxVhostTemplateBackup: '',
        traditionPluginList: [],
        traditionPluginListLoading: false,
        traditionPluginListError: '',
        traditionPluginKeyword: '',
    };
}

export function traditionValidationRules(component) {
    return {
        traditionImageLanguage: [{
            required: true,
            message: '请选择应用语言',
            trigger: 'change',
        }],
        traditionImageTemplate: [{
            required: true,
            message: '请输入镜像地址',
            trigger: 'blur',
            validator: (value, callback) => component.validateTraditionImageTemplate(value, callback),
        }],
        traditionImageVersion: [{
            required: true,
            message: '请输入传统应用版本',
            trigger: 'change',
            validator: (value, callback) => component.validateTraditionImageVersions(value, callback),
        }],
        traditionNginxVhostTemplate: [{
            required: false,
            message: '请输入 NGINX 模板',
            trigger: 'blur',
            validator: (value, callback) => {
                callback(!component.form.traditionNginxGateway || String(value || '').trim()
                    ? undefined
                    : '请输入 NGINX 模板');
            },
        }],
    };
}

export const traditionManifestComputed = {
    traditionLanguageOptions() {
        const currentLanguage = String(this.form.traditionImageLanguage || '').trim();
        if (currentLanguage && !traditionLanguagePresets.some(option => option.value == currentLanguage)) {
            return [
                { label: `${currentLanguage}（已有值）`, value: currentLanguage },
                ...traditionLanguagePresets,
            ];
        }
        return traditionLanguagePresets;
    },
    traditionIcon() {
        return icon => {
            if (!icon) return '';
            return /^https?:\/\//i.test(icon)
                ? icon
                : `https://img.w7.cc${icon.startsWith('/') ? '' : '/'}${icon}`;
        };
    },
    traditionPluginSelectValues() {
        return (this.form.traditionPlugins || []).map(plugin => plugin.identifie);
    },
    traditionPluginOptions() {
        const options = [...(this.traditionPluginList || [])];
        const existing = new Set(options.map(plugin => normalizeIdentifie(plugin.identifie)));
        (this.form.traditionPlugins || []).forEach(plugin => {
            if (!existing.has(normalizeIdentifie(plugin.identifie))) {
                options.push({ ...plugin, unavailable: true });
            }
        });
        return options;
    },
};

export const traditionManifestMethods = {
    applyTraditionManifest() {
        if (this.form.type != 'tradition') return;
        this.form.traditionImageVersion = this.normalizeApplicationVersions(this.form.traditionImageVersion);
        this.form.startParams = this.traditionStartParams();
        this.ensureTraditionContainerDefaults();
        this.applyTraditionRebootRestoreConfig();
        this.syncTraditionIngress();
        this.applyTraditionPlugins();
    },
    initTraditionManifest(platform = {}) {
        this.form.traditionPlugins = normalizeTraditionPlugins(platform?.tradition?.plugins || []);
    },
    applyTraditionPlugins() {
        if (this.form.type != 'tradition') return;
        this.json.platform = this.json.platform || {};
        const plugins = normalizeTraditionPlugins(this.form.traditionPlugins);
        this.form.traditionPlugins = plugins;
        if (!plugins.length) {
            if (this.json.platform.tradition) {
                delete this.json.platform.tradition.plugins;
                if (!Object.keys(this.json.platform.tradition).length) {
                    delete this.json.platform.tradition;
                }
            }
            return;
        }
        this.json.platform.tradition = {
            ...(this.json.platform.tradition || {}),
            plugins,
        };
    },
    changeTraditionPlugins(identifies = []) {
        const current = new Map((this.form.traditionPlugins || [])
            .map(plugin => [normalizeIdentifie(plugin.identifie), plugin]));
        const options = new Map((this.traditionPluginOptions || [])
            .map(plugin => [normalizeIdentifie(plugin.identifie), plugin]));
        this.form.traditionPlugins = (identifies || []).map(identifie => {
            const key = normalizeIdentifie(identifie);
            const source = current.get(key) || options.get(key) || { identifie };
            return normalizeTraditionPlugins([source])[0];
        }).filter(Boolean);
        this.changeForm();
    },
    traditionPluginDisplayName(identifie) {
        const plugin = (this.traditionPluginOptions || [])
            .find(item => normalizeIdentifie(item.identifie) == normalizeIdentifie(identifie));
        return plugin?.name || identifie;
    },
    getTraditionPluginList() {
        if (this.form.type != 'tradition') {
            this._traditionPluginRequestId = (this._traditionPluginRequestId || 0) + 1;
            this.traditionPluginList = [];
            this.traditionPluginListError = '';
            return Promise.resolve();
        }
        const traditionIdentifie = this.json?.application?.identifie
            || ((this.form.author && this.form.identifie)
                ? `${this.form.author}-${this.form.identifie}`
                : this.identifie || '');
        if (!traditionIdentifie) {
            this.traditionPluginList = [];
            return Promise.resolve();
        }
        const requestId = (this._traditionPluginRequestId || 0) + 1;
        this._traditionPluginRequestId = requestId;
        this.traditionPluginListLoading = true;
        this.traditionPluginListError = '';
        return myAxios.post('https://api.zm.w7.com/zpk-market/formula/list', {
            status: [2, 99],
            page: 1,
            limit: 999,
            tag: '应用插件',
            keyword: String(this.traditionPluginKeyword || '').trim(),
        }, { dontalert: true }).then(res => {
            if (requestId != this._traditionPluginRequestId) return;
            this.traditionPluginList = (res.data?.data?.list || [])
                .filter(plugin => marketPluginDependsOnTradition(plugin, traditionIdentifie))
                .map(plugin => ({
                    ...plugin,
                    identifie: String(plugin.identifie || plugin.identify || '').trim(),
                    name: String(plugin.name || plugin.title
                        || plugin.identifie || plugin.identify || '').trim(),
                    goodsId: Number(plugin.goods_id || plugin.goodsId || plugin.id || 0),
                }))
                .filter(plugin => plugin.identifie);
        }).catch(() => {
            if (requestId != this._traditionPluginRequestId) return;
            this.traditionPluginList = [];
            this.traditionPluginListError = '插件列表获取失败，请稍后重试';
        }).finally(() => {
            if (requestId != this._traditionPluginRequestId) return;
            this.traditionPluginListLoading = false;
        });
    },
    searchTraditionPluginList(keyword = '') {
        this.traditionPluginKeyword = String(keyword || '');
        clearTimeout(this._traditionPluginSearchTimer);
        this._traditionPluginSearchTimer = setTimeout(() => {
            this._traditionPluginSearchTimer = null;
            this.getTraditionPluginList();
        }, 300);
    },
    cleanupTraditionPluginSearch() {
        clearTimeout(this._traditionPluginSearchTimer);
        this._traditionPluginSearchTimer = null;
        this._traditionPluginRequestId = (this._traditionPluginRequestId || 0) + 1;
    },
    filterTraditionAnnotations(annotation = {}, type = this.form.type) {
        const filtered = normalizeArtifactAnnotations(annotation);
        if (type != 'tradition') {
            Object.values(traditionAnnotationKeys).forEach(key => delete filtered[key]);
        }
        if (type == 'tradition') Object.assign(filtered, this.getTraditionAnnotations());
        return filtered;
    },
    cleanupTraditionType(previousType, nextType) {
        if (previousType != 'tradition' || nextType == 'tradition') return;
        this.form.startParams = (this.form.startParams || [])
            .filter(item => !isTraditionBuiltInStartParamName(item?.name));
        removeTraditionAppCodeStorage(this.json);
        this.form.dependsIn = (this.form.dependsIn || [])
            .filter(item => !isTraditionAppDependency(item));
        this.form.depends = (this.form.depends || [])
            .filter(item => !isTraditionAppDependency(item));
        this.form.traditionPlugins = [];
        if (this.json.platform) delete this.json.platform.tradition;
    },
    useNginxTemplateExample() {
        const applyExample = () => {
            this.form.traditionNginxVhostTemplate = this.nginxTemplateExample;
            this.nginxTemplateExampleVisible = false;
            messageSuccess('已填入 NGINX 模板示例');
        };
        const currentTemplate = String(this.form.traditionNginxVhostTemplate || '').trim();
        if (!currentTemplate || currentTemplate == this.nginxTemplateExample.trim()) {
            applyExample();
            return;
        }
        confirm({
            title: '使用 NGINX 模板示例',
            content: '当前模板内容将被示例覆盖，是否继续？',
            confirmButtonText: '覆盖并使用',
            cancelButtonText: '取消',
            onOk: applyExample,
        });
    },
    toggleTraditionNginxGateway(value) {
        if (this.form.type != 'tradition' || this.option?.pureManifest) return;
        const enabled = Boolean(value);
        const apply = () => {
            if (enabled) {
                this.form.traditionNginxVhostTemplate = this.traditionNginxVhostTemplateBackup
                    || this.form.traditionNginxVhostTemplate;
                this.traditionNginxVhostTemplateBackup = '';
            } else {
                this.traditionNginxVhostTemplateBackup = this.form.traditionNginxVhostTemplate;
                this.form.traditionNginxVhostTemplate = '';
            }
            this.form.traditionNginxGateway = enabled;
            this.syncTraditionGatewayStartParam();
            this.syncTraditionIngress(true);
            this.changeForm();
        };
        if (enabled) {
            apply();
            return;
        }
        this.form.traditionNginxGateway = true;
        confirm({
            title: '关闭网关服务',
            content: '提交配置后将停止使用网关服务，是否继续？',
            confirmButtonText: '关闭',
            cancelButtonText: '取消',
            onOk: apply,
        });
    },
    validateTraditionImageTemplate(value, callback) {
        const template = String(value || '').trim();
        if (!template) { callback('请输入镜像地址'); return; }
        if (/\s/.test(template)) { callback('镜像地址不能包含空格或换行'); return; }
        if (!template.includes('{version}')) { callback('镜像地址必须包含 {version} 占位符'); return; }
        const unsupported = [...new Set(template.match(/\{[^{}]+\}/g) || [])]
            .filter(placeholder => placeholder != '{version}');
        callback(unsupported.length
            ? '镜像地址包含不支持的占位符：' + unsupported.join('、')
            : undefined);
    },
    validateTraditionImageVersions(value, callback) {
        const versions = this.normalizeApplicationVersions(value);
        if (!versions.length) { callback('请输入至少一个传统应用版本'); return; }
        const invalid = [...new Set(versions
            .filter(version => !/^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$/.test(version)))];
        let invalidText = invalid.slice(0, 3).join('、');
        if (invalid.length > 3) invalidText += ' 等';
        callback(invalid.length ? '以下语言版本格式不正确：' + invalidText : undefined);
    },
    traditionStartParams() {
        return withTraditionStartParams(
            this.form.startParams,
            this.normalizeApplicationVersions(this.form.traditionImageVersion),
            this.form.traditionNginxGateway,
            this.form.traditionPlugins,
        );
    },
    syncTraditionGatewayStartParam() {
        if (this.form.type != 'tradition') return;
        this.form.startParams = this.traditionStartParams();
        this.json.platform = this.json.platform || {};
        this.json.platform.startParams = this.serializeStartParams();
        this.json.application = this.json.application || {};
        this.json.application.annotation = this.json.application.annotation || {};
        this.json.application.annotation[traditionAnnotationKeys.nginxGateway] = String(
            Boolean(this.form.traditionNginxGateway),
        );
    },
    syncTraditionVersionConfig() {
        if (this.form.type != 'tradition') return;
        this.form.traditionImageVersion = this.normalizeApplicationVersions(this.form.traditionImageVersion);
        this.form.startParams = this.traditionStartParams();
        this.changeForm();
    },
    ensureTraditionContainerDefaults(forceImage = false) {
        if (this.form.type != 'tradition') return;
        this.json.platform = this.json.platform || {};
        delete this.json.platform.container;
        const containers = Array.isArray(this.json.platform['container-v2'])
            ? this.json.platform['container-v2']
            : [];
        let mainContainer = containers[0];
        if (!mainContainer) {
            mainContainer = {
                name: (this.form.author && this.form.identifie)
                    ? `${this.form.author}-${this.form.identifie}`
                    : (this.json?.application?.identifie || 'tradition'),
                image: '',
                imagePullPolicy: 'IfNotPresent',
            };
            containers.unshift(mainContainer);
        }
        const imageTemplate = String(this.form.traditionImageTemplate || '').trim();
        if (forceImage || !String(mainContainer.image || '').trim()) {
            mainContainer.image = imageTemplate;
        }
        if (!mainContainer.imagePullPolicy) mainContainer.imagePullPolicy = 'IfNotPresent';
        this.json.platform['container-v2'] = containers;
        this.form.containers = containers;
        this.json.platform.workload = this.json.platform.workload || {};
        if (!this.json.platform.workload.type) this.json.platform.workload.type = 'Deployment';
        if (!this.containerPluginData.kind) this.containerPluginData.kind = 'Deployment';
        this.fillDefaultShellContainer();
        this.json.platform = withTraditionAppStorage(this.json.platform);
    },
    syncTraditionRuntimeConfig() {
        if (this.form.type != 'tradition') return;
        this.ensureTraditionContainerDefaults(true);
        this.applyTraditionRebootRestoreConfig();
        this.syncSysboxDependency();
        this.changeForm();
    },
    applyTraditionRebootRestoreConfig() {
        if (this.form.type != 'tradition' || !this.json?.platform) return;
        const result = withTraditionAppSysbox(
            this.json.platform,
            this.json.application?.annotation || {},
            this.json.application?.identifie || this.form.identifie,
        );
        this.json.platform = result.platform;
        this.json.application = this.json.application || {};
        this.json.application.annotation = result.annotations;
    },
    syncTraditionIngress(forceBackend = false) {
        if (this.form.type != 'tradition' || !this.json?.platform) {
            return this.json?.platform?.ingress || [];
        }
        const applicationIdentifie = this.json?.application?.identifie
            || ((this.form.author && this.form.identifie)
                ? `${this.form.author}-${this.form.identifie}`
                : this.identifie || '');
        this.json.platform = withTraditionAppIngress(
            { ...this.json.platform, ingress: this.form.ingress || [] },
            applicationIdentifie,
            Boolean(this.form.traditionNginxGateway),
            forceBackend,
        );
        const ingress = JSON.parse(JSON.stringify(this.json.platform.ingress || []));
        if (JSON.stringify(this.form.ingress || []) != JSON.stringify(ingress)) {
            this.form.ingress = ingress;
        }
        this.applyIngressPlatform();
        return this.json.platform.ingress;
    },
    applyTraditionAnnotationForm(annotation = {}) {
        annotation = normalizeArtifactAnnotations(annotation);
        this.traditionNginxVhostTemplateBackup = '';
        const hasGatewayAnnotation = Object.prototype.hasOwnProperty.call(
            annotation || {}, traditionAnnotationKeys.nginxGateway,
        );
        if (hasGatewayAnnotation) {
            const value = annotation[traditionAnnotationKeys.nginxGateway];
            this.form.traditionNginxGateway = value === true || String(value).toLowerCase() == 'true';
        }
        this.form.traditionImageLanguage = String(annotation[traditionAnnotationKeys.imageLanguage] || '');
        this.form.traditionImageTemplate = String(annotation[traditionAnnotationKeys.imageTemplate] || '');
        this.form.traditionImageVersion = this.normalizeApplicationVersions(annotation[traditionAnnotationKeys.imageVersion]);
        this.form.traditionNginxVhostTemplate = String(annotation[traditionAnnotationKeys.nginxVhostTemplate] || '');
        if (this.form.type == 'tradition') {
            this.ensureTraditionContainerDefaults();
            this.form.startParams = this.traditionStartParams();
            this.applyTraditionRebootRestoreConfig();
        }
    },
    getTraditionAnnotations() {
        const versions = this.normalizeApplicationVersions(this.form.traditionImageVersion);
        this.form.traditionImageVersion = versions;
        return {
            [traditionAnnotationKeys.imageLanguage]: String(this.form.traditionImageLanguage || '').trim(),
            [traditionAnnotationKeys.imageTemplate]: String(this.form.traditionImageTemplate || '').trim(),
            [traditionAnnotationKeys.imageVersion]: versions.join(','),
            [traditionAnnotationKeys.nginxVhostTemplate]: this.form.traditionNginxGateway
                ? String(this.form.traditionNginxVhostTemplate || '')
                : '',
            [traditionAnnotationKeys.nginxGateway]: String(Boolean(this.form.traditionNginxGateway)),
        };
    },
    syncTraditionDependency() {
        if (this.form.type != 'tradition') return;
        const existing = [...(this.form.dependsIn || []), ...(this.form.depends || [])]
            .find(item => isTraditionAppDependency(item));
        const dependency = {
            ...(existing || {}),
            identifie: traditionToolDependency.identifie,
            name: traditionToolDependency.name,
            subidentifie: '',
            subname: '',
            required: true,
            type: 'in',
            from: traditionToolDependency.source,
        };
        this.form.depends = (this.form.depends || []).filter(item => !isTraditionAppDependency(item));
        this.form.dependsIn = (this.form.dependsIn || []).filter(item => !isTraditionAppDependency(item));
        this.form.dependsIn.push(dependency);
    },
};

export const traditionManifestType = {
    type: 'tradition', label: '传统应用', category: '传统应用', once: false,
    formDefaults: traditionFormDefaults, rules: traditionValidationRules, methods: traditionManifestMethods,
    sharedFormFields: ['traditionImageTemplate'],
    state: traditionManifestState, computed: traditionManifestComputed,
    annotationKeys: [...Object.values(traditionAnnotationKeys), traditionSysboxRootfsAnnotation],
    capabilities: { storage: true, settings: true, systemLayer: true },
    hooks: {
        init: (c, m) => { c.initTraditionManifest(m.platform); c.applyTraditionAnnotationForm(m.application?.annotation); },
        settings: (c, annotation) => c.applyTraditionAnnotationForm(annotation),
        annotations: (c, annotation) => ({ ...annotation, ...c.getTraditionAnnotations() }),
        apply: c => c.applyTraditionManifest(),
        cleanup: (c, previous, next) => c.cleanupTraditionType(previous, next),
        startParams: c => { c.form.startParams = c.traditionStartParams(); },
        initStartParams: c => { c.ensureTraditionContainerDefaults(); c.syncTraditionIngress(); },
        submit: c => { c.form.startParams = c.traditionStartParams(); c.ensureTraditionContainerDefaults(); c.applyPlatformShells(); c.syncTraditionIngress(); },
        enter: c => c.getTraditionPluginList(),
        ready: c => c.getTraditionPluginList(),
        dispose: c => c.cleanupTraditionPluginSearch(),
        sourceChanged: c => { c.form.startParams = c.traditionStartParams(); c.ensureTraditionContainerDefaults(); c.json.platform.startParams = c.serializeStartParams(); },
        isBuiltInParam: (c, name) => isTraditionBuiltInStartParamName(name),
        requiresSysbox: c => Boolean(c.json.application?.annotation?.[traditionSysboxRootfsAnnotation]),
        validate: c => c.validateSysboxContainerName(),
        validateContainer: c => String(c.json.platform?.['container-v2']?.find(item => !item.isInitContainer)?.name || '').trim() ? '' : '传统应用主容器名称不能为空',
    },
};
