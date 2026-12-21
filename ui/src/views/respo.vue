<template>
  <div style="min-height:100%;">
    <div style="height:100vh;box-sizing:border-box;">
      <div>
        <div class="bg-white bg-padding pb-24" style="border-top:1px solid #EEEEEE;">
          <div v-if="!applicationType" class="respo-type-links">
            <router-link v-for="item in developmentTypes" :key="item.path" :to="item.path">
              {{ item.label }}
            </router-link>
          </div>
          <div class="zpk-page-toolbar">
            <div class="zpk-toolbar-left">
              <a-button v-if="applicationType" type="primary" @click="add.show = true">
                <template #icon><icon-plus /></template>
                创建{{ typeLabel }}
              </a-button>
              <a-button v-if="isCloudAccountBound" @click="openCloudApps">云端找回</a-button>
            </div>
            <div class="zpk-toolbar-right">
              <a-input v-model="search.keyword" style="width:256px;" placeholder="输入应用名称搜索" @keydown.enter="getData(1)">
                <template #suffix>
                  <span class="respo-search-action" @click="getData(1)">
                    <icon-search :size="16" />
                  </span>
                </template>
              </a-input>
            </div>
          </div>
          <a-table :loading="loading" class="mt-20 table-header table-respo-list" :data="list" :pagination="false"
            row-key="identifie">
            <template #columns>
              <a-table-column data-index="name" title="应用名称">
                <template #cell="{ record }">
                  <div class="respo-name-cell">
                    <img :src="getLogo(record.icon)" class="respo-name-icon"
                      @error="(e) => { e.target.src = dfimg; }" alt="">
                    <div class="respo-name-main">
                      <div class="respo-name-line">
                        <span v-if="record.remote_formula_info_url" class="c-99">{{ record.name }}</span>
                        <span v-else class="c-blue cursor"
                          @click="$router.push({ name: 'zpk-version', query: { id: record.identifie, title: record.name, type: applicationType } })">{{
                            record.name }}</span>
                        <span v-if="record.goods_id" style="color: red;margin: 0 4px;">[付费]</span>
                        <span :class="{ 'star-show': record.status === 99 }" class="respo-star-icon"
                          @click="changeStatus(record.status === 99 ? 2 : 99, record.identifie)">
                          {{ record.status === 99 ? '★' : '☆' }}
                        </span>
                      </div>
                      <div class="respo-url-line">
                        <span class="respo-url-text">{{ getArtifactInfoUrl(record) }}</span>
                        <a-tooltip content="复制地址" position="top">
                          <a-button type="text" size="mini" @click.stop="copyArtifactInfoUrl(record)">
                            <template #icon><icon-copy /></template>
                          </a-button>
                        </a-tooltip>
                      </div>
                    </div>
                  </div>
                </template>
              </a-table-column>
              <a-table-column data-index="identifie" title="标识" />
              <a-table-column title="版本">
                <template #cell="{ record }">
                  {{ record.version?.name }}
                </template>
              </a-table-column>
              <a-table-column data-index="audit_status" title="审核状态">
                <template #cell="{ record }">
                  <span v-if="getAuditStatus(record) === 0" class="c-99">-</span>
                  <span v-else-if="getAuditStatus(record) === 2" class="c-99">待审核</span>
                  <a-tooltip v-else-if="getAuditStatus(record) === 3 && record.audit_remark"
                    :content="record.audit_remark" position="top">
                    <span class="c-red respo-audit-fail">不通过 <icon-exclamation-circle-fill class="respo-audit-fail-icon" /></span>
                  </a-tooltip>
                  <span v-else-if="getAuditStatus(record) === 4" class="c-green">通过</span>
                  <span v-else class="c-99">-</span>
                </template>
              </a-table-column>
              <a-table-column title="操作">
                <template #cell="{ record }">
                  <a-button type="text" @click="installEvent(record)">安装</a-button>

                  <a-popconfirm content="确认要删除吗" type="warning" ok-text="确定" cancel-text="取消"
                    content-class="zpk-delete-popconfirm"
                    :ok-button-props="{ status: 'danger' }" :cancel-button-props="{ type: 'secondary' }"
                    @ok="deleteItem(record)">
                    <a-button type="text">删除</a-button>
                  </a-popconfirm>
                  <a-button type="text" @click="changeStatus(2, record.identifie)"
                    v-if="record.status === 1">上架</a-button>
                  <a-button type="text" @click="changeStatus(1, record.identifie)" v-else>下架</a-button>
                </template>
              </a-table-column>
            </template>
          </a-table>
          <div class="mt-20 df jc-e">
            <a-pagination v-model:current="page" v-model:page-size="paginate" :total="total"
              :page-size-options="[10, 20, 30, 40]" show-page-size @page-size-change="getData(1)"
              @change='getData' />
          </div>

        </div>
      </div>
    </div>
    <a-modal v-if="applicationType" v-model:visible="add.show" :title="'创建' + typeLabel"
      :width="540" :footer="false" :mask-closable="!add.loading" :closable="!add.loading" :esc-to-close="!add.loading">
      <a-spin :loading="add.loading">
      <a-form ref="form" :model="add" label-align="left" :label-col-props="{ span: 4, flex: '0 0 60px' }"
        :wrapper-col-props="{ span: 20, flex: '1' }" class="respo-form respo-add-form">
        <a-form-item label="标识" field="title" :rules="[{ required: true, message: '标识不能为空', trigger: 'manual' }]">
          <w7-identifie v-model="add.title" />
        </a-form-item>
      </a-form>
      <div class="dialog-footer">
        <a-button :disabled="add.loading" @click="add.show = false">取消</a-button>
        <a-button type="primary" :loading="add.loading" @click="addRespo">创建并配置</a-button>
      </div>
      </a-spin>
    </a-modal>

    <a-modal v-model:visible="cloudApp.show" title="选择云端应用" :width="640" :footer="false">
      <a-table :loading="cloudApp.loading" :data="cloudApp.list" :pagination="false" row-key="id"
        class="respo-cloudapp-table" @row-click="v => cloudApp.selectId = [v.id]">
        <template #columns>
          <a-table-column title="选择应用" :width="100" align="center">
            <template #cell="{ record }">
              <a-checkbox :model-value="cloudApp.selectId[0] === record.id"
                @change="() => cloudApp.selectId = [record.id]" />
            </template>
          </a-table-column>
          <a-table-column title="应用">
            <template #cell="{ record }">
              <div class="df ai-c">
                <img :src="record.cdn_logo" style="width:20px;height:20px;border-radius:4px;" class="icon" />
                <span class="ml-10 fs-14 one-hide">{{ record.title || record.name }}</span>
              </div>
            </template>
          </a-table-column>
        </template>
      </a-table>
      <div class="mt-10 df jc-e">
        <a-pagination v-model:current="cloudApp.page" :page-size="10" :total="cloudApp.last_page * 10"
          @change='openCloudApps' />
      </div>
      <div class="dialog-footer">
        <a-button @click="cloudApp.show = false">取消</a-button>
        <a-button :loading="cloudApp.loading" type="primary" @click="cloudAppUnpack">确定</a-button>
      </div>
    </a-modal>
  </div>

