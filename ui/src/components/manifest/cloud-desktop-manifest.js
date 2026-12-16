import {
    withSystemImageRuntime,
    withSystemImageStartParams,
    isSystemImageBuiltInStartParamName,
    systemImageRootfsVolumeName,
    systemImageValidationRules,
} from '@/components/manifest/system-image-manifest';

export function cloudDesktopFormDefaults() {
    return { cloudDesktopTemplate: '', cloudDesktopVersions: [] };
}

export function cloudDesktopValidationRules(component) {
    const rules = systemImageValidationRules(component);
    return {
        cloudDesktopTemplate: rules.systemImageTemplate,
        cloudDesktopVersions: rules.systemImageVersions,
    };
}

// Reuse the system-image runtime while retaining the desktop configuration
// entered through the container and volume editors.
export function withCloudDesktopRuntime(platform = {}, identifie = '', image = '') {
    const containers = (platform['container-v2'] || []).map(container => ({ ...container }));
    const mainIndex = containers.findIndex(container => !container.isInitContainer);
    const original = containers[mainIndex] || {};
    const result = withSystemImageRuntime(
        { ...platform, 'container-v2': mainIndex < 0 ? [] : [original] },
        identifie, image, original.command,
    );
    const main = result.platform['container-v2'][0];
    main.securityContext = {
        ...main.securityContext,
        appArmorProfile: main.securityContext?.appArmorProfile ?? { type: 'Unconfined' },
    };
    const mounts = (original.volumeMounts || []).filter(item => item.name !== 'system-rootfs');
    if (mounts.length) main.volumeMounts = mounts.map(item => ({ ...item }));
    if (mainIndex < 0) containers.push(main);
    else containers[mainIndex] = main;
    result.platform['container-v2'] = containers;
    result.platform.volumes.push(...(platform.volumes || [])
        .filter(item => item.name !== 'system-rootfs').map(item => ({ ...item })));
    return result;
}

export const cloudDesktopManifestMethods = {
    applyCloudDesktopManifest() {
        if (this.form.type !== 'cloud-desktop') return;
        this.form.cloudDesktopVersions = this.normalizeApplicationVersions(this.form.cloudDesktopVersions);
        this.form.startParams = this.cloudDesktopStartParams();
        this.ensureCloudDesktopContainer();
    },
    cloudDesktopStartParams() {
        return withSystemImageStartParams(this.form.startParams,
            this.normalizeApplicationVersions(this.form.cloudDesktopVersions));
    },
    syncCloudDesktopConfig() {
        if (this.form.type !== 'cloud-desktop') return;
        this.form.storage = false;
        this.applyCloudDesktopManifest();
        this.changeForm();
    },
    cleanupCloudDesktopType(previousType, nextType) {
        if (previousType === 'cloud-desktop' && nextType !== previousType) {
            this.form.startParams = (this.form.startParams || [])
                .filter(item => !isSystemImageBuiltInStartParamName(item?.name));
            delete this.json.platform.hostUsers;
            if (this.json.platform.runtimeClassName === 'sysbox-runc') delete this.json.platform.runtimeClassName;
            this.json.platform.volumes = (this.json.platform.volumes || [])
                .filter(item => item.name !== systemImageRootfsVolumeName);
            if (!this.json.platform.volumes.length) delete this.json.platform.volumes;
            delete this.json.platform['container-v2'];
            this.form.containers = [];
            this.form.cmd = [''];
        }
        if (nextType === 'cloud-desktop' && previousType !== nextType) {
            delete this.json.source;
            delete this.json.web;
            delete this.json.platform.ingress;
            delete this.json.platform.volumeClaimTemplates;
            delete this.json.platform.container;
            this.json.platform['container-v2'] = [];
            this.form.containers = [];
            this.form.cmd = [''];
            this.form.ingress = [];
            this.form.domain = false;
        }
    },
    initCloudDesktopManifest(platform = {}) {
        this.form.cloudDesktopVersions = this.normalizeApplicationVersions(platform.cloudDesktop?.imageVersions);
        const main = platform['container-v2']?.find(container => !container.isInitContainer);
        this.form.cloudDesktopTemplate = main?.image || '';
    },
    ensureCloudDesktopContainer() {
        const identifie = this.json.application?.identifie || `${this.form.author}-${this.form.identifie}`;
        const result = withCloudDesktopRuntime(this.json.platform, identifie, this.form.cloudDesktopTemplate);
        this.json.platform = result.platform;
        this.json.platform.cloudDesktop = {
            ...this.json.platform.cloudDesktop,
            rootfs: result.rootfs,
            imageVersions: this.normalizeApplicationVersions(this.form.cloudDesktopVersions),
        };
        this.form.containers = result.platform['container-v2'];
        this.containerPluginData.kind = 'Deployment';
        this.containerPluginData.runtimeClassName = 'sysbox-runc';
        delete this.json.source;
        this.applyIngressPlatform();
        this.syncIngressDomainStartParams();
    },
};

export const cloudDesktopManifestType = {
    type: 'cloud-desktop', label: '轻云桌面', category: '轻云桌面', fixedCategory: true, once: false,
    formDefaults: cloudDesktopFormDefaults, rules: cloudDesktopValidationRules, methods: cloudDesktopManifestMethods,
    runtimeKey: 'cloudDesktop',
    capabilities: { source: false, storage: true, builtinServices: false, systemLayer: true, resetRuntimeOnExit: true, resetAttachments: true, settings: true, sysbox: true },
    configuration: {
        title: '桌面镜像配置',
        fields: [
            { key: 'cloudDesktopTemplate', label: '镜像地址', required: true, placeholder: '例如 registry.example.com/desktop:{version}',
                description: '使用 {version} 作为安装时所选桌面版本的占位符。' },
            { key: 'cloudDesktopVersions', label: '桌面版本', kind: 'tags', required: true,
                description: '输入版本后按回车，安装时所选版本会替换镜像地址中的 {version}。' },
        ],
    },
    hooks: {
        init: (c, m) => c.initCloudDesktopManifest(m.platform),
        apply: c => c.applyCloudDesktopManifest(),
        configure: c => c.syncCloudDesktopConfig(),
        cleanup: (c, previous, next) => c.cleanupCloudDesktopType(previous, next),
        startParams: c => { c.form.startParams = c.cloudDesktopStartParams(); },
        initStartParams: c => { c.form.storage = false; c.ensureCloudDesktopContainer(); },
        submit: c => c.ensureCloudDesktopContainer(),
        containerConfigured: c => { c.initCloudDesktopManifest(c.json.platform); c.changeForm(); },
        isBuiltInParam: (c, name) => isSystemImageBuiltInStartParamName(name),
        validate: c => c.validateSysboxContainerName(),
        validateContainer: c => String(c.json.platform?.['container-v2']?.find(item => !item.isInitContainer)?.name || '').trim() ? '' : '轻云桌面主容器名称不能为空',
    },
};
