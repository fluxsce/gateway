<template>
  <div class="regist-service-list">
    <div class="regist-service-list__grid">
      <RsGrid
        ref="gridRef"
        module-id="hub0060:regist-service-list"
        :data="serviceList"
        :loading="loading"
        :columns="columns"
        :selectable="false"
        row-key="tunnelServiceId"
        height="100%"
        :toolbar-config="toolbarConfig"
        :menu-config="menuConfig"
        @refresh="loadServiceList"
        @toolbar-button-click="handleToolbarClick"
        @menu-click="handleMenuClick"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { RsGrid, type RsGridColumn, type RsGridExpose, type RsGridMenuConfig } from '@/components/rs-grid'
import { useModuleI18n } from '@/hooks/useModuleI18n'
import type { JsonDataObj } from '@/types/api'
import { RsTag, type RsTagVariant } from '@/ui'
import { formatDate } from '@/utils/format'
import { computed, h, onMounted, ref, watch } from 'vue'
import { getRegisteredServices } from '../../api'

defineOptions({
  name: 'RegistServiceList',
})

interface TunnelService {
  tunnelServiceId: string
  tunnelClientId: string
  serviceName: string
  serviceType: string
  localAddress: string
  localPort: number
  remotePort?: number
  serviceStatus?: string
  connectionCount?: number
  totalConnections?: number
  registeredTime?: string
  lastActiveTime?: string
  tunnelServerId?: string
  serviceDescription?: string
  customDomains?: string
  subDomain?: string
}

interface Props {
  tunnelServerId?: string
}

const props = withDefaults(defineProps<Props>(), {
  tunnelServerId: '',
})

const { t } = useModuleI18n('hub0060')
const gridRef = ref<RsGridExpose | null>(null)
const loading = ref(false)
const serviceList = ref<TunnelService[]>([])

function serviceStatusVariant(status?: string): RsTagVariant {
  switch (String(status || '').toLowerCase()) {
    case 'active':
      return 'success'
    case 'inactive':
      return 'warning'
    case 'error':
      return 'danger'
    default:
      return 'default'
  }
}

function serviceStatusText(status?: string): string {
  const key = String(status || '').toLowerCase()
  if (key === 'active') return t('registService.active')
  if (key === 'inactive') return t('registService.inactive')
  if (key === 'error') return t('registService.error')
  return status || '-'
}

function serviceTypeVariant(type?: string): RsTagVariant {
  const v = String(type || '').toLowerCase()
  if (v === 'https' || v === 'tls') return 'success'
  if (v === 'http') return 'info'
  if (v === 'udp') return 'warning'
  return 'default'
}

const columns = computed<RsGridColumn<TunnelService>[]>(() => [
  {
    key: 'serviceName',
    title: t('table.serviceName'),
    minWidth: 140,
    ellipsis: true,
    filterable: true,
    render: (row) => h('span', { class: 'regist-service-list__name' }, row.serviceName || '-'),
  },
  {
    key: 'serviceType',
    title: t('table.serviceType'),
    width: 88,
    align: 'center',
    render: (row) =>
      h(RsTag, { variant: serviceTypeVariant(row.serviceType), size: 'sm' }, () =>
        String(row.serviceType || '-').toUpperCase(),
      ),
  },
  {
    key: 'serviceStatus',
    title: t('table.serviceStatus'),
    width: 96,
    align: 'center',
    render: (row) =>
      h(RsTag, { variant: serviceStatusVariant(row.serviceStatus), size: 'sm' }, () =>
        serviceStatusText(row.serviceStatus),
      ),
  },
  {
    key: 'remotePort',
    title: t('table.remotePort'),
    width: 110,
    align: 'center',
    formatter: (value) => (value ? String(value) : '-'),
  },
  {
    key: 'localAddress',
    title: t('table.localAddress'),
    width: 168,
    ellipsis: true,
    formatter: (_value, row) => `${row.localAddress}:${row.localPort}`,
  },
  {
    key: 'connectionCount',
    title: t('table.connectionCount'),
    width: 96,
    align: 'center',
    formatter: (value) => String(value || 0),
  },
  {
    key: 'tunnelClientId',
    title: t('table.clientId'),
    width: 168,
    ellipsis: true,
    filterable: true,
  },
  {
    key: 'tunnelServiceId',
    title: t('table.serviceId'),
    width: 168,
    ellipsis: true,
    filterable: true,
  },
  {
    key: 'tunnelServerId',
    title: t('table.serverId'),
    width: 148,
    ellipsis: true,
    filterable: true,
  },
  {
    key: 'totalConnections',
    title: t('table.totalConnections'),
    width: 110,
    align: 'center',
    formatter: (value) => String(value || 0),
  },
  {
    key: 'registeredTime',
    title: t('table.registeredTime'),
    width: 160,
    ellipsis: true,
    formatter: (value) => (value ? formatDate(value as string, 'YYYY-MM-DD HH:mm:ss') : '-'),
  },
  {
    key: 'lastActiveTime',
    title: t('table.lastActiveTime'),
    width: 160,
    ellipsis: true,
    formatter: (value) => (value ? formatDate(value as string, 'YYYY-MM-DD HH:mm:ss') : '-'),
  },
])

const toolbarConfig = computed(() => ({
  show: true,
  showRefresh: true,
  align: 'right' as const,
}))

const menuConfig = computed<RsGridMenuConfig>(() => ({
  enabled: true,
  items: [{ key: 'refresh', label: t('actions.refresh'), icon: 'refresh-cw', requireRow: false }],
}))

const loadServiceList = async () => {
  loading.value = true
  try {
    const response: JsonDataObj = await getRegisteredServices(props.tunnelServerId || '')
    if (response.oK && response.bizData) {
      const bizData = JSON.parse(response.bizData)
      serviceList.value = Array.isArray(bizData) ? bizData : []
    } else {
      serviceList.value = []
    }
  } catch {
    serviceList.value = []
  } finally {
    loading.value = false
  }
}

const handleToolbarClick = async (key: string) => {
  if (key === 'refresh') {
    await loadServiceList()
  }
}

const handleMenuClick = async ({ key }: { key: string }) => {
  if (key === 'refresh') {
    await loadServiceList()
  }
}

onMounted(() => {
  loadServiceList()
})

watch(
  () => props.tunnelServerId,
  () => {
    loadServiceList()
  },
)

defineExpose({
  loadServiceList,
  refresh: loadServiceList,
})
</script>

<style scoped lang="scss">
.regist-service-list {
  box-sizing: border-box;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  padding: 0 2px;
}

.regist-service-list__grid {
  box-sizing: border-box;
  flex: 1 1 auto;
  width: 100%;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.regist-service-list__name {
  font-weight: 600;
  color: var(--rs-color-text, inherit);
}
</style>
