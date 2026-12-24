const addonPrefix = 'addon.w7panel.com/';
const attributeKey = addonPrefix + 'app-attribute';
export const propertyNames = { coreApp: 'core-app', denyDelete: 'deny-delete' };
const flags = Object.values(propertyNames);
const reserved = new Set([attributeKey, ...flags.map(name => addonPrefix + name)]);

export function readAppAttributes(values = {}) {
    let attributes = [];
    if (values[attributeKey]) {
        attributes = JSON.parse(values[attributeKey]);
        if (!Array.isArray(attributes) || !attributes.every(name => typeof name === 'string')) {
            throw new Error('应用属性必须是字符串数组');
        }
    }
    return {
        coreApp: String(values[addonPrefix + 'core-app']).toLowerCase() === 'true',
        denyDelete: String(values[addonPrefix + 'deny-delete']).toLowerCase() === 'true',
        extraAttributes: attributes,
    };
}

export function customAnnotations(annotation) {
    return Object.fromEntries(Object.entries(annotation || {}).filter(([key]) => !reserved.has(key)));
}

export function withAppAttributes(annotation, form) {
    const result = customAnnotations(annotation);
    for (const [field, name] of Object.entries(propertyNames)) {
        if (form[field]) result[addonPrefix + name] = 'true';
    }
    const extra = form.extraAttributes;
    if (extra.length) result[attributeKey] = JSON.stringify(extra);
    return result;
}
