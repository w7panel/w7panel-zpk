import myAxios from '@/utils/index';
import { messageError } from '@/utils/ui-feedback';

export function helmFormDefaults() {
    return {
        helmtype: '1',
        repository: '',
        chartName: 'default',
        chartName2: '',
        version: '',
        kv: [],
        depend_yamls: [],
        useHelm: false,
    };
}

export function helmManifestState() {
    return {
        helmCharts: [],
        helmChartVersions: [],
        helmChartKeyword: '',
        helmChartVersionKeyword: '',
        getChartInfoLoading: false,
    };
}

function filterAutocompleteOptions(list = [], keyword = '') {
    const normalizedKeyword = String(keyword || '').toLowerCase();
    const source = normalizedKeyword
        ? list.filter(item => String(item || '').toLowerCase().includes(normalizedKeyword))
        : list;
    return source.map(item => ({ label: item, value: item }));
}

export const helmManifestComputed = {
    helmChartOptions() {
        return filterAutocompleteOptions(this.helmCharts, this.helmChartKeyword);
    },
    helmChartVersionOptions() {
        return filterAutocompleteOptions(this.helmChartVersions, this.helmChartVersionKeyword);
    },
};

export const helmManifestMethods = {
    cleanupHelmType(previousType, nextType) {
        if (['helm', 'metrics-plugin'].includes(previousType) && !['helm', 'metrics-plugin'].includes(nextType)) {
            delete this.json.platform.helm;
        }
    },
    validateMetricsChart() {
        const helm = this.form.helm;
        return helm.helmtype == '1'
            ? Boolean(helm.repository.trim() && helm.chartName.trim())
            : Boolean(helm.chartName2.trim());
    },
    getChartInfo() {
        this.getChartInfoLoading = true;
        return myAxios.post('/helm/chart/list', {
            repository_url: this.form.helm.repository,
        }, { dontalert: true }).then(res => {
            this.helmCharts = res?.data?.data?.charts || [];
            this.helmChartVersions = [];
        }).catch(() => {
            this.helmCharts = [];
            this.helmChartVersions = [];
        }).finally(() => {
            this.getChartInfoLoading = false;
        });
    },
    getChartVersion() {
        return myAxios.post('/helm/chart/version/list', {
            repository_url: this.form.helm.repository,
            chart: this.form.helm.chartName,
        }, { dontalert: true }).then(res => {
            this.helmChartVersions = res?.data?.data?.versions || [];
        }).catch(() => {
            this.helmChartVersions = [];
        });
    },
    helmyamlsUpload(value, index) {
        const file = value?.target?.files?.[0] || value;
        if (!file) return;
        if (!/\.ya?ml$/.test(file.name)) {
            messageError('请上传yaml文件');
            return;
        }
        this.form.helm.depend_yamls[index].name = file.name;
        this.form.helm.depend_yamls[index].nameInput = file.name.replace(/\.ya?ml$/, '');
        const reader = new FileReader();
        reader.onload = event => {
            this.form.helm.depend_yamls[index].yaml = event.target.result;
            this.changeForm();
        };
        reader.readAsText(file, 'UTF-8');
    },
    helmUploadSuccess(data) {
        this.form.helm.chartName2 = data?.data?.url || '';
        this.changeForm();
    },
    applyHelmManifestForm(platform = {}) {
        const helm = platform?.helm || {};
        const dependYamls = (helm.depend_yamls || []).map(item => ({
            name: item?.name,
            nameInput: item?.name?.replace?.(/\.yaml$/, ''),
            yaml: item.yaml,
        }));
        this.form.helm = {
            ...helmFormDefaults(),
            helmtype: helm.repository ? '1' : '2',
            repository: helm.repository || '',
            chartName: helm.repository ? (helm.chartName || '') : '',
            chartName2: helm.repository ? '' : (helm.chartName || ''),
            version: helm.version || '',
            kv: helm.kv || [],
            depend_yamls: dependYamls,
            useHelm: Boolean(helm.chartName),
        };
        if (helm.repository) this.getChartInfo();
    },
    applyHelmPlatform() {
        if (!['helm', 'metrics-plugin'].includes(this.form.type)) {
            delete this.json.platform.helm;
            return;
        }
        delete this.json.source;
        if (this.json.platform?.['container-v2']) {
            delete this.json.platform['container-v2'].image;
        }
        const dependYamls = (this.form.helm?.depend_yamls || [])
            .filter(item => item.nameInput && item.yaml)
            .map(item => ({
                name: item.nameInput + '.yaml',
                yaml: item.yaml,
            }));
        const kv = (this.form.helm?.kv || [])
            .filter(item => item.name && item.value)
            .map(item => ({ name: item.name, value: item.value }));
        this.json.platform.helm = !this.form.helm.useHelm
            ? { depend_yamls: dependYamls }
            : this.form.helm.helmtype == '1'
            ? {
                repository: this.form.helm.repository,
                chartName: this.form.helm.chartName,
                version: this.form.helm.version,
                depend_yamls: dependYamls,
                kv,
            }
            : {
                chartName: this.form.helm.chartName2,
                kv,
                depend_yamls: dependYamls,
            };
        delete this.json.platform.shells;
    },
    cleanupHelmPlatformForSubmit() {
        if (!['helm', 'metrics-plugin'].includes(this.form.type)) return;
        delete this.json.platform['container-v2'];
        delete this.json.platform.volumes;
        delete this.json.platform.volumeClaimTemplates;
        delete this.json.platform.ingress;
        delete this.json.platform.runtimeClassName;
    },
};

export const helmManifestType = {
    type: 'helm', label: 'K8sYaml',
    formDefaults: () => ({ helm: helmFormDefaults() }), state: helmManifestState,
    methods: helmManifestMethods, computed: helmManifestComputed,
    capabilities: { codePackage: false, domain: false, applicationConfig: false, shells: false, helmInput: true },
    hooks: {
        init: (c, m) => c.applyHelmManifestForm(m.platform),
        apply: c => c.applyHelmPlatform(),
        cleanup: (c, previous, next) => c.cleanupHelmType(previous, next),
        submit: c => c.cleanupHelmPlatformForSubmit(),
    },
};

export const metricsPluginManifestType = {
    ...helmManifestType, type: 'metrics-plugin', label: '监控插件', category: '监控插件', fixedCategory: true,
    hooks: { ...helmManifestType.hooks,
        validate: c => c.form.helm.useHelm && !c.validateMetricsChart() ? '请配置监控插件的 Helm Chart 包' : '',
    },
};
