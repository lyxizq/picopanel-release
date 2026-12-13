import { init, use } from 'echarts/core'
import { BarChart, LineChart, PieChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { onBeforeUnmount, onMounted } from 'vue'

// 按需注册：时间序列折线（全站主口径）+ 柱状（和风用量逐小时堆叠柱，3）+
// 饼图（资产统计三饼，2026-12-03）。
// 比全量 import * 少 ~1MB 进包体。新图表类型/组件在这里补登记。
use([BarChart, LineChart, PieChart, GridComponent, TooltipComponent, LegendComponent, CanvasRenderer])

// ECharts 实例生命周期管理：初始化、ResizeObserver 自适应、卸载时 dispose。
// 返回 render(chart => option)，组件内 watch 数据变化调用即可（挂载前调用会被忽略）。
export function useChart(containerRef, renderFn) {
  let chart = null
  let ro = null

  const render = () => {
    if (chart) renderFn(chart)
  }

  onMounted(() => {
    chart = init(containerRef.value)
    // resize 合帧（2026-11-06 性能批）：拖拽窗口/收侧栏时 RO 每帧触发，逐帧全量
    // relayout 卡顿——合并到 rAF 一帧只 resize 一次，多图页面（总览 6 卡/HA/详情弹层）受益
    let resizePending = false
    ro = new ResizeObserver(() => {
      if (!chart || resizePending) return
      resizePending = true
      requestAnimationFrame(() => {
        resizePending = false
        if (chart) chart.resize()
      })
    })
    ro.observe(containerRef.value)
    render()
  })

  onBeforeUnmount(() => {
    if (ro) ro.disconnect()
    if (chart) chart.dispose()
    chart = null
  })

  return render
}
