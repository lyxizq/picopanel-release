<template>
  <!-- 资产统计三饼（2026-12-03）：存款人/类型/方式 在存本金占比，弹层内展示。
       独立组件而非页面内 useChart——容器在弹层里，页面挂载时 ref 还是 null，
       必须在本组件挂载（v-if 随弹层打开）时才能 init（NetTrafficChart 同款口径） -->
  <div>
    <div v-show="hasChartData" class="pie-grid">
      <div class="pie-cell">
        <div class="pie-title">{{ $t('finance.byDepositor') }}</div>
        <div ref="pieDepositorEl" class="pie-box" />
      </div>
      <div class="pie-cell">
        <div class="pie-title">{{ $t('finance.byTypeChart') }}</div>
        <div ref="pieTypeEl" class="pie-box" />
      </div>
      <div class="pie-cell">
        <div class="pie-title">{{ $t('finance.byMethod') }}</div>
        <div ref="pieMethodEl" class="pie-box" />
      </div>
    </div>
    <div v-if="!hasChartData" class="pies-empty">{{ $t('finance.chartEmpty') }}</div>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useChart } from '../composables/useChart.js'
import { CHART_COLORS, ink, tooltipStyle } from '../utils/chartTheme.js'
import { theme } from '../utils/theme.js'
import { useI18n } from 'vue-i18n'
import { registerPageMessages, lang } from '../i18n'
import pageMsgs from '../i18n/pages/finance.js'

registerPageMessages(pageMsgs)
const { t: tr } = useI18n()

// breakdown：{ by_depositor, by_type, by_method } 三组行（name/total/count）
const props = defineProps({ breakdown: { type: Object, required: true } })

const pieDepositorEl = ref(null)
const pieTypeEl = ref(null)
const pieMethodEl = ref(null)
const DIM_KEY = { depositor: 'by_depositor', type: 'by_type', method: 'by_method' }
const hasChartData = computed(() => {
  const b = props.breakdown || {}
  return (b.by_depositor?.length || 0) + (b.by_type?.length || 0) + (b.by_method?.length || 0) > 0
})
// Tooltip 按 HTML 渲染，用户输入（存款人/类型）必须转义防 XSS
function escHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))
}
function dimLabel(name, dim) {
  if (!name) return tr('finance.unfiled')
  if (dim === 'method') return name === 'paper' ? tr('finance.methodPaper') : tr('finance.methodOnline')
  return name
}
// 饼图渲染工厂：三张共用同一 option 骨架（环形、图例底部、悬浮带金额+笔数+占比）
function makePieRender(elRef, dim) {
  return useChart(elRef, (chart) => {
    const rows = props.breakdown[DIM_KEY[dim]] || []
    if (!rows.length) return
    const INK = ink()
    const tip = tooltipStyle()
    chart.setOption({
      backgroundColor: 'transparent',
      tooltip: {
        trigger: 'item',
        backgroundColor: tip.backgroundColor,
        borderColor: tip.borderColor,
        textStyle: tip.textStyle,
        formatter: (p) => `<b>${escHtml(p.name)}</b><br/>¥${fmtMoney(p.value)} · ${tr('finance.countUnit', { n: p.data.count })}（${p.percent}%）`,
      },
      legend: { bottom: 0, icon: 'circle', itemWidth: 8, itemHeight: 8, textStyle: { color: INK.text, fontSize: 10 } },
      series: [{
        type: 'pie',
        radius: ['38%', '62%'],
        center: ['50%', '42%'],
        label: { show: false },
        data: rows.map((r, i) => ({
          name: dimLabel(r.name, dim),
          value: r.total,
          count: r.count,
          itemStyle: { color: CHART_COLORS[i % CHART_COLORS.length] },
        })),
      }],
    }, true)
  })
}
const renderDepositorPie = makePieRender(pieDepositorEl, 'depositor')
const renderTypePie = makePieRender(pieTypeEl, 'type')
const renderMethodPie = makePieRender(pieMethodEl, 'method')
watch([() => props.breakdown, theme, lang], () => {
  renderDepositorPie()
  renderTypePie()
  renderMethodPie()
})

// 千分符（与 DepositView 同口径；组件独立后自带一份）
function fmtMoney(v) {
  const n = Number(v) || 0
  return n.toLocaleString('en-US', { maximumFractionDigits: 2 })
}
</script>

<style scoped>
.pie-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}
.pie-cell {
  min-width: 0;
}
.pie-title {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  text-align: center;
  margin-bottom: 2px;
}
.pie-box {
  width: 100%;
  height: 210px;
}
.pies-empty {
  padding: 32px 0;
  text-align: center;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
@media (max-width: 768px) {
  .pie-grid {
    grid-template-columns: 1fr;
  }
}
</style>
