<template>
  <div class="async-forward" id="hub0024">
    <RsSplitPane class="async-forward__split" orientation="vertical" :panes="splitPanes" disabled>
      <template #search>
        <div class="async-forward__search">
          <StatusChart :summary="summary" />
          <RsSearchForm
            module-id="hub0024"
            v-bind="searchFormConfig"
            toolbar-align="right"
            @search="handleSearch"
          />
        </div>
      </template>
      <template #grid>
        <div class="async-forward__grid">
          <RsGrid
            module-id="hub0024"
            :data="rows"
            :loading="loading"
            :columns="columns"
            :selectable="false"
            row-key="forwardId"
            height="100%"
            :pagination-config="paginationConfig"
            :menu-config="menuConfig"
            @page-change="handlePageChange"
            @menu-click="handleMenuClick"
            @row-dblclick="handleRowDblclick"
          />
        </div>
      </template>
    </RsSplitPane>

    <RsDialog
      :open="detailOpen"
      :title="t('dialog.title')"
      layout="window"
      width="720px"
      :show-footer="false"
      @update:open="detailOpen = $event"
    >
      <template #body>
        <RsDescriptions v-if="detail" :columns="2" size="sm" bordered label-placement="left">
          <RsDescriptionsItem :label="t('columns.status')">
            <RsTag size="sm" :variant="statusVariant(detail.status)">{{ statusLabel(detail.status) }}</RsTag>
          </RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.attempt')">{{ detail.attempt }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.method')">{{ detail.method || '-' }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.bodyBytes')">{{ detail.bodyBytes }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.url')" :span="2">{{ detail.url || '-' }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.forwardId')">{{ detail.forwardId }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.traceId')">{{ detail.traceId || '-' }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.instance')">{{ detail.gatewayInstanceId || '-' }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.owner')">{{ detail.owner || '-' }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.timeoutMs')">{{ detail.timeoutMs }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.addTime')">{{ showTime(detail.addTime) }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.startTime')">{{ showTime(detail.startTime) }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('columns.finishTime')">{{ showTime(detail.finishTime) }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.expireTime')">{{ showTime(detail.expireTime) }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.lastError')" :span="2">{{ detail.lastError || '-' }}</RsDescriptionsItem>
          <RsDescriptionsItem :label="t('dialog.header')" :span="2">
            <pre class="async-forward__header">{{ headerText }}</pre>
          </RsDescriptionsItem>
        </RsDescriptions>
      </template>
    </RsDialog>
  </div>
</template>

<script lang="ts" setup>
import { RsSearchForm } from '@/components/form/rs-search'
import { RsGrid, type RsGridColumn, type RsGridMenuConfig, type RsGridPaginationConfig } from '@/components/rs-grid'
import { useAppMessage } from '@/composables/useAppMessage'
import { useModuleI18n } from '@/hooks/useModuleI18n'
import { RsDescriptions, RsDescriptionsItem, RsDialog, RsSplitPane, RsTag, type RsSplitPaneItem, type RsTagVariant } from '@/ui'
import type { PageInfoObj } from '@/types/api'
import { formatDate, getApiMessage, isApiSuccess, parsePageInfo, safeParseJsonData } from '@/utils/format'
import { computed, h, onMounted, reactive, ref } from 'vue'
import { getAsyncForward, getAsyncForwardSummary, queryAsyncForwards } from './api'
import StatusChart from './components/StatusChart.vue'

defineOptions({ name: 'AsyncForwardMonitor' })

interface ForwardRow {
  forwardId: string
  gatewayInstanceId: string
  traceId: string
  status: string
  owner: string
  attempt: number
  timeoutMs: number
  lastError: string
  addTime?: string
  startTime?: string
  finishTime?: string
  expireTime?: string
}

interface ForwardDetail extends ForwardRow {
  method: string
  url: string
  header?: Record<string, string[]>
  bodyBytes: number
}

interface ForwardSummary {
  workers: number
  pending: number
  running: number
  done: number
  failed: number
}

const splitPanes: RsSplitPaneItem[] = [{ key: 'search', size: 'auto' }, { key: 'grid' }]
const { t } = useModuleI18n('hub0024')
const message = useAppMessage()
const loading = ref(false)
const rows = ref<ForwardRow[]>([])
const pageInfo = ref<PageInfoObj | undefined>()
const pageIndex = ref(1)
const pageSize = ref(20)
const filters = ref<Record<string, string>>({})
const summary = reactive<ForwardSummary>({ workers: 0, pending: 0, running: 0, done: 0, failed: 0 })
const detailOpen = ref(false)
const detail = ref<ForwardDetail | null>(null)

const statusVariant = (status: string): RsTagVariant => {
  if (status === 'pending') return 'warning'
  if (status === 'running') return 'info'
  if (status === 'done') return 'success'
  if (status === 'failed') return 'danger'
  return 'default'
}

const statusLabel = (status: string) => {
  if (status === 'pending' || status === 'running' || status === 'done' || status === 'failed') {
    return t(`status.${status}`)
  }
  return status || '-'
}

const showTime = (value?: string) => (value ? formatDate(value) : '-')

