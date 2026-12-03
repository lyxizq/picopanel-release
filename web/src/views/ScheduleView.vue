<template>
  <!-- 日程提醒壳页（2026-12-03）：提醒事项 | 用药提醒 | 日历 三标签。
       按当前用户权限动态显隐标签（成员仅见被授权的提醒/用药，日历管理员专属）；
       子页懒挂载（首次切入才渲染、之后常驻保状态）；tab 同步到 ?tab=（旧地址
       /console/meds、/console/calendar 与主页统计卡直达不断）。 -->
  <div class="schedule-shell">
    <el-tabs v-model="tab" class="schedule-tabs">
      <el-tab-pane v-if="canReminders" :label="$t('routes.remindersTab')" name="reminders">
        <ReminderView v-if="visited.reminders" />
      </el-tab-pane>
      <el-tab-pane v-if="canMeds" :label="$t('routes.meds')" name="meds">
        <MedView v-if="visited.meds" />
      </el-tab-pane>
      <el-tab-pane v-if="canCalendar" :label="$t('routes.calendar')" name="calendar">
        <CalendarView v-if="visited.calendar" />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup>
defineOptions({ name: 'ScheduleView' })
import { computed, onActivated, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, getRole } from '../api/index.js'
import { hasPerm } from '../utils/perms.js'
import ReminderView from './ReminderView.vue'
import MedView from './MedView.vue'
import CalendarView from './CalendarView.vue'

const route = useRoute()
const router = useRouter()

const canReminders = computed(() => hasPerm('reminders'))
const canMeds = computed(() => hasPerm('meds'))
const canCalendar = computed(() => getRole() !== 'user')
const allowedTabs = computed(() => [
  ...(canReminders.value ? ['reminders'] : []),
  ...(canMeds.value ? ['meds'] : []),
  ...(canCalendar.value ? ['calendar'] : []),
])

function resolveTab(q) {
  const list = allowedTabs.value
  if (!list.length) return ''
  if (q?.tab && list.includes(q.tab)) return q.tab
  if (q?.view === 'member' && list.includes('reminders')) return 'reminders'
  return list[0]
}

const initTab = resolveTab(route.query)
const tab = ref(initTab)
const visited = reactive(initTab ? { [initTab]: true } : {})

// 进「提醒事项」标签即把消息中心对应未读提醒标已读（原在 Layout 点菜单触发，
// 并入三标签壳后改由激活 reminders tab 触发，避免只开了 meds 的成员误打接口）
let lastMarkedAt = 0
function markReminderRead() {
  if (tab.value !== 'reminders' || !canReminders.value || !hasPerm('messages')) return
  const now = Date.now()
  if (now - lastMarkedAt < 1000) return
  lastMarkedAt = now
  api.post('/messages/read-all?type=reminder')
    .then(() => window.dispatchEvent(new Event('messages-changed')))
    .catch(() => {})
}

// tab → 地址栏 query（守卫当前路由路径，防止 keep-alive 后台实例改写其他页 query）
watch(tab, (v) => {
  if (!v) return
  visited[v] = true
  if (v === 'reminders') markReminderRead()
  if (route.path !== '/console/reminders') return
  const q = { ...route.query }
  if (v !== 'reminders') delete q.view
  if (v === allowedTabs.value[0] && v === 'reminders') delete q.tab
  else q.tab = v
  if (q.tab !== route.query.tab || q.view !== route.query.view) {
    router.replace({ query: q }).catch(() => {})
  }
})

// 地址栏显式带 ?tab= 或 ?view=member 时反向同步（顶栏标签回切不带 query 时保留用户当前子标签）
watch(() => [route.query.tab, route.query.view], () => {
  if (route.path !== '/console/reminders') return
  const qTab = route.query.tab
  if (qTab && allowedTabs.value.includes(qTab)) {
    if (qTab !== tab.value) tab.value = qTab
  } else if (route.query.view === 'member' && canReminders.value && tab.value !== 'reminders') {
    tab.value = 'reminders'
  }
})

onMounted(markReminderRead)
onActivated(markReminderRead)
</script>

<style scoped>
.schedule-shell {
  display: flex;
  flex-direction: column;
  padding: 2px 12px;
}
.schedule-tabs :deep(.el-tabs__header) {
  margin-bottom: 12px;
}
/* Element Plus 默认 overflow:hidden 会破坏 ReminderView 左栏 position:sticky */
.schedule-tabs :deep(.el-tabs__content) {
  overflow: visible;
}
/* 日历子页原按独立页 calc(100vh - 130px) 撑满，并入标签壳后扣掉标签栏高度防双滚动条 */
.schedule-tabs :deep(.cal-page) {
  height: calc(100vh - 180px);
}
@media (max-width: 768px) {
  .schedule-shell {
    padding: 0 2px;
  }
  .schedule-tabs :deep(.cal-page) {
    height: auto;
    min-height: calc(100vh - 180px);
  }
}
</style>
