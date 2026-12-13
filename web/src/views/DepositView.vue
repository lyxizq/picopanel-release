<template>
  <!-- 资产管理（2026-12-01 定存收窄版）：单列定存清单页——顶部四统计卡 +
       定存卡片列表（在存在前按到期日升序，已结清沉底留档灰显）。
       金额/存期/年利率录入，利息与到期本息实时预览（单利）；到期前 10 日推送提醒。
       弹层一律 append-to-body（玻璃主题 .main backdrop-filter 会吃 fixed 锚点） -->
  <div class="fin-page" :class="{ mobile: isMobile }">
    <div class="fin-head">
      <h2 class="fin-title">{{ $t('finance.tabDeposit') }}</h2>
      <el-button type="primary" size="small" :icon="Plus" @click="openDlg()">{{ $t('finance.addDeposit') }}</el-button>
    </div>

    <div class="stat-grid">
      <button type="button" class="stat-card stat-btn" :title="$t('finance.chartCardHint')" @click="chartDlg.open = true">
        <div class="stat-label">{{ $t('finance.statPrincipal') }}</div>
        <div class="stat-value">¥{{ fmtMoney(stats.active_principal) }}</div>
        <div class="stat-sub">{{ tr('finance.countUnit', { n: stats.active_count || 0 }) }}</div>
      </button>
      <div class="stat-card">
        <div class="stat-label">{{ $t('finance.statInterest') }}</div>
        <div class="stat-value">¥{{ fmtMoney(stats.active_interest) }}</div>
      </div>
      <div class="stat-card" :class="{ warn: (stats.due_soon || 0) > 0 }" :title="$t('finance.dueSoonHint')">
        <div class="stat-label">{{ $t('finance.statDueSoon') }}</div>
        <div class="stat-value">{{ stats.due_soon || 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">{{ $t('finance.statSettled') }}</div>
        <div class="stat-value">{{ stats.settled_count || 0 }}</div>
      </div>
    </div>

    <!-- 明细过滤（2026-12-03 用户追加）：存款人/方式/类型 三重客户端过滤，
         选项由现有数据动态生成；只过滤清单，顶部统计卡与弹层统计图仍为全量口径 -->
    <div v-if="list.length" class="filter-bar">
      <span class="f-label">{{ $t('finance.depositor') }}</span>
      <el-select v-model="filters.depositor" size="small" style="width: 130px" :placeholder="$t('finance.filterAll')" clearable>
        <el-option v-for="v in depositorOpts" :key="v" :value="v" :label="v === '__unset__' ? $t('finance.unfiled') : v" />
      </el-select>
      <span class="f-label">{{ $t('finance.depositMethod') }}</span>
      <el-select v-model="filters.method" size="small" style="width: 130px" :placeholder="$t('finance.filterAll')" clearable>
        <el-option v-for="v in methodOpts" :key="v" :value="v" :label="methodLabel(v)" />
      </el-select>
      <span class="f-label">{{ $t('finance.depositType') }}</span>
      <el-select v-model="filters.type" size="small" style="width: 130px" :placeholder="$t('finance.filterAll')" clearable>
        <el-option v-for="v in typeOpts" :key="v" :value="v" :label="v === '__unset__' ? $t('finance.unfiled') : v" />
      </el-select>
      <el-button v-if="hasFilters" size="small" text :icon="RefreshLeft" @click="resetFilters">{{ $t('finance.filterReset') }}</el-button>
    </div>

    <div class="dep-list">
      <div v-if="!filteredList.length" class="list-empty">{{ hasFilters ? $t('finance.filterEmpty') : $t('finance.depositEmpty') }}</div>
      <div v-for="d in filteredList" :key="d.id" class="dep-card" :class="{ settled: d.status !== 'active' }">
        <div class="dc-head">
          <b class="dc-name">{{ d.name }}</b>
          <el-tag size="small" :type="d.status === 'active' ? 'primary' : 'info'">
            {{ d.status === 'active' ? $t('finance.depActive') : $t('finance.depSettled') }}
          </el-tag>
          <span v-if="d.status === 'active'" class="dc-days" :class="daysCls(d)">{{ daysLabel(d) }}</span>
          <span class="dc-actions">
            <el-button v-if="d.status === 'active'" size="small" type="warning" plain @click="settleDeposit(d)">{{ $t('finance.settle') }}</el-button>
            <el-button size="small" text :icon="EditPen" @click="openDlg(d)" />
            <el-button size="small" text type="danger" :icon="Delete" @click="delDeposit(d)" />
          </span>
        </div>
        <div class="dc-grid">
          <span class="mono">¥{{ fmtMoney(d.principal) }} @ {{ d.rate }}%</span>
          <span>{{ termLabel(d.term_months) }}</span>
          <span v-if="d.depositor">👤 {{ d.depositor }}</span>
          <span v-if="d.deposit_type" class="dc-chip">{{ d.deposit_type }}</span>
          <span v-if="d.deposit_method">{{ $t('finance.' + (d.deposit_method === 'paper' ? 'methodPaper' : 'methodOnline')) }}</span>
          <span>📅 {{ d.start_date }} ~ {{ d.maturity_date }}</span>
          <span>{{ $t('finance.interest') }} <b class="mono">¥{{ fmtMoney(d.interest) }}</b></span>
          <span>{{ $t('finance.maturityValue') }} <b class="mono">¥{{ fmtMoney(d.maturity_value) }}</b></span>
        </div>
        <div v-if="d.notes" class="dc-notes">{{ d.notes }}</div>
      </div>
    </div>

    <!-- 定存编辑弹层：利息/本息随输入实时预览（与服务端同口径单利） -->
    <el-dialog v-model="dlg.open" :title="form.id ? $t('finance.editDeposit') : $t('finance.addDeposit')"
      :width="isMobile ? '94%' : '520px'" append-to-body :close-on-click-modal="false">
      <el-form :model="form" label-width="100px">
        <el-form-item :label="$t('finance.depositName')" required>
          <el-input v-model="form.name" :placeholder="$t('finance.depositNamePh')" maxlength="50" />
        </el-form-item>
        <el-form-item :label="$t('finance.depositor')">
          <el-input v-model="form.depositor" :placeholder="$t('finance.depositorPh')" maxlength="50" />
        </el-form-item>
        <el-form-item :label="$t('finance.depositMethod')">
          <el-select v-model="form.deposit_method" style="width: 160px">
            <el-option value="online" :label="$t('finance.methodOnline')" />
            <el-option value="paper" :label="$t('finance.methodPaper')" />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('finance.depositType')">
          <el-select v-model="form.deposit_type" filterable allow-create default-first-option style="width: 160px" :loading="typeLoading">
            <el-option v-for="t in depositTypes" :key="t" :value="t" :label="t" />
          </el-select>
          <el-button size="small" :icon="Plus" :title="$t('finance.addTypeTip')" @click="addType" />
        </el-form-item>
        <el-form-item :label="$t('finance.principal')">
          <el-input-number v-model="form.principal" :min="0.01" :max="1000000000" :precision="2" :controls="false" style="width: 200px" />
        </el-form-item>
        <el-form-item :label="$t('finance.rate')">
          <el-input-number v-model="form.rate" :min="0" :max="100" :precision="3" :controls="false" style="width: 140px" :placeholder="$t('finance.ratePh')" />
        </el-form-item>
        <el-form-item :label="$t('finance.termMonths')">
          <el-select v-model="form.termMonths" style="width: 160px">
            <el-option v-for="m in termOptions" :key="m" :value="m" :label="termLabel(m)" />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('finance.startDate')" required>
          <el-date-picker v-model="form.start_date" type="date" value-format="YYYY-MM-DD" style="width: 200px" />
        </el-form-item>
        <el-form-item :label="$t('finance.maturityDate')">
          <el-date-picker v-model="form.maturity_date" type="date" value-format="YYYY-MM-DD" style="width: 200px" />
          <div class="frm-hint">{{ $t('finance.maturityHint') }}</div>
        </el-form-item>
        <el-form-item :label="$t('finance.notes')">
          <el-input v-model="form.notes" type="textarea" :rows="2" :placeholder="$t('finance.notesPh')" maxlength="500" />
        </el-form-item>
        <div v-if="preview.interest > 0" class="frm-preview">{{ tr('finance.interestPreview', { i: fmtMoney(preview.interest), t: fmtMoney(preview.total) }) }}</div>
      </el-form>
      <template #footer>
        <el-button @click="dlg.open = false">{{ $t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="saving" @click="save">{{ $t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <!-- 统计图弹层（2026-12-03 用户指定：点「在存本金」卡弹出）；
         三饼为独立组件 v-if 随弹层挂载（弹层容器 ref 页面挂载时为 null，useChart
         不能直接放页面里），append-to-body 玻璃主题口径 -->
    <el-dialog v-model="chartDlg.open" :title="$t('finance.chartTitle')"
      :width="isMobile ? '94%' : '880px'" append-to-body>
      <FinanceStatPies v-if="chartDlg.open" :breakdown="breakdown" />
    </el-dialog>
  </div>
</template>

<script setup>
// 定存收窄版视图（2026-12-01）：金额/存期/利率录入 → 利息/本息自动现算
// （服务端单利权威，前端仅预览同口径），到期前 10 日提醒由服务端调度推送。
defineOptions({ name: 'DepositView' })
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, EditPen, Plus, RefreshLeft } from '@element-plus/icons-vue'
import { api } from '../api/index.js'
import { useIsMobile } from '../composables/useIsMobile.js'
import { useI18n } from 'vue-i18n'
import { registerPageMessages } from '../i18n'
import pageMsgs from '../i18n/pages/finance.js'
import FinanceStatPies from '../components/FinanceStatPies.vue'

registerPageMessages(pageMsgs)
const { t: tr } = useI18n()

const isMobile = useIsMobile()
const saving = ref(false)
const list = ref([])
const stats = ref({})
// 存款类型清单（内置四类 + 手动追加，settings 键持久化）
const depositTypes = ref([])
const typeLoading = ref(false)
// 统计图：三维度一次取齐，弹层三饼（点「在存本金」卡打开）
const breakdown = ref({})
const chartDlg = reactive({ open: false })
async function loadTypes() {
  typeLoading.value = true
  try {
    const res = await api.get('/finance-deposit-types')
    depositTypes.value = res.items || []
  } finally {
    typeLoading.value = false
  }
}
async function addType() {
  let value = ''
  try {
    const res = await ElMessageBox.prompt(tr('finance.addTypePrompt'), tr('finance.addTypeTip'), {
      inputPattern: /\S/,
      inputErrorMessage: tr('finance.addTypeEmpty'),
    })
    value = res.value || ''
  } catch {
    return // 用户取消
  }
  try {
    const res = await api.post('/finance-deposit-types', { name: value })
    depositTypes.value = res.items || []
    form.deposit_type = value.trim()
    ElMessage.success(tr('finance.saved'))
  } catch (e) {
    ElMessage.error(e.message)
  }
}

function daysCls(d) {
  if (d.remaining_days <= 10) return 'd-red'
  if (d.remaining_days <= 30) return 'd-orange'
  return 'd-green'
}
function daysLabel(d) {
  if (d.remaining_days < 0) return tr('finance.daysOverdue', { n: -d.remaining_days })
  return tr('finance.daysLeft', { n: d.remaining_days })
}
// 千分符（2026-12-03 用户指定）：整数不带小数、小数最多 2 位，全站金额统一走这里
function fmtMoney(v) {
  const n = Number(v) || 0
  return n.toLocaleString('en-US', { maximumFractionDigits: 2 })
}

// 存期标准档（2026-12-01 用户指定下拉）：6 个月/1/2/3/5 年；存量行存期不在
// 档位时动态补一项，编辑不静默改值
const TERM_OPTIONS = [6, 12, 24, 36, 60]
const termOptions = computed(() => (TERM_OPTIONS.includes(form.termMonths) ? TERM_OPTIONS : [...TERM_OPTIONS, form.termMonths]))
function termLabel(m) {
  const map = { 6: 'term6m', 12: 'term1y', 24: 'term2y', 36: 'term3y', 60: 'term5y' }
  if (map[m]) return tr('finance.' + map[m])
  return tr('finance.termNMonths', { n: m })
}

// 弹层表单的利息/本息实时预览（与后端 depositInterest 同口径：单利 round2）
const preview = computed(() => {
  const p = Number(form.principal) || 0
  const r = Number(form.rate) || 0
  const m = Number(form.termMonths) || 0
  const interest = Math.round(p * r / 100 * m / 12 * 100) / 100
  return { interest, total: Math.round((p + interest) * 100) / 100 }
})

// ---- 明细过滤（客户端，只影响清单；统计卡/统计图为全量口径）----
const filters = reactive({ depositor: '', method: '', type: '' })
const hasFilters = computed(() => !!(filters.depositor || filters.method || filters.type))
// 选项由现有数据动态生成；空值组用 __unset__ 哨兵（'' 已被「全部」占用）
const UNSET = '__unset__'
function distinctBy(key) {
  const seen = new Set()
  for (const d of list.value) {
    const v = String(d[key] || '').trim()
    seen.add(v === '' ? UNSET : v)
  }
  return [...seen]
}
const depositorOpts = computed(() => distinctBy('depositor'))
const typeOpts = computed(() => distinctBy('deposit_type'))
const methodOpts = computed(() => distinctBy('deposit_method'))
function methodLabel(v) {
  if (v === UNSET) return tr('finance.unfiled')
  return v === 'paper' ? tr('finance.methodPaper') : tr('finance.methodOnline')
}
const filteredList = computed(() => list.value.filter((d) => {
  if (filters.depositor && String(d.depositor || '').trim() !== (filters.depositor === UNSET ? '' : filters.depositor)) return false
  if (filters.method && String(d.deposit_method || '') !== (filters.method === UNSET ? '' : filters.method)) return false
  if (filters.type && String(d.deposit_type || '').trim() !== (filters.type === UNSET ? '' : filters.type)) return false
  return true
}))
function resetFilters() {
  filters.depositor = ''
  filters.method = ''
  filters.type = ''
}

async function load() {
  const res = await api.get('/finance-deposits')
  list.value = res.items || []
  stats.value = res.stats || {}
  api.get('/finance-stats').then((bd) => { breakdown.value = bd || {} }).catch(() => {})
}

// Tooltip 按 HTML 渲染，用户输入（存款人/类型）必须转义防 XSS
function escHtml(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]))
}
// 本地自然日 YYYY-MM-DD（避免 toISOString 在 UTC+8 凌晨 0~8 点回落昨天）
function localTodayStr() {
  const d = new Date()
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

// ---- 定存 CRUD ----
const dlg = reactive({ open: false })
const form = reactive({ id: null, name: '', depositor: '', deposit_method: 'online', deposit_type: '', principal: 0, rate: 0, termMonths: 12, start_date: '', maturity_date: '', notes: '' })

function openDlg(d) {
  Object.assign(form, { id: null, name: '', depositor: '', deposit_method: 'online', deposit_type: '', principal: 0, rate: 0, termMonths: 12, start_date: localTodayStr(), maturity_date: '', notes: '' })
  if (d) Object.assign(form, { id: d.id, name: d.name, depositor: d.depositor, deposit_method: d.deposit_method || 'online', deposit_type: d.deposit_type, principal: d.principal, rate: d.rate, termMonths: d.term_months, start_date: d.start_date, maturity_date: d.maturity_date, notes: d.notes })
  dlg.open = true
}
async function save() {
  saving.value = true
  try {
    const body = { name: form.name, depositor: form.depositor, deposit_method: form.deposit_method, deposit_type: form.deposit_type, principal: form.principal, rate: form.rate,
      term_months: form.termMonths, start_date: form.start_date, maturity_date: form.maturity_date, notes: form.notes }
    if (form.id) {
      await api.put(`/finance-deposits/${form.id}`, body)
    } else {
      await api.post('/finance-deposits', body)
    }
    dlg.open = false
    ElMessage.success(tr('finance.saved'))
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}
async function delDeposit(d) {
  try {
    await ElMessageBox.confirm(tr('finance.delDepositConfirm', { name: d.name }), tr('finance.delDeposit'), { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.del(`/finance-deposits/${d.id}`)
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}
async function settleDeposit(d) {
  try {
    await ElMessageBox.confirm(tr('finance.settleConfirm', { name: d.name }), tr('finance.settleTitle'), { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.post(`/finance-deposits/${d.id}/settle`, {})
    ElMessage.success(tr('finance.settleDone'))
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

onMounted(() => {
  load().catch((e) => ElMessage.error(e.message))
  loadTypes().catch(() => {})
})
</script>

<style scoped>
/* 单列清单页：统计卡区 + 饼图 + 卡片列表整页统一滚动（防手机/矮屏下三饼把定存列表压成 0 高度） */
.fin-page {
  max-width: 860px;
  margin: 0 auto;
  padding: 4px 14px 20px;
  height: 100%;
  overflow-y: auto;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
}
.fin-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.fin-title {
  margin: 0;
  font-size: 17px;
}
.stat-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 10px;
  margin-bottom: 14px;
}
.stat-card {
  background: var(--fp-card, rgba(128, 128, 128, 0.06));
  border: 1px solid var(--fp-line, rgba(128, 128, 128, 0.16));
  border-radius: 10px;
  padding: 10px 14px;
}
.stat-card.warn .stat-value {
  color: var(--el-color-danger);
}
button.stat-card.stat-btn {
  cursor: pointer;
  text-align: left;
  color: inherit;
  font: inherit;
}
button.stat-card.stat-btn:hover {
  border-color: var(--el-color-primary);
}
.stat-label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.stat-value {
  font-size: 20px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  margin-top: 2px;
}
.stat-sub {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.filter-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 10px;
  flex: none;
}
.f-label {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
}
.filter-bar .el-select {
  width: 130px;
}
.filter-bar .el-button {
  margin-left: 2px;
}
.dep-list {
  /* 一行一条（2026-12-03 用户定稿；双列卡片试过一版被否），已结清沉底顺序保持 */
  display: flex;
  flex-direction: column;
}
.dep-card {
  flex: none;
  border: 1px solid var(--fp-line, rgba(128, 128, 128, 0.2));
  background: var(--fp-card, rgba(128, 128, 128, 0.06));
  border-radius: 10px;
  padding: 10px 12px;
  margin-bottom: 8px;
}
.dep-card.settled {
  opacity: 0.55;
}
.dc-head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.dc-name {
  font-size: 14px;
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dc-days {
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}
.dc-days.d-red {
  color: var(--el-color-danger);
}
.dc-days.d-orange {
  color: var(--el-color-warning);
}
.dc-days.d-green {
  color: var(--el-color-success);
}
.dc-actions {
  display: flex;
  gap: 4px;
}
.dc-actions .el-button + .el-button {
  margin-left: 0;
}
.dc-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
  margin-top: 6px;
}
.dc-chip {
  padding: 0 8px;
  border-radius: 999px;
  background: rgba(64, 158, 255, 0.14);
  color: var(--el-color-primary);
  font-size: 11.5px;
  white-space: nowrap;
}
.mono {
  font-variant-numeric: tabular-nums;
}
.dc-notes {
  font-size: 12.5px;
  color: var(--el-text-color-secondary);
  margin-top: 6px;
}
.list-empty {
  padding: 40px 0;
  text-align: center;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.frm-hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-top: 4px;
  line-height: 1.5;
}
.frm-preview {
  margin: 0 0 12px 100px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-color-primary);
  font-variant-numeric: tabular-nums;
}

/* 手机端：统计卡 2×2、容器满宽 */
.fin-page.mobile {
  max-width: none;
  padding: 4px 12px 20px;
}
.fin-page.mobile .stat-grid {
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
}
.fin-page.mobile .frm-preview {
  margin-left: 0;
}
</style>
