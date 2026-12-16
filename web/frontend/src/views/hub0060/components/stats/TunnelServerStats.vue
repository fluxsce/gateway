<template>
  <div class="tunnel-server-stats">
    <div
      v-for="item in summaryItems"
      :key="item.key"
      class="tunnel-server-stats__item"
      :data-tone="item.tone"
    >
      <div class="tunnel-server-stats__icon">
        <RsIcon :name="item.icon" :size="14" />
      </div>
      <div class="tunnel-server-stats__meta">
        <div class="tunnel-server-stats__value">{{ item.value }}</div>
        <div class="tunnel-server-stats__label">{{ item.label }}</div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useModuleI18n } from '@/hooks/useModuleI18n'
import { RsIcon } from '@/ui'
import { computed } from 'vue'
import type { TunnelServerStats } from '../../types/index'

defineOptions({
  name: 'TunnelServerStats',
})

const { t } = useModuleI18n('hub0060')

interface Props {
  statistics: TunnelServerStats
}

const props = defineProps<Props>()

const summaryItems = computed(() => [
  {
    key: 'total',
    tone: 'primary',
    icon: 'server',
    value: props.statistics.totalServers || 0,
    label: t('stats.totalServers'),
  },
  {
    key: 'running',
    tone: 'success',
    icon: 'play',
    value: props.statistics.runningServers || 0,
    label: t('stats.runningServers'),
  },
  {
    key: 'stopped',
    tone: 'warning',
    icon: 'square',
    value: props.statistics.stoppedServers || 0,
    label: t('stats.stoppedServers'),
  },
  {
    key: 'error',
    tone: 'danger',
    icon: 'circle-alert',
    value: props.statistics.errorServers || 0,
    label: t('stats.errorServers'),
  },
  {
    key: 'clients',
    tone: 'info',
    icon: 'users',
    value: props.statistics.totalClients || 0,
    label: t('stats.totalClients'),
  },
  {
    key: 'connections',
    tone: 'neutral',
    icon: 'link',
    value: props.statistics.totalConnections || 0,
    label: t('stats.totalConnections'),
  },
])
</script>

<style scoped lang="scss">
.tunnel-server-stats {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
  padding: 4px 0 8px;
}

.tunnel-server-stats__item {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 8px 10px;
  border: 1px solid var(--rs-border, rgba(0, 0, 0, 0.08));
  border-radius: 8px;
  background: var(--rs-bg, #fff);
}

.tunnel-server-stats__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  width: 28px;
  height: 28px;
  border-radius: 7px;
  color: var(--rs-color-primary, #722ed1);
  background: color-mix(in srgb, var(--rs-color-primary, #722ed1) 12%, transparent);
}

.tunnel-server-stats__item[data-tone='success'] .tunnel-server-stats__icon {
  color: #389e0d;
  background: rgba(82, 196, 26, 0.12);
}

.tunnel-server-stats__item[data-tone='warning'] .tunnel-server-stats__icon {
  color: #d48806;
  background: rgba(250, 173, 20, 0.14);
}

.tunnel-server-stats__item[data-tone='danger'] .tunnel-server-stats__icon {
  color: #cf1322;
  background: rgba(255, 77, 79, 0.12);
}

.tunnel-server-stats__item[data-tone='info'] .tunnel-server-stats__icon {
  color: #0958d9;
  background: rgba(24, 144, 255, 0.12);
}

.tunnel-server-stats__item[data-tone='neutral'] .tunnel-server-stats__icon {
  color: #595959;
  background: rgba(0, 0, 0, 0.06);
}

.tunnel-server-stats__meta {
  min-width: 0;
}

.tunnel-server-stats__value {
  font-size: 16px;
  font-weight: 700;
  line-height: 1.1;
  color: var(--rs-text, inherit);
}

.tunnel-server-stats__label {
  margin-top: 2px;
  font-size: 11px;
  color: var(--rs-muted, var(--n-text-color-2, #8c8c8c));
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

@media (max-width: 1280px) {
  .tunnel-server-stats {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
</style>