</template>

<script>
import myAxios from '@/utils';
import { manifestTypes, developmentList } from '@/components/manifest/manifest-types';
import dfimg from '@/assets/img/dfimg.png';
import w7Identifie from "@/components/w7-identifie.vue";
import { alert as modalAlert, confirm as modalConfirm, messageError, messageSuccess, messageWarning } from '@/utils/ui-feedback';
import emitWujieEvent from '@/utils/wujie-event';
import { IconPlus, IconSearch, IconCopy, IconExclamationCircleFill } from '@arco-design/web-vue/es/icon';

export default {
  name: 'respo-index',
  data() {
    return {
      listRequestId: 0,
      paginate: 10,
      dfimg: dfimg,
      page: 1,
      limit: 9,
      total: 1,
      list: [],
      loading: false,
      add: {
        loading: false,
        show: false,
        title: '',
      },
      search: {
        keyword: '',
        tag: '',
      },
      isCloudAccountBound: false,

      cloudApp: {
        show: false,
        list: [],
        page: 1,
        selectId: [],
        last_page: 1,
      },
      webUrl: '',
    }
  },
  computed: {
    applicationType() { return this.$route.meta.applicationType; },
    typeLabel() { return developmentList(this.applicationType).label; },
    developmentTypes() { return manifestTypes.developmentTypes().map(item => developmentList(item.type)); },
  },
  beforeUnmount() {
    this.listRequestId++;
    this.add.show = false;
  },
  created() {
    const openid = window?.$wujie?.props?.cloud_userinfo?.openid;
    this.isCloudAccountBound = typeof openid === 'string' && Boolean(openid.trim());
    this.getData(1);
  },
  components: { w7Identifie, IconCopy, IconExclamationCircleFill, IconPlus, IconSearch },
  methods: {
    cloudAppUnpack() {
      if (!this.cloudApp?.selectId?.[0]) {
        messageWarning('请选择应用');
        return;
      }
      this.cloudApp.loading = true;
      myAxios.post('/respo/cloud-app/notapp/unpack', {
        id: this.cloudApp.selectId[0]
      }).then(() => {
        messageSuccess('操作成功');
        this.cloudApp.show = false;
      }).catch((error) => {
        if (!error?.config?.dontalert) {
          if (error.response && !error.config.headers.cancelerror && error.response?.data?.error) {
            messageError(error.response.data.error);
          }
        }
      }).finally(() => {
        this.cloudApp.loading = false;
        this.getData();
      })
    },
    openCloudApps() {
      this.cloudApp.list = [];
      this.cloudApp.show = true;
      this.cloudApp.loading = true;

      myAxios.post('/respo/cloud-app/notapp/list', {
        page: this.cloudApp.page,
        per_page: 10,
      }).then(res => {
        let list = res?.data?.data?.data || [];
        this.cloudApp = {
          ...this.cloudApp,
          show: true,
          loading: false,
          last_page: res?.data?.data?.last_page || 1,
          list: list,
          selectId: [],
        }
      }).catch(() => {
        this.cloudApp.loading = false;
      })
    },
    installEvent(data) {
      if (Number(data.goods_id) > 0) {
        const approved = this.getAuditStatus(data) === 4;
        // 仅审核通过且明确返回零授权费用时提示直接安装；未通过审核统一引导至「我的发布」。
        if (approved && data.install_service_fee !== null && data.install_service_fee !== undefined &&
          String(data.install_service_fee).trim() !== '' && Number(data.install_service_fee) === 0) {
          modalAlert({
            title: '安装提示',
            width: 400,
            modalClass: 'respo-install-notice',
            modalStyle: { maxWidth: 'calc(100vw - 32px)' },
            content: '请到面板的「制品市场」中查找并安装。',
            confirmButtonText: '我知道了',
          });
          return;
        }
        const purchaseUrl = approved
          ? 'https://zm.w7.com/#/site-detail/' + Number(data.goods_id)
          : 'https://zm.w7.com/#/user-center/published';
        modalConfirm({
          title: '购买安装',
          width: 400,
          modalClass: 'respo-install-notice',
          modalStyle: { maxWidth: 'calc(100vw - 32px)' },
          content: approved
            ? '请先到制品市场购买，再到面板「制品市场 → 已购买」中安装。'
            : '该制品尚未审核通过。请到市场「个人中心 → 我的发布」免费购买，再到面板「制品市场 → 已购买」中安装。',
          confirmButtonText: approved ? '去制品市场购买' : '去我的发布',
          cancelButtonText: '取消',
          onOk: () => window.open(purchaseUrl, '_blank', 'noopener,noreferrer'),
        });
        return;
      }
      let url = this.webUrl + '/respo/info/' + data.identifie;
      emitWujieEvent('toStoreInstall', encodeURIComponent(url))
    },
    onekeyCopy(text, callback) {
      var createInput = document.createElement('textarea');
      createInput.value = text;
      document.body.appendChild(createInput);
      createInput.select();
      document.execCommand("Copy");
      createInput.className = 'createInput';
      createInput.style.display = 'none';
      callback && callback();
    },
    changeStatus(code, identifie) {
      myAxios.post('/respo/status', { identifie, status: code }).then(res => {
        if (res.data.code == 200) {
          messageSuccess('操作成功');
          this.getData();
        }
      });
    },
    getArtifactInfoUrl(record) {
      return this.webUrl + '/respo/info/' + record.identifie;
    },
    copyArtifactInfoUrl(record) {
      this.onekeyCopy(this.getArtifactInfoUrl(record), () => {
        messageSuccess('复制成功', { duration: 4000 });
      });
    },
    getAuditStatus(record) {
      return Number(record?.audit_status || 0);
    },
    deleteItem(row) {
      return myAxios.post('/respo/delete', { identifie: row.identifie }).then(res => {
        if (!res.data) { return }
        messageSuccess('删除成功');
        this.getData();
        this.$emit('delete');
      });
    },
    getLogo(url) {
      let base = this.webUrl || '';
      if (url) {
        url = url + '?time=' + Date.now();
      }
      let icon = /^(https?:)?\/\//.test(url) ? url : (url ? base + url : dfimg);
      return icon
    },
    loadGoodsAuditStatus(list, requestId) {
      const identifies = list.filter(item => Number(item.goods_id) > 0).map(item => item.identifie);
      if (!identifies.length) return;
      myAxios.post('/respo/goods/audit-status-list', { identifies }).then(res => {
        if (requestId !== this.listRequestId) return;
        const goods = res?.data?.data || {};
        list.forEach(item => {
          const info = goods[item.goods_id];
          if (info) {
            item.audit_status = info.audit_status;
            item.audit_remark = info.audit_remark;
          }
        });
      }).catch(() => {
        // Market metadata is optional; keep the loaded formula list usable.
      });
    },
    getData(page) {
      if (page) {
        this.page = page;
      }
      const requestId = ++this.listRequestId;
      this.loading = true;
      myAxios.get('/respo/list?status=1&status=2&status=99', {
        params: {
          page: this.page,
          limit: this.paginate,
          tag: this.search.tag,
          keyword: this.search.keyword,
          owner: true,
          formula_type: this.applicationType,
        },
      }).then(res => {
        if (requestId !== this.listRequestId) return;
        this.webUrl = res.data?.data?.webUrl;
        this.list = res.data?.data?.list || [];
        this.list.map(i => {
          i.name = i.name || i.identifie;
        })
        this.total = res.data?.data?.total || 0;
        this.loadGoodsAuditStatus(this.list, requestId);
      }).finally(() => {
        if (requestId !== this.listRequestId) return;
        this.loading = false;
      });
    },
    addRespo() {
      if (!this.applicationType || this.add.loading) return;
      return this.$refs.form.validate().then(async errors => {
        if (errors || !this.add.show || this.add.loading) return;
        const id = this.add.title;
        if (!/^[a-zA-Z0-9]+-[a-zA-Z0-9]+$/.test(id)) {
          messageWarning('标识的两部分都只能使用数字和英文字母');
          return;
        }
        const type = this.applicationType;
        this.add.loading = true;
        try {
          const response = await myAxios.post('/respo/add', { identifie: id, formula_type: type });
          if (!this.add.show) return;
          if (response?.data?.code !== 200) {
            messageError(response?.data?.error || '创建应用失败，请重试');
            return;
          }
          this.add.show = false;
          await this.$router.push({ name: 'zpk-edit', query: { id, versionid: '1.0.0', type, create: '1' } });
        } catch (error) {
          if (!error?.response) messageError('创建应用失败，请检查网络后重试');
        } finally {
          this.add.loading = false;
        }
      });
    },
  }
}
</script>