const columns = computed<RsGridColumn<ForwardRow>[]>(() => [
  {
    key: 'status',
    title: t('columns.status'),
    width: 96,
    align: 'center',
    render: (row) =>
      h(RsTag, { size: 'sm', variant: statusVariant(row.status) }, () => statusLabel(row.status)),
  },
  { key: 'traceId', title: t('columns.traceId'), width: 180, ellipsis: true },
  { key: 'gatewayInstanceId', title: t('columns.instance'), width: 150, ellipsis: true },
  { key: 'owner', title: t('columns.owner'), width: 140, ellipsis: true },
  { key: 'attempt', title: t('columns.attempt'), width: 72, align: 'center' },
  {
    key: 'addTime',
    title: t('columns.addTime'),
    width: 168,
    formatter: (value) => showTime(value ? String(value) : ''),
  },
  {
    key: 'finishTime',
    title: t('columns.finishTime'),
    width: 168,
    formatter: (value) => showTime(value ? String(value) : ''),
  },
  { key: 'lastError', title: t('columns.lastError'), minWidth: 180, ellipsis: true },
])

const searchFormConfig = computed(() => ({
  fields: [
    {
      field: 'status',
      label: t('search.status'),
      type: 'select' as const,
      span: 6,
      options: [
        { label: t('search.all'), value: '' },
        { label: t('status.pending'), value: 'pending' },
        { label: t('status.running'), value: 'running' },
        { label: t('status.done'), value: 'done' },
        { label: t('status.failed'), value: 'failed' },
      ],
    },
    {
      field: 'traceId',
      label: t('search.traceId'),
      type: 'input' as const,
      span: 6,
      placeholder: t('search.traceId'),
    },
    {
      field: 'gatewayInstanceId',
      label: t('search.instance'),
      type: 'input' as const,
      span: 6,
      placeholder: t('search.instance'),
    },
  ],
  showSearchButton: true,
  showResetButton: true,
}))

const paginationConfig: RsGridPaginationConfig = {
  show: true,
  pageInfo,
  align: 'right',
}

const menuConfig = computed<RsGridMenuConfig>(() => ({
  enabled: true,
  items: [{ key: 'view', label: t('menu.view'), icon: 'eye' }],
}))

const headerText = computed(() => {
  if (!detail.value?.header) return '-'
  return JSON.stringify(detail.value.header, null, 2)
})

const loadSummary = async () => {
  const result = await getAsyncForwardSummary()
  if (!isApiSuccess(result)) return
  const data = safeParseJsonData<ForwardSummary>(result, summary)
  summary.workers = data.workers || 0
  summary.pending = data.pending || 0
  summary.running = data.running || 0
  summary.done = data.done || 0
  summary.failed = data.failed || 0
}

const loadRows = async () => {
  loading.value = true
  try {
    const result = await queryAsyncForwards({
      ...filters.value,
      pageIndex: pageIndex.value,
      pageSize: pageSize.value,
    })
    if (!isApiSuccess(result)) {
      message.error(getApiMessage(result, t('message.queryFailed')))
      return
    }
    rows.value = safeParseJsonData<ForwardRow[]>(result, [])
    pageInfo.value = parsePageInfo(result)
  } finally {
    loading.value = false
  }
}

const handleSearch = async (params?: Record<string, string>) => {
  filters.value = {
    status: params?.status || '',
    traceId: params?.traceId || '',
    gatewayInstanceId: params?.gatewayInstanceId || '',
  }
  pageIndex.value = 1
  await Promise.all([loadRows(), loadSummary()])
}

const handlePageChange = async ({ currentPage, pageSize: size }: { currentPage: number; pageSize: number }) => {
  pageIndex.value = currentPage
  pageSize.value = size
  await loadRows()
}

const openDetail = async (row?: ForwardRow) => {
  if (!row?.forwardId) return
  const result = await getAsyncForward(row.forwardId)
  if (!isApiSuccess(result)) {
    message.error(getApiMessage(result, t('message.detailFailed')))
    return
  }
  detail.value = safeParseJsonData<ForwardDetail | null>(result, null)
  detailOpen.value = true
}

const handleMenuClick = async ({ key, row }: { key: string; row?: ForwardRow }) => {
  if (key !== 'view') return
  await openDetail(row)
}

const handleRowDblclick = async ({ row }: { row?: ForwardRow }) => {
  await openDetail(row)
}

onMounted(() => {
  void handleSearch()
})
</script>

<style lang="scss" scoped>
.async-forward {
  box-sizing: border-box;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.async-forward__split {
  flex: 1 1 auto;
  width: 100%;
  height: 100%;
  min-height: 0;
}

.async-forward__search,
.async-forward__grid {
  box-sizing: border-box;
  width: 100%;
  height: 100%;
  min-height: 0;
}

.async-forward__header {
  margin: 0;
  max-height: 240px;
  overflow: auto;
  padding: 8px 10px;
  white-space: pre-wrap;
  word-break: break-all;
  background: var(--g-bg-secondary, var(--rs-surface-muted));
  border-radius: 4px;
}
</style>
