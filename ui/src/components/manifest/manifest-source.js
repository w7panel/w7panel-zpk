import { manifestTypes, getManifestType } from './manifest-types';
import { confirm } from '@/utils/ui-feedback';

export function manifestSourceState() {
    return {
        zip: {
            codetype: 'zip',
            name: '',
            url: '',
            hasDockerfile: true,
        },
        web: {
            type: 'zip',
            name: '',
            url: '',
        },
    };
}

export const manifestSourceMethods = {
    initManifestSource(manifest = {}) {
        Object.assign(this.zip, manifestSourceState().zip);
        Object.assign(this.web, manifestSourceState().web);
        if (manifest?.source?.type == 'zip') {
            this.zip.codetype = 'zip';
            this.zip.url = manifest.source.url;
            this.zip.name = manifest.source.url.replace(/.*\//, '');
        }
        if (manifest?.web?.type == 'zip') {
            this.web.url = manifest.web.url;
            this.web.name = manifest.web.url.replace(/.*\//, '');
        }
    },
    cleanupManifestSourceForType(previousType, nextType) {
        if (previousType === nextType) return;
        const resetImages = getManifestType(previousType).capabilities.resetAttachments
            || getManifestType(nextType).capabilities.resetAttachments;
        if (resetImages || !getManifestType(nextType).capabilities.source) {
            delete this.json.source;
            Object.assign(this.zip, manifestSourceState().zip);
        }
        if (resetImages || !getManifestType(nextType).capabilities.frontend) {
            delete this.json.web;
            Object.assign(this.web, manifestSourceState().web);
        }
    },
    syncManifestSourceForType() {
        if (getManifestType(this.form.type).capabilities.source && this.zip.url) {
            this.json.source = this.json.source || {};
            this.json.source.type = 'zip';
            this.json.source.url = this.zip.url;
        }
        if (getManifestType(this.form.type).capabilities.frontend && this.web.url) {
            this.json.web = this.json.web || {};
            this.json.web.type = 'zip';
            this.json.web.url = this.web.url;
        }
        if (!getManifestType(this.form.type).capabilities.source) delete this.json.source;
        if (!getManifestType(this.form.type).capabilities.frontend) delete this.json.web;
    },
    uploadSuccess(data) {
        if (!data?.data?.url) return;
        const url = data.data.url;
        this.zip.name = url.match(/[^/]+$/)[0];
        this.json.source = this.json.source || {};
        this.json.source.type = 'zip';
        this.json.source.url = url;
        this.zip.url = url;
        manifestTypes.invoke(this.form.type, 'sourceChanged', this);
        this.setYaml();
    },
    deleteUpload() {
        confirm({
            title: '提示',
            content: '确定要删除吗',
            confirmButtonText: '确定',
            cancelButtonText: '取消',
            onOk: () => {
                this.zip.name = '';
                this.zip.url = '';
                delete this.json.source;
                manifestTypes.invoke(this.form.type, 'sourceChanged', this);
                this.setYaml();
            },
        });
    },
};
