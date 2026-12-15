import { normalizeArtifactAnnotations } from '@/utils/app-attributes';
// No type imports here: the registry can also be constructed with isolated types in tests.
export function createManifestTypeRegistry(definitions = []) {
    const entries = new Map();
    const defaults = {
        source: true, frontend: true, domain: true, storage: false, codePackage: true,
        applicationConfig: true, startParams: true, resources: true,
        shells: true, builtinServices: true, registerSite: true,
    };
    const unknown = { capabilities: defaults, hooks: {}, methods: {} };
    const registry = {
        register(definition) {
            if (!definition?.type || !definition.label) throw new Error('应用类型必须声明 type 和 label');
            if (entries.has(definition.type)) throw new Error(`应用类型重复注册：${definition.type}`);
            const entry = { ...definition,
                capabilities: { ...defaults, ...definition.capabilities },
                hooks: { ...definition.hooks }, methods: { ...definition.methods },
            };
            for (const existing of entries.values()) {
                if (entry.formDefaults !== existing.formDefaults) {
                    const previousFields = existing.formDefaults?.() || {};
                    for (const name of Object.keys(entry.formDefaults?.() || {})) {
                        if (Object.prototype.hasOwnProperty.call(previousFields, name)
                            && !(entry.sharedFormFields?.includes(name) && existing.sharedFormFields?.includes(name))) {
                            throw new Error(`应用类型 ${entry.type} 的表单字段 ${name} 与 ${existing.type} 冲突`);
                        }
                    }
                }
                for (const section of ['methods', 'computed', 'watch']) {
                    for (const [name, value] of Object.entries(entry[section] || {})) {
                        if (existing[section]?.[name] && existing[section][name] !== value) {
                            throw new Error(`应用类型 ${entry.type} 的 ${section}.${name} 与 ${existing.type} 冲突`);
                        }
                    }
                }
            }
            entries.set(entry.type, entry);
            return entry;
        },
        get(type) { return entries.get(type) || unknown; },
        list() { return [...entries.values()]; },
        invoke(type, hook, component, ...args) {
            return registry.get(type).hooks[hook]?.(component, ...args);
        },
        collect(section, ...args) {
            return Object.assign({}, ...registry.list().map(entry => {
                const value = entry[section];
                return typeof value === 'function' ? value(...args) : value || {};
            }));
        },
        filterAnnotations(type, component, source = {}) {
            const selected = registry.get(type);
            const keys = new Set(selected.annotationKeys || []);
            const prefixes = selected.annotationPrefixes || [];
            const result = normalizeArtifactAnnotations(source);
            for (const entry of registry.list()) {
                for (const key of Object.keys(result)) {
                    const owned = entry.annotationKeys?.includes(key)
                        || entry.annotationPrefixes?.some(prefix => key.startsWith(prefix));
                    if (owned && !keys.has(key) && !prefixes.some(prefix => key.startsWith(prefix))) delete result[key];
                }
            }
            return registry.invoke(type, 'annotations', component, result) || result;
        },
        transition(component, previousType, nextType) {
            if (previousType === nextType) return;
            registry.invoke(previousType, 'dispose', component);
            registry.invoke(previousType, 'cleanup', component, previousType, nextType);
            registry.invoke(nextType, 'cleanup', component, previousType, nextType);
            for (const type of [previousType, nextType]) {
                const entry = registry.get(type);
                Object.assign(component.form, entry.formDefaults?.() || {});
            }
            if (registry.get(previousType).capabilities.resetRuntimeOnExit) {
                delete component.json.platform.ingress;
                delete component.json.platform.volumes;
                delete component.json.platform.volumeClaimTemplates;
                component.form.ingress = [];
                component.form.domain = false;
                component.containerPluginData = {};
            }
        },
    };
    definitions.forEach(definition => registry.register(definition));
    return registry;
}
