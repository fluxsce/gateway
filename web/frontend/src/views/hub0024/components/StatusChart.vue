<template>
  <div class="status-chart">
    <div class="status-chart__donut">
      <div ref="chartRef" class="status-chart__canvas" />
      <div class="status-chart__center">
        <strong>{{ total }}</strong>
        <span>{{ total === 0 ? t('chart.empty') : t('chart.total') }}</span>
      </div>
    </div>
    <div class="status-chart__stats">
      <div class="stat" :style="{ '--accent': workerColor }">
        <div class="stat__head">
          <span>{{ t('summary.workers') }}</span>
        </div>
        <strong>{{ summary.workers || 0 }}</strong>
        <div class="stat__meta">
          <span class="stat__note">{{ t('chart.process') }}</span>
        </div>
      </div>
      <div
        v-for="item in items"
        :key="item.key"
        class="stat"
        :style="{ '--accent': item.color }"
      >
        <div class="stat__head">
          <span>{{ item.name }}</span>
          <span class="stat__pct">{{ item.share }}%</span>
        </div>
        <strong>{{ item.value }}</strong>
        <div class="stat__meta">
          <div class="stat__track">
            <div class="stat__fill" :style="{ width: `${item.share}%` }" />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { useModuleI18n } from '@/hooks/useModuleI18n'
import { HUB_ECHARTS_TOOLTIP_CLASS } from '@/views/hub0000/components/metrics/echartsTooltip'
import { PieChart } from 'echarts/charts'
import { TooltipComponent } from 'echarts/components'
import * as echarts from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import '@/views/hub0000/components/metrics/echartsTooltip.css'

echarts.use([PieChart, TooltipComponent, CanvasRenderer])

interface ForwardSummary {
  workers: number
  pending: number
  running: number
  done: number
  failed: number
}

const props = defineProps<{ summary: ForwardSummary }>()
const { t } = useModuleI18n('hub0024')
const chartRef = ref<HTMLElement | null>(null)
let chart: echarts.ECharts | null = null
let resizeObserver: ResizeObserver | null = null

const cssColor = (name: string, fallback: string) => {
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return value || fallback
}

const workerColor = computed(() => cssColor('--g-primary', '#7c3aed'))

const items = computed(() => {
  const pending = props.summary.pending || 0
  const running = props.summary.running || 0
  const done = props.summary.done || 0
  const failed = props.summary.failed || 0
  const sum = pending + running + done + failed
  const shareOf = (value: number) => (sum === 0 ? 0 : Math.round((value / sum) * 100))
  return [
    { key: 'pending', name: t('status.pending'), value: pending, share: shareOf(pending), color: cssColor('--g-warning', '#f59e0b') },
    { key: 'running', name: t('status.running'), value: running, share: shareOf(running), color: cssColor('--g-info', '#3b82f6') },
    { key: 'done', name: t('status.done'), value: done, share: shareOf(done), color: cssColor('--g-success', '#10b981') },
    { key: 'failed', name: t('status.failed'), value: failed, share: shareOf(failed), color: cssColor('--g-error', '#ef4444') },
  ]
})

const total = computed(() => items.value.reduce((sum, item) => sum + item.value, 0))

const renderChart = () => {
  if (!chart) return
  const sum = total.value
  const emptyName = t('chart.empty')
  const surface = cssColor('--g-bg-primary', '#ffffff')
  const muted = cssColor('--g-border-secondary', '#d1d5db')
  const active = items.value.filter((item) => item.value > 0)
  chart.setOption(
    {
      animationDuration: 280,
      tooltip: {
        trigger: 'item',
        appendTo: 'body',
        confine: true,
        className: HUB_ECHARTS_TOOLTIP_CLASS,
        formatter: (raw: { name?: string; value?: number }) => {
          if (!raw?.name || raw.name === emptyName) return emptyName
          return `${raw.name}: ${raw.value ?? 0}`
        },
      },
      series: [
        {
          type: 'pie',
          radius: ['68%', '86%'],
          center: ['50%', '50%'],
          padAngle: active.length > 1 ? 3 : 0,
          label: { show: false },
          labelLine: { show: false },
          emphasis: { scale: false },
          itemStyle: { borderColor: surface, borderWidth: active.length > 1 ? 2 : 0, borderRadius: 4 },
          data:
            sum === 0
              ? [{ name: emptyName, value: 1, itemStyle: { color: muted, borderWidth: 0, borderRadius: 0 } }]
              : items.value.map((item) => ({
                  name: item.name,
                  value: item.value,
                  itemStyle: { color: item.color },
                })),
        },
      ],
    },
    true,
  )
}

const handleResize = () => {
  chart?.resize()
}

onMounted(() => {
  if (!chartRef.value) return
  chart = echarts.init(chartRef.value)
  resizeObserver = new ResizeObserver(() => handleResize())
  resizeObserver.observe(chartRef.value)
  window.addEventListener('resize', handleResize)
  renderChart()
})

watch(items, () => renderChart())

onUnmounted(() => {
  window.removeEventListener('resize', handleResize)
  resizeObserver?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<style lang="scss" scoped>
.status-chart {
  display: grid;
  grid-template-columns: 132px minmax(0, 1fr);
  gap: 8px 16px;
  align-items: center;
  box-sizing: border-box;
  min-height: 132px;
  padding: 12px 16px;
  background: var(--g-bg-primary, var(--rs-surface));
  border-bottom: 1px solid var(--g-border-primary, var(--rs-border));
}

.status-chart__donut {
  position: relative;
  width: 120px;
  height: 120px;
  margin: 0 auto;
}

.status-chart__canvas,
.status-chart__center {
  position: absolute;
  inset: 0;
}

.status-chart__center {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.status-chart__center strong {
  color: var(--g-text-primary, var(--rs-text));
  font-size: 22px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  line-height: 1.1;
}

.status-chart__center span {
  margin-top: 2px;
  color: var(--g-text-tertiary, var(--g-text-secondary));
  font-size: 12px;
  line-height: 1.2;
}

.status-chart__stats {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 10px;
  min-width: 0;
}

.stat {
  position: relative;
  min-width: 0;
  padding: 10px 12px 10px 14px;
  background: var(--g-bg-secondary, var(--rs-surface-muted));
  border-radius: 6px;
  overflow: hidden;
}

.stat::before {
  content: '';
  position: absolute;
  left: 0;
  top: 10px;
  bottom: 10px;
  width: 3px;
  border-radius: 2px;
  background: var(--accent, var(--g-primary));
}

.stat__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--g-text-secondary, var(--rs-text-secondary));
  font-size: 12px;
  line-height: 1.2;
}

.stat__head span:first-child {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.stat__pct {
  flex: 0 0 auto;
  font-variant-numeric: tabular-nums;
}

.stat > strong {
  display: block;
  margin: 6px 0 8px;
  color: var(--g-text-primary, var(--rs-text));
  font-size: 22px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  line-height: 1;
}

.stat__meta {
  min-height: 16px;
  display: flex;
  align-items: center;
}

.stat__note {
  color: var(--g-text-tertiary, var(--g-text-secondary));
  font-size: 12px;
  line-height: 1.2;
}

.stat__track {
  width: 100%;
  height: 4px;
  border-radius: 99px;
  background: var(--g-border-primary, var(--rs-border));
  overflow: hidden;
}

.stat__fill {
  height: 100%;
  border-radius: inherit;
  background: var(--accent, var(--g-primary));
}

@media (max-width: 1100px) {
  .status-chart {
    grid-template-columns: 1fr;
    justify-items: center;
  }

  .status-chart__stats {
    width: 100%;
    grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  }
}
</style>