<style scoped>

.content {
  padding: 20px;
}

.respo-type-links {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 24px;
  margin-bottom: 20px;
}

.respo-type-links a {
  color: var(--color-text-2);
  text-decoration: none;
}

.respo-type-links a:hover {
  color: rgb(var(--primary-6));
}

.respo-search-action {
  color: #86909c;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  line-height: 1;
  transition: color .2s;
}

.respo-search-action:hover {
  color: #4e5969;
}

.table-header :deep(.arco-table-th) {
  background: #f2f3f5;
  color: var(--color-text-1);
  font-weight: 400;
}

.table-respo-list .respo-star-icon {
  color: rgb(248, 85, 91);
  cursor: pointer;
  display: inline-flex;
  font-size: 16px;
  line-height: 1;
  visibility: hidden;
}

.table-respo-list .respo-star-icon.star-show {
  visibility: visible;
}

.table-respo-list .respo-name-cell {
  align-items: flex-start;
  display: flex;
  gap: 10px;
  min-width: 0;
}

.table-respo-list .respo-name-icon {
  border-radius: 6px;
  flex: 0 0 auto;
  height: 42px;
  object-fit: cover;
  width: 42px;
}

.table-respo-list .respo-name-main {
  min-width: 0;
}

.table-respo-list .respo-name-line {
  align-items: center;
  display: flex;
  gap: 4px;
  line-height: 20px;
  min-width: 0;
}

.table-respo-list .respo-url-line {
  align-items: center;
  display: flex;
  line-height: 20px;
  margin-top: 4px;
  min-width: 0;
}

.table-respo-list .respo-url-text {
  color: #86909c;
  font-size: 12px;
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.table-respo-list .respo-audit-fail {
  align-items: center;
  display: inline-flex;
  gap: 4px;
}

.table-respo-list .respo-audit-fail-icon {
  color: #D00805;
  font-size: 14px;
  line-height: 1;
}

.table-respo-list :deep(.arco-table-tr:hover) .respo-star-icon {
  visibility: visible;
}

.respo-cloudapp-table :deep(.arco-table-tr) {
  cursor: pointer;
}

.respo-form :deep(.arco-form-item-label) {
  white-space: nowrap;
}

.respo-form :deep(.arco-form-item-wrapper-col) {
  min-width: 0;
}
</style>
