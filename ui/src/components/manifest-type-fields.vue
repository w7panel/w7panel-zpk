<template>
    <div>
        <a-alert v-if="configuration.notice" type="info" show-icon class="mt-16 mb-20"
            :closable="false" :title="configuration.noticeTitle || configuration.title">
            {{ configuration.notice }}
        </a-alert>
        <a-form-item v-if="configuration.fields?.length" :label="configuration.title">
            <div class="greybox" style="margin-bottom:0;">
                <a-form-item v-for="field in configuration.fields" :key="field.key" :label="field.label"
                    :field="field.key" :required="field.required" style="margin-bottom:18px;">
                    <div class="df df-c" style="width:500px;max-width:100%;">
                        <a-input-tag v-if="field.kind === 'tags'" :model-value="form[field.key]" size="large"
                            allow-clear unique-value :placeholder="field.placeholder" @update:model-value="update(field.key, $event)" @change="$emit('change')" />
                        <a-select v-else-if="field.kind === 'select'" :model-value="form[field.key]" size="large"
                            :options="field.options" @update:model-value="update(field.key, $event)" @change="$emit('change')" />
                        <a-switch v-else-if="field.kind === 'switch'" :model-value="form[field.key]" @update:model-value="update(field.key, $event)" @change="$emit('change')" />
                        <a-textarea v-else-if="field.kind === 'textarea'" :model-value="form[field.key]"
                            :placeholder="field.placeholder" @update:model-value="update(field.key, $event)" @change="$emit('change')" />
                        <a-input v-else :model-value="form[field.key]" size="large"
                            :placeholder="field.placeholder" @update:model-value="update(field.key, $event)" @change="$emit('change')" />
                        <span v-if="field.description" class="c-99 mt-6">{{ field.description }}</span>
                    </div>
                </a-form-item>
            </div>
        </a-form-item>
    </div>
</template>
<script>
export default {
    props: { configuration: { type: Object, default: () => ({}) }, form: { type: Object, required: true } },
    emits: ['field-change', 'change'],
    methods: { update(key, value) { this.$emit('field-change', key, value); } },
};
</script>
