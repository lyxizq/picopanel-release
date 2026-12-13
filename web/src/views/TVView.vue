<template>
  <!-- 影音壳页（2026-12-03）：追剧 | B站追更 | PT 站点 三标签。
       子页懒挂载（首次切入渲染、之后常驻保状态）；tab 与 ?tab= 双向同步
       （兼容主页 PT/追剧卡及旧地址 /console/pt 重定向）。 -->
  <div class="tv-tabs">
    <el-tabs v-model="pageTab" class="tv-tabs-bar">
      <el-tab-pane :label="$t('tv.tabTv')" name="tv">
        <TvFollowPane v-if="visited.tv" />
      </el-tab-pane>
      <el-tab-pane :label="$t('tv.tabBili')" name="bili">
        <BiliFollowView v-if="visited.bili" />
      </el-tab-pane>
      <el-tab-pane :label="$t('tv.tabPt')" name="pt">
        <PtView v-if="visited.pt" />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup>
defineOptions({ name: 'TVView' })
import { reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import TvFollowPane from './TvFollowPane.vue'
import BiliFollowView from './BiliFollowView.vue'
import PtView from './PtView.vue'
import { registerPageMessages } from '../i18n'
import pageMsgs from '../i18n/pages/tv.js'

registerPageMessages(pageMsgs)

const route = useRoute()
const router = useRouter()
const validTabs = ['tv', 'bili', 'pt']
const initTab = validTabs.includes(route.query.tab) ? route.query.tab : 'tv'
const pageTab = ref(initTab)
const visited = reactive({ [initTab]: true })

// tab → 地址栏 query（守卫当前路径，防 keep-alive 后台实例污染其他页 query）
watch(pageTab, (v) => {
  visited[v] = true
  if (route.path !== '/console/tv') return
  const q = { ...route.query }
  if (v === 'tv') delete q.tab
  else q.tab = v
  if (q.tab !== route.query.tab) router.replace({ query: q }).catch(() => {})
})
// 地址栏显式带 ?tab= 时反向同步（顶栏标签回切不带 query 时保留用户当前子标签）
watch(() => route.query.tab, (v) => {
  if (route.path !== '/console/tv') return
  if (validTabs.includes(v) && v !== pageTab.value) pageTab.value = v
})
</script>

<style scoped>
.tv-tabs {
  display: flex;
  flex-direction: column;
  padding: 2px 12px;
}
.tv-tabs-bar :deep(.el-tabs__header) {
  margin-bottom: 14px;
}
@media (max-width: 768px) {
  .tv-tabs {
    padding: 0 2px;
  }
}
</style>
