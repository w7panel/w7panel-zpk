const attributeKey = 'w7panel.com/app-attribute';
export const propertyNames = { coreApp: 'core-app', denyDelete: 'deny-delete' };
const flags = Object.values(propertyNames);
const aliases = name => ['w7panel.com/' + name, 'w7.cc/' + name];
const reserved = new Set([attributeKey, ...flags.flatMap(aliases)]);

export function readAppAttributes(annotation = {}) {
    let attributes = [];
    if (annotation[attributeKey]) {
        const parsed = JSON.parse(annotation[attributeKey]);
        if (!Array.isArray(parsed) || !parsed.every(name => typeof name === 'string')) {
            throw new Error('应用属性必须是字符串数组');
        }
        attributes = parsed;
    }
    const enabled = new Set(attributes);
    for (const name of flags) {
        const [key, legacy] = aliases(name);
        if (String(annotation[key] ?? annotation[legacy]).toLowerCase() === 'true') enabled.add(name);
    }
    return {
        coreApp: enabled.has(propertyNames.coreApp),
        denyDelete: enabled.has(propertyNames.denyDelete),
        extraAttributes: [...enabled].filter(name => !flags.includes(name)),
    };
}

export function normalizeArtifactAnnotations(source) {
    const result = { ...source };
    for (const name of ['inject-root-ca', 'nginx-gateway', 'nginx_vhost_template', 'tradition-tool-restart-revision',
        'image_language', 'image_template', 'image_version', 'system_image_category']) {
        const [key, legacy] = aliases(name);
        if (legacy in result && !(key in result)) result[key] = result[legacy];
        delete result[legacy];
    }
    return result;
}

export function customAnnotations(annotation) {
    const result = Object.fromEntries(Object.entries(normalizeArtifactAnnotations(annotation)).filter(([key]) => !reserved.has(key)));
    // Keep the official marker editable through the existing annotation table.
    const [key, legacy] = aliases('official-app');
    delete result[key];
    const { extraAttributes } = readAppAttributes(annotation);
    if (extraAttributes.includes('official-app') || String(annotation[key] ?? annotation[legacy]).toLowerCase() === 'true') {
        result[key] = 'true';
    }
    delete result[legacy];
    return result;
}

export function withAppAttributes(annotation, form) {
    const result = customAnnotations(annotation);
    for (const [field, name] of Object.entries(propertyNames)) {
        if (form[field]) result[aliases(name)[0]] = 'true';
    }
    const extra = [...new Set(form.extraAttributes.filter(name => name !== 'official-app' && !flags.includes(name)))];
    if (extra.length) result[attributeKey] = JSON.stringify(extra);
    return result;
}
