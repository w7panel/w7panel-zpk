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
        developmentTypes() { return registry.list().filter(entry => !entry.hidden && !entry.modeOf); },
        developmentType(type) {
            const entry = registry.get(type);
            return entry.modeOf ? registry.get(entry.modeOf) : entry;
        },
        invoke(type, hook, component, ...args) {
            return registry.get(type).hooks[hook]?.(component, ...args);
        },
        collect(section, ...args) {
            return Object.assign({}, ...registry.list().map(entry => {
                const value = entry[section];
                return typeof value === 'function' ? value(...args) : value || {};
            }));
        },
        saveRuntime(component) {
            const { type } = component.form;
            const { runtimeKey } = registry.get(type);
            if (!runtimeKey) return;
            const { platform } = component.json;
            const config = registry.invoke(type, 'runtimeConfig', component);
            if (config) platform[runtimeKey] = { ...platform[runtimeKey], ...config };
        },
        transition(component, previousType, nextType) {
            if (previousType === nextType) return;
            const { runtimeKey } = registry.get(previousType);
            if (runtimeKey) delete component.json.platform[runtimeKey];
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
