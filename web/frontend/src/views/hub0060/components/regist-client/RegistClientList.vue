<template>
  <div class="regist-client-list">
    <div class="regist-client-list__grid">
      <RsGrid
        ref="gridRef"
        module-id="hub0060:regist-client-list"
        :data="clientList"
        :loading="loading"
        :columns="columns"
        :selectable="false"
        row-key="tunnelClientId"
        height="100%"
        :toolbar-config="toolbarConfig"
        :menu-config="menuConfig"
        @refresh="loadClientList"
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
import { getRegisteredClients } from '../../api'

defineOptions({
  name: 'RegistClientList',
})

interface TunnelClient {
  tunnelClientId: string
  clientName: string
  serverAddress: string
  serverPort: number
  clientIpAddress?: string
  serviceCount?: number
  lastHeartbeat?: string
  services?: Record<string, any>
  tunnelServerId?: string
  authenticated?: boolean
  connectionStatus?: string
  clientVersion?: string
  operatingSystem?: string
  clientMacAddress?: string
  tlsEnable?: string
  autoReconnect?: string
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
const clientList = ref<TunnelClient[]>([])

function connectionStatusVariant(status?: string): RsTagVariant {
  switch (String(status || '').toLowerCase()) {
    case 'connected':
      return 'success'
    case 'connecting':
      return 'info'
    case 'disconnected':
      return 'warning'
    case 'error':
      return 'danger'
    default:
      return 'default'
  }
}

function connectionStatusText(status?: string): string {
  const key = String(status || '').toLowerCase()
  if (key === 'connected') return t('registClient.connected')
  if (key === 'disconnected') return t('registClient.disconnected')
  if (key === 'connecting') return t('registClient.connecting')
  if (key === 'error') return t('registClient.error')
  return status || '-'
}

const columns = computed<RsGridColumn<TunnelClient>[]>(() => [
  {
    key: 'clientName',
    title: t('table.clientName'),
    minWidth: 140,
    ellipsis: true,
    filterable: true,
    render: (row) => h('span', { class: 'regist-client-list__name' }, row.clientName || '-'),
  },
  {
    key: 'connectionStatus',
    title: t('table.connectionStatus'),
    width: 100,
    align: 'center',
    render: (row) =>
      h(RsTag, { variant: connectionStatusVariant(row.connectionStatus), size: 'sm' }, () =>
        connectionStatusText(row.connectionStatus),
      ),
  },
  {
    key: 'authenticated',
    title: t('table.authenticated'),
    width: 100,
    align: 'center',
    render: (row) =>
      h(
        RsTag,
        { variant: row.authenticated ? 'success' : 'default', size: 'sm' },
        () => (row.authenticated ? t('registClient.authenticated') : t('registClient.unauthenticated')),
      ),
  },
  {
    key: 'serverAddress',
    title: t('table.serverAddress'),
    width: 160,
    ellipsis: true,
    filterable: true,
    formatter: (_value, row) => `${row.serverAddress}:${row.serverPort}`,
  },
  {
    key: 'clientIpAddress',
    title: t('table.clientIp'),
    width: 128,
    ellipsis: true,
    filterable: true,
    formatter: (value) => (value ? String(value) : '-'),
  },
  {
    key: 'serviceCount',
    title: t('table.serviceCount'),
    width: 88,
    align: 'center',
    render: (row) =>
      h(RsTag, { variant: 'info', size: 'sm' }, () => String(row.serviceCount || 0)),
  },
  {
    key: 'tunnelClientId',
    title: t('table.clientId'),
    width: 168,
    ellipsis: true,
    filterable: true,
  },
  {
    key: 'lastHeartbeat',
    title: t('table.lastHeartbeat'),
    width: 160,
    ellipsis: true,
    formatter: (value) => (value ? formatDate(value as string, 'YYYY-MM-DD HH:mm:ss') : '-'),
  },
  {
    key: 'clientVersion',
    title: t('table.clientVersion'),
    width: 110,
    ellipsis: true,
    formatter: (value) => (value ? String(value) : '-'),
  },
  {
    key: 'operatingSystem',
    title: t('table.operatingSystem'),
    width: 120,
    ellipsis: true,
    formatter: (value) => (value ? String(value) : '-'),
  },
  {
    key: 'clientMacAddress',
    title: t('table.clientMac'),
    width: 140,
    ellipsis: true,
    formatter: (value) => (value ? String(value) : '-'),
  },
  {
    key: 'tunnelServerId',
    title: t('table.serverId'),
    width: 148,
    ellipsis: true,
    filterable: true,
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

const loadClientList = async () => {
  loading.value = true
  try {
    const response: JsonDataObj = await getRegisteredClients(props.tunnelServerId || '')
    if (response.oK && response.bizData) {
      const bizData = JSON.parse(response.bizData)
      clientList.value = Array.isArray(bizData) ? bizData : []
    } else {
      clientList.value = []
    }
  } catch {
    clientList.value = []
  } finally {
    loading.value = false
  }
}

const handleToolbarClick = async (key: string) => {
  if (key === 'refresh') {
    await loadClientList()
  }
}

const handleMenuClick = async ({ key }: { key: string }) => {
  if (key === 'refresh') {
    await loadClientList()
  }
}

onMounted(() => {
  loadClientList()
})

watch(
  () => props.tunnelServerId,
  () => {
    loadClientList()
  },
)

defineExpose({
  loadClientList,
  refresh: loadClientList,
})
</script>

<style scoped lang="scss">
.regist-client-list {
  box-sizing: border-box;
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  padding: 0 2px;
}

.regist-client-list__grid {
  box-sizing: border-box;
  flex: 1 1 auto;
  width: 100%;
  min-height: 0;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.regist-client-list__name {
  font-weight: 600;
  color: var(--rs-color-text, inherit);
}
</style>
