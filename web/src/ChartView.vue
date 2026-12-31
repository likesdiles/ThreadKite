<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { init, use, type ECharts } from 'echarts/core'
import { LineChart, BarChart, PieChart, ScatterChart } from 'echarts/charts'
import {
  GridComponent,
  LegendComponent,
  TooltipComponent,
  DataZoomComponent,
} from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
use([
  LineChart,
  BarChart,
  PieChart,
  ScatterChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  DataZoomComponent,
  CanvasRenderer,
])

const props = defineProps<{ raw: string; kind: string }>()
const emit = defineEmits<{ failed: [] }>()
const el = ref<HTMLElement>()
const title = ref('')
let chart: ECharts | undefined
let observer: ResizeObserver | undefined
const label = (v: unknown) =>
  typeof v === 'string' || typeof v === 'number' ? String(v).slice(0, 120) : ''
const number = (v: unknown) => {
  if (v === null) return null
  if ((typeof v !== 'number' && typeof v !== 'string') || !Number.isFinite(Number(v))) throw Error()
  return Number(v)
}
// Translate only data and labels. Never forward formatter code, graphic
// resources, links or arbitrary option objects to the chart engine.
function draw() {
  try {
    if (!el.value || !el.value.clientWidth) return
    if (props.raw.length > 250000) throw Error()
    const input = JSON.parse(props.raw)
    const plot = props.kind === 'plotly'
    const list = plot ? (input.data ?? input) : input.series
    const series = Array.isArray(list) ? list : [list]
    if (!series.length || series.length > 12) throw Error()
    title.value = label(
      input.title?.text ?? input.title ?? input.layout?.title?.text ?? input.layout?.title,
    )
    const labels = plot ? series[0].x : (input.xAxis?.[0] ?? input.xAxis)?.data
    const pie = series[0].type === 'pie'
    // Numeric x coordinates keep their spacing. Categorical data must
    // align across traces or it would be plotted under the wrong label.
    const numericX =
      plot && Array.isArray(labels) && labels.every((x: unknown) => typeof x === 'number')
    const paired = !plot && Array.isArray(series[0].data?.[0]?.value ?? series[0].data?.[0])
    let points = 0
    const data = series.map((s) => {
      const type =
        plot && (!s.type || (s.type === 'scatter' && s.mode?.includes('lines'))) ? 'line' : s.type
      if (!['line', 'bar', 'scatter', 'pie'].includes(type) || (type === 'pie') !== pie)
        throw Error()
      const values = plot ? (s.y ?? s.values) : s.data
      if (!Array.isArray(values) || (points += values.length) > 10000 || !values.length)
        throw Error()
      if (!pie && plot && (s.x !== undefined || labels !== undefined)) {
        if (!Array.isArray(s.x) || s.x.length !== values.length || !Array.isArray(labels))
          throw Error()
        if (
          !numericX &&
          (s.x.length !== labels.length || s.x.some((v: unknown, i: number) => v !== labels[i]))
        )
          throw Error()
      }
      return {
        type,
        name: label(s.name),
        smooth: s.smooth === true,
        data: values.map((point: unknown, i: number) => {
          const obj = point as { value?: unknown; name?: string } | null
          const value = obj?.value ?? point
          if (pie) return { name: label(obj?.name ?? s.labels?.[i] ?? i + 1), value: number(value) }
          if (Array.isArray(value)) return [number(value[0]), number(value[1])]
          if (numericX) return [number(s.x[i]), number(value)]
          return number(value)
        }),
      }
    })
    const ink = getComputedStyle(el.value).color
    chart ??= init(el.value, undefined, { renderer: 'canvas' })
    chart.setOption(
      {
        animation: false,
        color: ['#6267ee', '#159c87', '#dd8a35', '#b65687', '#4687b7'],
        textStyle: { color: ink },
        tooltip: { trigger: pie ? 'item' : 'axis', renderMode: 'richText', confine: true },
        legend: {
          type: 'scroll',
          show: pie || data.length > 1,
          bottom: 0,
          textStyle: { color: ink },
        },
        ...(!pie
          ? {
              grid: { left: 10, right: 18, top: 22, bottom: 42, containLabel: true },
              xAxis:
                numericX || (paired && !Array.isArray(labels))
                  ? { type: 'value' }
                  : {
                      type: 'category',
                      data: Array.isArray(labels)
                        ? labels.map(label)
                        : Array.from(
                            { length: Math.max(...data.map((s) => s.data.length)) },
                            (_, i) => String(i + 1),
                          ),
                    },
              yAxis: { type: 'value' },
              dataZoom: [{ type: 'inside', filterMode: 'none' }],
            }
          : {}),
        series: data,
      },
      true,
    )
  } catch {
    emit('failed')
  }
}
onMounted(() => {
  observer = new ResizeObserver(() => (chart ? chart.resize() : draw()))
  observer.observe(el.value!)
  draw()
})
watch(() => props.raw, draw)
onUnmounted(() => {
  observer?.disconnect()
  chart?.dispose()
})
</script>
<template>
  <figure class="chart-figure">
    <figcaption v-if="title">{{ title }}</figcaption>
    <div ref="el" role="img" :aria-label="title || '交互图表'" />
  </figure>
</template>
<style scoped>
.chart-figure {
  margin: 0;
  background: var(--paper);
  padding: 10px 6px;
  color: var(--ink);
}
.chart-figure figcaption {
  font-weight: 600;
  padding-left: 10px;
}
.chart-figure > div {
  height: clamp(226px, 42vh, 390px);
  width: 100%;
}
</style>
