<template>
  <!-- 资产管理壳页（2026-12-03）：房屋 | 存款 双标签。子页懒挂载（首次进入才
       渲染、之后常驻保状态）；tab 同步到 ?tab= 查询参数（/console/houses 重定向
       落 house tab，租约/收租推送直达链接不断）；高度链：壳给视口高度，子页
       ：deep 拉满（HouseView 原视口 calc 在嵌套下不适用） -->
  <div class="finance-shell">
    <el-tabs v-model="tab" class="finance-tabs">
      <el-tab-pane :label="$t('finance.tabHouse')" name="house">
        <HouseView v-if="visited.house" />
      </el-tab-pane>
      <el-tab-pane :label="$t('finance.tabDeposit')" name="deposit">
        <DepositView v-if="visited.deposit" />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup>
defineOptions({ name: 'FinanceView' })
import { reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { registerPageMessages } from '../i18n'
import pageMsgs from '../i18n/pages/finance.js'
import HouseView from './HouseView.vue'
import DepositView from './DepositView.vue'

registerPageMessages(pageMsgs)

const route = useRoute()
const router = useRouter()

const validTabs = ['house', 'deposit']
const initTab = validTabs.includes(route.query.tab) ? route.query.tab : 'deposit'
const tab = ref(initTab)
const visited = reactive({ [initTab]: true })

// tab → 地址栏 query（守卫当前路由，防 keep-alive 后台实例污染其他页）；地址栏显式 ?tab= 反向同步
watch(tab, (v) => {
  visited[v] = true
  if (route.path !== '/console/finance') return
  if (route.query.tab !== v) router.replace({ query: { ...route.query, tab: v } }).catch(() => {})
})
watch(() => route.query.tab, (v) => {
  if (route.path !== '/console/finance') return
  if (validTabs.includes(v) && v !== tab.value) tab.value = v
})
</script>

<style scoped>
.finance-shell {
  height: calc(100vh - 175px);
  padding: 0 14px 12px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
}
.finance-tabs {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.finance-tabs :deep(.el-tabs__content) {
  flex: 1;
  min-height: 0;
}
.finance-tabs :deep(.el-tab-pane) {
  height: 100%;
}
/* 子页拉满标签内容区（HouseView 原视口 calc 在嵌套下不适用） */
.finance-tabs :deep(.house-page),
.finance-tabs :deep(.fin-page) {
  height: 100%;
}
</style>
