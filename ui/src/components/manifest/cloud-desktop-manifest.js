import {
    withSystemImageRuntime,
    withSystemImageStartParams,
    isSystemImageBuiltInStartParamName,
    systemImageAnnotationKeys,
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
export function withCloudDesktopRuntime(platform = {}, annotation = {}, identifie = '', image = '') {
    const containers = (platform['container-v2'] || []).map(container => ({ ...container }));
    const mainIndex = containers.findIndex(container => !container.isInitContainer);
    const original = containers[mainIndex] || {};
    const result = withSystemImageRuntime(
        { ...platform, 'container-v2': mainIndex < 0 ? [] : [original] },
        annotation, identifie, image, original.command,
    );
    const main = result.platform['container-v2'][0];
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
    applyCloudDesktopAnnotationForm(annotation = {}) {
        this.form.cloudDesktopVersions = this.normalizeApplicationVersions(
            annotation[systemImageAnnotationKeys.versions]);
    },
    filterCloudDesktopAnnotations(annotation = {}, sourceAnnotations = annotation) {
        const filtered = { ...annotation };
        delete filtered[systemImageAnnotationKeys.category];
        if (sourceAnnotations[systemImageAnnotationKeys.rootfs] !== undefined) {
            filtered[systemImageAnnotationKeys.rootfs] = sourceAnnotations[systemImageAnnotationKeys.rootfs];
        }
        filtered[systemImageAnnotationKeys.versions] = this.normalizeApplicationVersions(
            this.form.cloudDesktopVersions).join(',');
        return filtered;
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
        const main = platform['container-v2']?.find(container => !container.isInitContainer);
        this.form.cloudDesktopTemplate = main?.image || '';
    },
    ensureCloudDesktopContainer() {
        const identifie = this.json.application?.identifie || `${this.form.author}-${this.form.identifie}`;
        const result = withCloudDesktopRuntime(this.json.platform, this.json.application?.annotation || {},
            identifie, this.form.cloudDesktopTemplate);
        this.json.platform = result.platform;
        this.json.application.annotation = result.annotations;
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
    annotationKeys: [systemImageAnnotationKeys.versions, systemImageAnnotationKeys.rootfs],
    capabilities: { source: false, storage: true, builtinServices: false, systemLayer: true, resetRuntimeOnExit: true, resetAttachments: true, settings: true, sysbox: true },
    configuration: {
        title: '桌面镜像配置', noticeTitle: '轻云桌面说明',
        notice: '支持提供浏览器访问能力的桌面镜像，使用 Sysbox 保存系统可写层。请在应用配置中设置端口、环境变量及共享内存，在域名设置和前端配置中设置访问入口及菜单。留空启动命令时使用镜像自身 ENTRYPOINT/CMD。切换镜像版本使用独立系统层。',
        fields: [
            { key: 'cloudDesktopTemplate', label: '镜像地址', required: true, placeholder: '例如 registry.example.com/desktop:{version}',
                description: '使用 {version} 作为安装时所选桌面版本的占位符。' },
            { key: 'cloudDesktopVersions', label: '桌面版本', kind: 'tags', required: true,
                description: '输入版本后按回车，安装时所选版本会替换镜像地址中的 {version}。' },
        ],
    },
    hooks: {
        init: (c, m) => { c.applyCloudDesktopAnnotationForm(m.application?.annotation); c.initCloudDesktopManifest(m.platform); },
        settings: (c, annotation) => c.applyCloudDesktopAnnotationForm(annotation),
        annotations: (c, annotation) => c.filterCloudDesktopAnnotations(annotation),
        apply: c => c.applyCloudDesktopManifest(),
        configure: c => c.syncCloudDesktopConfig(),
        cleanup: (c, previous, next) => c.cleanupCloudDesktopType(previous, next),
        startParams: c => { c.form.startParams = c.cloudDesktopStartParams(); },
        initStartParams: c => { c.form.storage = false; c.ensureCloudDesktopContainer(); },
        submit: c => c.ensureCloudDesktopContainer(),
        containerConfigured: c => c.changeForm(),
        isBuiltInParam: (c, name) => isSystemImageBuiltInStartParamName(name),
        validate: c => c.validateSysboxContainerName(),
        validateContainer: c => String(c.json.platform?.['container-v2']?.find(item => !item.isInitContainer)?.name || '').trim() ? '' : '轻云桌面主容器名称不能为空',
    },
};
