<template>
  <!--
    双点医院式「区域蓝图与人员编排」实时建造侧栏（OfficeZoneArchitectDrawer）。
    设计要点：
      1. 非模态磨砂玻璃侧栏（不遮罩、不暂停左侧 3D WebGL 帧循环），开启时同步点亮地面青蓝工程测绘网格；
      2. 打通真实后端组织与空间接口：新建部门、切换 4 款陶土地砖建筑风格、改釉色、挪楼层/顺序、封存/恢复；
      3. 打通人员入驻审批、工位槽位排布、8 类 3D 桌面职业道具换装、跨部门调岗与共享 AI 数字员工上下架。
  -->
  <aside v-if="visible" class="arch-drawer" aria-label="园区区域与人员编排">
    <header class="arch-drawer__head">
      <div class="arch-drawer__title-row">
        <span class="arch-drawer__badge" aria-hidden="true">
          <t-icon name="view-module" size="16px" />
        </span>
        <div class="arch-drawer__titles">
          <h3 class="arch-drawer__title">区域与人员编排</h3>
          <p class="arch-drawer__sub">蓝图测绘网格已开启 · 改动实时同步 3D 沙盘</p>
        </div>
        <button
          type="button"
          class="arch-drawer__close"
          aria-label="退出编排模式"
          @click="emit('update:visible', false)"
        >
          <t-icon name="close" size="16px" />
        </button>
      </div>

      <div class="arch-drawer__tabs" role="tablist">
        <button
          v-if="companyAdmin"
          type="button"
          role="tab"
          class="arch-drawer__tab"
          :class="{ 'is-active': activeTab === 'zones' }"
          @click="activeTab = 'zones'"
        >
          <span>区域建造</span>
          <span class="arch-drawer__tab-count">{{ activeDeptCount }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="arch-drawer__tab"
          :class="{ 'is-active': activeTab === 'roster' }"
          @click="activeTab = 'roster'"
        >
          <span>人员与工位</span>
          <span class="arch-drawer__tab-count">{{ companyMembers.length }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="arch-drawer__tab"
          :class="{ 'is-active': activeTab === 'ai' }"
          @click="activeTab = 'ai'"
        >
          <span>AI 派驻</span>
        </button>
      </div>
    </header>

    <div class="arch-drawer__body">
      <!-- ==================== Tab 1：双点式部门区域划定与装潢 ==================== -->
      <template v-if="activeTab === 'zones' && companyAdmin">
        <section class="arch-card arch-card--builder">
          <div class="arch-card__head">
            <strong>+ 划定新办公区域</strong>
            <span class="arch-card__tip">新建部门并自动生成连通 3D 套间</span>
          </div>
          <div class="arch-builder-row">
            <input
              v-model="newZone.name"
              type="text"
              class="arch-input"
              maxlength="64"
              placeholder="输入新部门名称，如：设计创意部 / AI 创新室"
              @keydown.enter.prevent="handleCreateZone"
            />
            <div class="arch-floor-pills" role="radiogroup" aria-label="目标楼层">
              <button
                v-for="fl in [1, 2, 3]"
                :key="fl"
                type="button"
                class="arch-floor-pill"
                :class="{ 'is-active': newZone.floor_no === fl }"
                @click="newZone.floor_no = fl"
              >
                {{ fl }}F
              </button>
            </div>
          </div>

          <div class="arch-style-grid">
            <button
              v-for="st in ZONE_STYLE_CATALOG"
              :key="st.value"
              type="button"
              class="arch-style-chip"
              :class="{ 'is-active': newZone.zone_style === st.value }"
              :title="st.desc"
              @click="newZone.zone_style = st.value"
            >
              <span class="arch-style-chip__name">{{ st.label }}</span>
              <span class="arch-style-chip__desc">{{ st.shortDesc }}</span>
            </button>
          </div>

          <div class="arch-builder-foot">
            <div class="arch-swatches" aria-label="墙冠主题釉色">
              <button
                v-for="hex in GLAZE_SWATCHES"
                :key="hex"
                type="button"
                class="arch-swatch"
                :class="{ 'is-picked': newZone.zone_color.toLowerCase() === hex.toLowerCase() }"
                :style="{ background: hex }"
                :aria-label="`釉色 ${hex}`"
                @click="newZone.zone_color = hex"
              ></button>
            </div>
            <t-button
              theme="primary"
              size="small"
              :loading="creatingZone"
              :disabled="!newZone.name.trim()"
              @click="handleCreateZone"
            >
              建造区域
            </t-button>
          </div>
        </section>

        <div class="arch-section-label">
          <span>现有办公区域（可实时换地砖、改色、挪位或封存）</span>
          <button type="button" class="arch-link-btn" @click="refreshAll">刷新</button>
        </div>

        <div v-if="sortedDepartments.length" class="arch-zone-list">
          <div
            v-for="dept in sortedDepartments"
            :key="dept.id"
            class="arch-card arch-zone-item"
            :class="{ 'is-disabled': dept.status !== 'active' }"
          >
            <div class="arch-zone-item__top">
              <span
                class="arch-zone-item__dot"
                :style="{ background: zoneDrafts[dept.id]?.zone_color || '#6aa9e9' }"
              ></span>
              <input
                v-if="zoneDrafts[dept.id]"
                v-model="zoneDrafts[dept.id].name"
                type="text"
                class="arch-zone-item__name-input"
                maxlength="64"
                @keydown.enter.prevent="saveZoneDraft(dept.id)"
              />
              <span v-if="dept.is_hq" class="arch-hq-tag">HQ</span>
              <span class="arch-zone-item__meta">{{ dept.member_count }} 人</span>
              <button
                v-if="dept.status === 'active'"
                type="button"
                class="arch-mini-btn"
                title="镜头飞往该区域"
                @click="emit('focus-room', dept.id)"
              >
                定位
              </button>
            </div>

            <template v-if="zoneDrafts[dept.id] && dept.status === 'active'">
              <div class="arch-zone-item__styles">
                <button
                  v-for="st in ZONE_STYLE_CATALOG"
                  :key="st.value"
                  type="button"
                  class="arch-mini-pill"
                  :class="{ 'is-active': zoneDrafts[dept.id].zone_style === st.value }"
                  :title="st.desc"
                  @click="pickZoneStyle(dept.id, st.value)"
                >
                  {{ st.shortLabel }}
                </button>
              </div>

              <div class="arch-zone-item__controls">
                <div class="arch-swatches">
                  <button
                    v-for="hex in GLAZE_SWATCHES"
                    :key="hex"
                    type="button"
                    class="arch-swatch is-sm"
                    :class="{ 'is-picked': zoneDrafts[dept.id].zone_color.toLowerCase() === hex.toLowerCase() }"
                    :style="{ background: hex }"
                    @click="pickZoneColor(dept.id, hex)"
                  ></button>
                </div>

                <div class="arch-zone-item__ops">
                  <div class="arch-floor-pills is-sm" role="radiogroup" aria-label="区域所在楼层">
                    <button
                      v-for="fl in [1, 2, 3]"
                      :key="fl"
                      type="button"
                      class="arch-floor-pill"
                      :class="{ 'is-active': zoneDrafts[dept.id].floor_no === fl }"
                      :disabled="savingZoneId === dept.id"
                      @click="pickZoneFloor(dept.id, fl)"
                    >
                      {{ fl }}F
                    </button>
                  </div>
                  <template v-if="!dept.is_hq">
                    <button
                      type="button"
                      class="arch-mini-btn"
                      :disabled="!canMoveZone(dept.id, -1) || savingZoneId === dept.id"
                      title="在当前楼层向前对调位置"
                      @click="nudgeZoneOrder(dept.id, -1)"
                    >
                      ◀
                    </button>
                    <button
                      type="button"
                      class="arch-mini-btn"
                      :disabled="!canMoveZone(dept.id, 1) || savingZoneId === dept.id"
                      title="在当前楼层向后对调位置"
                      @click="nudgeZoneOrder(dept.id, 1)"
                    >
                      ▶
                    </button>
                  </template>
                  <button
                    type="button"
                    class="arch-mini-btn is-primary"
                    :disabled="savingZoneId === dept.id"
                    @click="saveZoneDraft(dept.id)"
                  >
                    保存
                  </button>
                  <button
                    v-if="!dept.is_hq"
                    type="button"
                    class="arch-mini-btn is-danger"
                    title="封存停用该部门区域"
                    @click="toggleDeptActive(dept, 'disabled')"
                  >
                    封存
                  </button>
                </div>
              </div>
            </template>

            <div v-else class="arch-zone-item__archived">
              <span>已封存停用（不占用 3D 沙盘工位）</span>
              <button
                type="button"
                class="arch-mini-btn is-primary"
                @click="toggleDeptActive(dept, 'active')"
              >
                恢复启用
              </button>
            </div>
          </div>
        </div>
        <p v-else class="arch-empty">暂无下属部门区域，可在上方直接划定新办公区域。</p>
      </template>

      <!-- ==================== Tab 2：人员入驻、调岗与工位道具编排 ==================== -->
      <template v-else-if="activeTab === 'roster'">
        <div v-if="pendingJoinRequests.length" class="arch-card arch-card--alert">
          <div class="arch-card__head">
            <strong>待批入驻申请（{{ pendingJoinRequests.length }}）</strong>
            <span class="arch-card__tip">批准后立即分配工位入驻</span>
          </div>
          <div v-for="req in pendingJoinRequests" :key="req.id" class="arch-join-row">
            <span class="arch-join-row__who">
              {{ req.username || req.email || req.user_id }} → {{ deptNameById(req.dept_tenant_id) }}
            </span>
            <div class="arch-join-row__btns">
              <button type="button" class="arch-mini-btn is-primary" @click="handleJoinReview(req, 'approve')">
                批准
              </button>
              <button type="button" class="arch-mini-btn is-danger" @click="handleJoinReview(req, 'reject')">
                拒绝
              </button>
            </div>
          </div>
        </div>

        <div class="arch-roster-bar">
          <input
            v-model="memberKeyword"
            type="text"
            class="arch-input"
            placeholder="搜姓名 / 岗位 / 部门…"
          />
          <button type="button" class="arch-mini-btn" @click="goToInviteMembers">
            + 邀请新成员
          </button>
        </div>

        <div v-if="filteredMembers.length" class="arch-member-list">
          <div v-for="m in filteredMembers" :key="`${m.department_id}:${m.user_id}`" class="arch-card arch-member-item">
            <div class="arch-member-item__top">
              <div class="arch-member-item__who">
                <strong>{{ m.username || m.email || m.user_id }}</strong>
                <span class="arch-member-item__dept">{{ m.department_name || '总公司' }}</span>
              </div>
              <div class="arch-member-item__top-btns">
                <button
                  type="button"
                  class="arch-mini-btn"
                  title="镜头聚焦到该员工工位"
                  @click="emit('focus-member', m.user_id)"
                >
                  看工位
                </button>
                <template v-if="companyAdmin && m.user_id !== currentUserId">
                  <button
                    type="button"
                    class="arch-mini-btn"
                    @click="openLifecycle('transfer', m)"
                  >
                    调岗
                  </button>
                  <button
                    type="button"
                    class="arch-mini-btn is-danger"
                    @click="openLifecycle('offboard', m)"
                  >
                    离职
                  </button>
                </template>
              </div>
            </div>

            <div v-if="memberDrafts[m.user_id]" class="arch-member-item__form">
              <input
                v-model="memberDrafts[m.user_id].job_title"
                type="text"
                class="arch-input arch-input--sm"
                maxlength="64"
                placeholder="岗位头衔，如：后端主程"
              />
              <select
                v-model="memberDrafts[m.user_id].job_category"
                class="arch-select arch-select--sm"
                aria-label="3D桌面职业道具"
              >
                <option v-for="cat in JOB_PROP_OPTIONS" :key="cat.value" :value="cat.value">
                  {{ cat.label }}
                </option>
              </select>
              <input
                v-model.number="memberDrafts[m.user_id].seat_index"
                type="number"
                min="0"
                max="240"
                class="arch-input arch-input--seat"
                title="固定工位号（0 = 自动补空位，1..24 对应首屏固定席位）"
                placeholder="席位"
              />
              <button
                type="button"
                class="arch-mini-btn is-primary"
                :disabled="savingMemberId === m.user_id"
                @click="saveMemberSeat(m)"
              >
                保存
              </button>
            </div>
          </div>
        </div>
        <p v-else class="arch-empty">没有匹配的成员记录。</p>
      </template>

      <!-- ==================== Tab 3：共享 AI 数字员工派驻 ==================== -->
      <template v-else>
        <div class="arch-card">
          <div class="arch-card__head">
            <strong>选择派驻区域</strong>
            <span class="arch-card__tip">单部门最多派驻 {{ OFFICE_AI_SEAT_LIMIT }} 名共享 AI 员工</span>
          </div>
          <select
            v-if="companyAdmin"
            v-model.number="aiTargetDeptId"
            class="arch-select"
            @change="loadAISeatsForDept"
          >
            <option :value="0" disabled>请选择部门区域…</option>
            <option v-for="d in activeDepartments" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
          <p v-else class="arch-card__tip">当前所属部门已锁定（仅展示共享智能体与已启用自动化）</p>
        </div>

        <template v-if="aiTargetDeptId">
          <div class="arch-section-label">
            <span>共享智能体员工（已派驻 {{ selectedAgentIds.length + selectedAutomationIds.length }} / {{ OFFICE_AI_SEAT_LIMIT }}）</span>
          </div>
          <div v-if="eligibleAI.agents.length" class="arch-ai-list">
            <label
              v-for="ag in eligibleAI.agents"
              :key="ag.id"
              class="arch-card arch-ai-item"
            >
              <input
                v-model="selectedAgentIds"
                type="checkbox"
                :value="ag.id"
                :disabled="!selectedAgentIds.includes(ag.id) && totalAISelected >= OFFICE_AI_SEAT_LIMIT"
              />
              <div class="arch-ai-item__info">
                <strong>{{ ag.name }}</strong>
                <span>派驻后生成全息光环机器人坐席，支持全员派单</span>
              </div>
            </label>
          </div>
          <p v-else class="arch-empty">该部门暂无可上岗的共享智能体。</p>

          <div class="arch-section-label">
            <span>流程自动化数字员工</span>
          </div>
          <div v-if="eligibleAI.automations.length" class="arch-ai-list">
            <label
              v-for="au in eligibleAI.automations"
              :key="au.id"
              class="arch-card arch-ai-item"
            >
              <input
                v-model="selectedAutomationIds"
                type="checkbox"
                :value="au.id"
                :disabled="!selectedAutomationIds.includes(au.id) && totalAISelected >= OFFICE_AI_SEAT_LIMIT"
              />
              <div class="arch-ai-item__info">
                <strong>{{ au.name }}</strong>
                <span>定时/触发流转时工位自动亮起执行态势</span>
              </div>
            </label>
          </div>
          <p v-else class="arch-empty">该部门暂无已启用的自动化任务。</p>

          <t-button
            theme="primary"
            block
            size="small"
            :loading="savingAI"
            @click="saveAISeatDeployment"
          >
            保存 AI 员工派驻编排
          </t-button>
        </template>
      </template>
    </div>

    <MemberLifecycleDialog
      v-model:visible="lifecycleVisible"
      :mode="lifecycleMode"
      :member="lifecycleTarget"
      @completed="onLifecycleDone"
    />
  </aside>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { MessagePlugin } from 'tdesign-vue-next'

import {
  createDepartment,
  listCompanyMembers,
  listDepartments,
  listPendingJoinRequests,
  reviewJoinRequest,
  setDepartmentStatus,
  type CompanyMember,
  type Department,
  type DepartmentJoinRequest,
} from '@/api/organization/departments'
import {
  getOfficeAISeats,
  OFFICE_AI_SEAT_LIMIT,
  updateOfficeAISeats,
  updateOfficeDepartment,
  updateOfficeMemberProfile,
  type OfficeAISeatConfig,
  type OfficeJobCategory,
} from '@/api/officeConfig'
import { fetchAllTenantMembers } from '@/api/tenant/members'
import { departmentMembersToCompanyMembers } from '@/views/settings/departmentMembers'
import MemberLifecycleDialog, { type LifecycleMemberTarget } from '@/components/settings/MemberLifecycleDialog.vue'
import {
  aiSeatSelection,
  eligibleSeatEntities,
  validateDepartmentSpace,
  validateMemberProfile,
} from './officeConfigForm'
import type { OfficeZoneRef } from '@/api/officeCollaboration'
import { resolveCampusZoneStyle, type CampusZoneStyle } from './officeCampusModel'
import { useAuthStore } from '@/stores/auth'

type EditableZoneRow = Department & { is_hq?: boolean }

const props = defineProps<{
  visible: boolean
  tenantId: number
  activeDeptTenantId?: number
  companyAdmin: boolean
  departmentAdmin: boolean
  zones?: OfficeZoneRef[]
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'updated'): void
  (e: 'focus-room', deptTenantId: number): void
  (e: 'focus-member', userId: string): void
  (e: 'switch-floor', floorNo: number): void
}>()

const router = useRouter()
const authStore = useAuthStore()
const currentUserId = computed(() => authStore.user?.id || '')

const ZONE_STYLE_CATALOG: ReadonlyArray<{
  value: CampusZoneStyle
  label: string
  shortLabel: string
  shortDesc: string
  desc: string
}> = [
  {
    value: 'executive_oak',
    label: '胡桃木行政厅',
    shortLabel: '木拼行政',
    shortDesc: '人字拼木地板 · 议事长桌',
    desc: '铺设暖蜂蜜人字拼橡木地板，适合管理中枢、总办与综合职能部门',
  },
  {
    value: 'tech_lab',
    label: '极客算力工坊',
    shortLabel: '极客方砖',
    shortDesc: '模块科技砖 · 算力机柜',
    desc: '铺设雾蓝镶边模块方砖并配置 AI 算力机柜与冲刺白板，适合研发与数据团队',
  },
  {
    value: 'creative_terrazzo',
    label: '灵感水磨石室',
    shortLabel: '暖彩水磨石',
    shortDesc: '水磨石花砖 · 创意圆桌',
    desc: '铺设赤陶彩石水磨石地砖与脑暴圆桌，适合市场、品牌、设计与产品团队',
  },
  {
    value: 'ops_carpet',
    label: '敏捷协同大厅',
    shortLabel: '静音织毯',
    shortDesc: '暖米静音毯 · 共享水吧',
    desc: '铺设柔和织物静音地毯，适合运营、客服、财务人事与日常高频协作团队',
  },
]

const GLAZE_SWATCHES = ['#6AA9E9', '#5FC29B', '#F0A35E', '#A98CE6', '#EC8282', '#5EC2C6'] as const

const JOB_PROP_OPTIONS: ReadonlyArray<{ value: OfficeJobCategory; label: string }> = [
  { value: 'engineering', label: '研发 · 双屏代码终端' },
  { value: 'product', label: '产品 · 原型画板道具' },
  { value: 'design', label: '设计 · 数位屏与色卡' },
  { value: 'ops', label: '运营 · 增长监控摆件' },
  { value: 'sales', label: '市场销售 · 客户礼盒' },
  { value: 'finance_hr', label: '财务人事 · 档案印章' },
  { value: 'executive', label: '管理 · 领航奖杯雕塑' },
  { value: 'general', label: '综合 · 治愈桌面绿植' },
]

const activeTab = ref<'zones' | 'roster' | 'ai'>(props.companyAdmin ? 'zones' : 'roster')

const departments = ref<EditableZoneRow[]>([])
const pendingJoinRequests = ref<DepartmentJoinRequest[]>([])
const companyMembers = ref<CompanyMember[]>([])
const memberKeyword = ref('')

const creatingZone = ref(false)
const savingZoneId = ref(0)
const savingMemberId = ref('')

const newZone = reactive<{
  name: string
  floor_no: number
  zone_color: string
  zone_style: CampusZoneStyle
}>({
  name: '',
  floor_no: 1,
  zone_color: '#5FC29B',
  zone_style: 'tech_lab',
})

const zoneDrafts = ref<
  Record<
    number,
    {
      name: string
      zone_color: string
      floor_no: number
      sort_order: number
      zone_style: CampusZoneStyle
    }
  >
>({})

const memberDrafts = ref<
  Record<
    string,
    {
      job_title: string
      job_category: OfficeJobCategory
      seat_index: number
    }
  >
>({})

// AI 派驻态
const aiTargetDeptId = ref(0)
const rawAISeats = ref<OfficeAISeatConfig>({ agents: [], automations: [] })
const selectedAgentIds = ref<string[]>([])
const selectedAutomationIds = ref<string[]>([])
const savingAI = ref(false)

// 调岗 / 离职弹窗
const lifecycleVisible = ref(false)
const lifecycleMode = ref<'offboard' | 'transfer'>('transfer')
const lifecycleTarget = ref<LifecycleMemberTarget | null>(null)

const activeDepartments = computed(() => departments.value.filter((d) => d.status === 'active'))
const activeDeptCount = computed(() => activeDepartments.value.length)

const sortedDepartments = computed(() =>
  [...departments.value].sort((a, b) => {
    if ((a.status === 'active') !== (b.status === 'active')) return a.status === 'active' ? -1 : 1
    const fa = zoneDrafts.value[a.id]?.floor_no ?? a.office_config?.floor_no ?? 1
    const fb = zoneDrafts.value[b.id]?.floor_no ?? b.office_config?.floor_no ?? 1
    if (fa !== fb) return fa - fb
    if (!!a.is_hq !== !!b.is_hq) return a.is_hq ? -1 : 1
    const sa = zoneDrafts.value[a.id]?.sort_order ?? a.office_config?.sort_order ?? a.id
    const sb = zoneDrafts.value[b.id]?.sort_order ?? b.office_config?.sort_order ?? b.id
    return sa - sb || a.id - b.id
  }),
)

const filteredMembers = computed(() => {
  const q = memberKeyword.value.trim().toLowerCase()
  if (!q) return companyMembers.value
  return companyMembers.value.filter((m) =>
    [m.username, m.email, m.job_title, m.department_name]
      .filter(Boolean)
      .some((v) => String(v).toLowerCase().includes(q)),
  )
})

const eligibleAI = computed(() => eligibleSeatEntities(rawAISeats.value))
const totalAISelected = computed(
  () => aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value).total,
)

function deptNameById(id: number): string {
  return departments.value.find((d) => d.id === id)?.name || `#${id}`
}

async function refreshAll() {
  try {
    const [deptResp, joinResp] = await Promise.all([
      props.companyAdmin ? listDepartments() : Promise.resolve(null),
      listPendingJoinRequests().catch(() => null),
    ])
    const rawChildDepts: Department[] = deptResp?.data?.departments || deptResp?.departments || []
    const hqZone = (props.zones ?? []).find((z) => z.is_hq)
    const mergedDepts: EditableZoneRow[] = []
    if (props.companyAdmin && hqZone) {
      mergedDepts.push({
        id: hqZone.tenant_id,
        name: hqZone.name,
        is_hq: true,
        status: 'active',
        member_count: hqZone.total_members,
        office_config: {
          zone_color: hqZone.zone_color || GLAZE_SWATCHES[0],
          floor_no: hqZone.floor_no || 1,
          sort_order: 0,
          zone_style: hqZone.zone_style,
        },
      })
    }
    for (const cd of rawChildDepts) {
      const liveZone = (props.zones ?? []).find((z) => z.tenant_id === cd.id)
      mergedDepts.push({
        ...cd,
        office_config: {
          zone_color: cd.office_config?.zone_color || liveZone?.zone_color,
          floor_no: cd.office_config?.floor_no || liveZone?.floor_no || 1,
          sort_order: cd.office_config?.sort_order ?? liveZone?.sort_order ?? cd.id,
          zone_style: cd.office_config?.zone_style || liveZone?.zone_style,
        },
      })
    }
    departments.value = mergedDepts
    pendingJoinRequests.value = joinResp?.data?.requests || joinResp?.requests || []

    const nextZoneDrafts: typeof zoneDrafts.value = {}
    mergedDepts.forEach((d, index) => {
      nextZoneDrafts[d.id] = {
        name: d.name,
        zone_color: d.office_config?.zone_color || GLAZE_SWATCHES[index % GLAZE_SWATCHES.length]!,
        floor_no: d.office_config?.floor_no || 1,
        sort_order: d.office_config?.sort_order ?? d.id,
        zone_style: resolveCampusZoneStyle({
          zone_style: d.office_config?.zone_style,
          is_hq: d.is_hq,
          name: d.name,
        }),
      }
    })
    zoneDrafts.value = nextZoneDrafts

    let members: CompanyMember[] = []
    if (props.companyAdmin) {
      const mResp = await listCompanyMembers()
      members = mResp?.data?.members || mResp?.members || []
    } else if (props.departmentAdmin && props.tenantId > 0) {
      const raw = await fetchAllTenantMembers(props.tenantId)
      members = departmentMembersToCompanyMembers(raw, props.tenantId, '')
    }
    companyMembers.value = members
    memberDrafts.value = Object.fromEntries(
      members.map((m) => [
        m.user_id,
        {
          job_title: m.job_title || '',
          job_category: ((m.job_category as OfficeJobCategory) || 'general'),
          seat_index: m.seat_index ?? 0,
        },
      ]),
    )

    if (!aiTargetDeptId.value) {
      const childActives = mergedDepts.filter((d) => !d.is_hq && d.status === 'active')
      aiTargetDeptId.value =
        props.activeDeptTenantId && childActives.some((d) => d.id === props.activeDeptTenantId)
          ? props.activeDeptTenantId
          : childActives[0]?.id || (props.departmentAdmin ? props.tenantId : 0)
    }
    if (aiTargetDeptId.value) {
      await loadAISeatsForDept()
    }
  } catch (err: any) {
    MessagePlugin.warning(err?.message || '读取园区编排数据失败')
  }
}

async function handleCreateZone() {
  const name = newZone.name.trim()
  if (!name || creatingZone.value) return
  creatingZone.value = true
  try {
    // 统计创建前各楼层已占用的活跃房间数，若所选楼层已满 6 间则自动顺延至下一空闲楼层，绝不把旧房间挤走！
    const floorCounts = new Map<number, number>()
    let maxExistingSort = 10
    for (const d of activeDepartments.value) {
      const fl = zoneDrafts.value[d.id]?.floor_no ?? d.office_config?.floor_no ?? 1
      floorCounts.set(fl, (floorCounts.get(fl) ?? 0) + 1)
      const so = zoneDrafts.value[d.id]?.sort_order ?? d.office_config?.sort_order ?? d.id
      if (so > maxExistingSort) maxExistingSort = so
      if (d.id > maxExistingSort) maxExistingSort = d.id
    }
    let targetFloor = newZone.floor_no || 1
    const autoOverflowed = (floorCounts.get(targetFloor) ?? 0) >= 6
    while ((floorCounts.get(targetFloor) ?? 0) >= 6 && targetFloor < 20) {
      targetFloor += 1
    }

    const res = await createDepartment(name)
    const createdId = Number(
      res?.department?.id || res?.data?.id || res?.data?.department?.id || res?.id || 0,
    )
    await refreshAll()
    const targetId = createdId || departments.value.find((d) => d.name === name)?.id || 0
    if (targetId) {
      await updateOfficeDepartment(props.tenantId, targetId, {
        name,
        office_config: {
          zone_color: newZone.zone_color,
          floor_no: targetFloor,
          sort_order: Math.min(999, maxExistingSort + 10),
          zone_style: newZone.zone_style,
        },
      })
      await refreshAll()
    }
    newZone.name = ''
    emit('updated')
    emit('switch-floor', targetFloor)
    if (autoOverflowed) {
      MessagePlugin.success(`1F 已满 6 间，新区域「${name}」已自动落座 ${targetFloor}F（1F 原有办公室保持不变）`)
    } else {
      MessagePlugin.success(`已在 ${targetFloor}F 划定新办公区域「${name}」`)
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || '创建办公区域失败')
  } finally {
    creatingZone.value = false
  }
}

function pickZoneStyle(deptId: number, style: CampusZoneStyle) {
  const draft = zoneDrafts.value[deptId]
  if (!draft) return
  draft.zone_style = style
  void saveZoneDraft(deptId)
}

function pickZoneColor(deptId: number, hex: string) {
  const draft = zoneDrafts.value[deptId]
  if (!draft) return
  draft.zone_color = hex
  void saveZoneDraft(deptId)
}

function pickZoneFloor(deptId: number, floorNo: number) {
  const draft = zoneDrafts.value[deptId]
  if (!draft || draft.floor_no === floorNo) return
  draft.floor_no = floorNo
  void saveZoneDraft(deptId).then(() => {
    emit('switch-floor', floorNo)
  })
}

function sameFloorMovablePeers(deptId: number): EditableZoneRow[] {
  const draft = zoneDrafts.value[deptId]
  if (!draft) return []
  return sortedDepartments.value.filter(
    (d) =>
      !d.is_hq &&
      d.status === 'active' &&
      (zoneDrafts.value[d.id]?.floor_no ?? 1) === draft.floor_no,
  )
}

function canMoveZone(deptId: number, delta: -1 | 1): boolean {
  const peers = sameFloorMovablePeers(deptId)
  const idx = peers.findIndex((p) => p.id === deptId)
  if (idx < 0) return false
  const nextIdx = idx + delta
  return nextIdx >= 0 && nextIdx < peers.length
}

async function nudgeZoneOrder(deptId: number, delta: -1 | 1) {
  const peers = sameFloorMovablePeers(deptId)
  const idx = peers.findIndex((p) => p.id === deptId)
  const targetIdx = idx + delta
  if (idx < 0 || targetIdx < 0 || targetIdx >= peers.length) return
  const reordered = [...peers]
  const [moved] = reordered.splice(idx, 1)
  if (!moved) return
  reordered.splice(targetIdx, 0, moved)

  savingZoneId.value = deptId
  try {
    await Promise.all(
      reordered.map((row, pos) => {
        const d = zoneDrafts.value[row.id]
        const nextOrder = (pos + 1) * 10
        if (d) d.sort_order = nextOrder
        return updateOfficeDepartment(props.tenantId, row.id, {
          name: (d?.name || row.name).trim(),
          office_config: {
            zone_color: d?.zone_color || '#6AA9E9',
            floor_no: d?.floor_no || 1,
            sort_order: nextOrder,
            zone_style: d?.zone_style || 'ops_carpet',
          },
        })
      }),
    )
    await refreshAll()
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '调整区域顺序失败')
  } finally {
    savingZoneId.value = 0
  }
}

async function saveZoneDraft(deptId: number) {
  const draft = zoneDrafts.value[deptId]
  if (!draft) return
  const payload = {
    name: draft.name.trim(),
    office_config: {
      zone_color: draft.zone_color,
      floor_no: draft.floor_no,
      sort_order: draft.sort_order,
      zone_style: draft.zone_style,
    },
  }
  const errKey = validateDepartmentSpace(payload)
  if (errKey) {
    MessagePlugin.warning('请检查区域名称（1-64字）、楼层与颜色格式')
    return
  }
  savingZoneId.value = deptId
  try {
    await updateOfficeDepartment(props.tenantId, deptId, payload)
    await refreshAll()
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '保存区域编排失败')
  } finally {
    savingZoneId.value = 0
  }
}

async function toggleDeptActive(dept: Department, nextStatus: 'active' | 'disabled') {
  try {
    await setDepartmentStatus(dept.id, nextStatus)
    MessagePlugin.success(nextStatus === 'active' ? `已恢复「${dept.name}」` : `已封存「${dept.name}」`)
    await refreshAll()
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '状态更新失败')
  }
}

async function handleJoinReview(req: DepartmentJoinRequest, action: 'approve' | 'reject') {
  try {
    await reviewJoinRequest(req.id, action)
    MessagePlugin.success(action === 'approve' ? '已批准入驻该部门' : '已拒绝申请')
    await refreshAll()
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '审批失败')
  }
}

async function saveMemberSeat(row: CompanyMember) {
  const draft = memberDrafts.value[row.user_id]
  if (!draft) return
  const errKey = validateMemberProfile(draft)
  if (errKey) {
    MessagePlugin.warning('工位号需为 0–999 的整数，岗位头衔不超过 64 字')
    return
  }
  savingMemberId.value = row.user_id
  try {
    await updateOfficeMemberProfile(props.tenantId, row.user_id, {
      ...draft,
      target_tenant_id: row.department_id || undefined,
    })
    MessagePlugin.success('工位与职业道具已更新')
    await refreshAll()
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '更新工位失败')
  } finally {
    savingMemberId.value = ''
  }
}

function openLifecycle(mode: 'offboard' | 'transfer', row: CompanyMember) {
  lifecycleMode.value = mode
  lifecycleTarget.value = {
    user_id: row.user_id,
    username: row.username,
    email: row.email,
    department_id: row.department_id,
    department_name: row.department_name,
  }
  lifecycleVisible.value = true
}

function onLifecycleDone() {
  void refreshAll()
  emit('updated')
}

function goToInviteMembers() {
  void router.push('/platform/settings?section=members')
}

async function loadAISeatsForDept() {
  if (!aiTargetDeptId.value) return
  try {
    const resp = await getOfficeAISeats(
      props.tenantId,
      props.companyAdmin ? aiTargetDeptId.value : undefined,
    )
    rawAISeats.value = resp.data || { agents: [], automations: [] }
    selectedAgentIds.value = rawAISeats.value.agents
      .filter((a) => a.office_seat_enabled || a.enabled)
      .map((a) => a.id)
    selectedAutomationIds.value = rawAISeats.value.automations
      .filter((a) => a.office_seat_enabled)
      .map((a) => a.id)
  } catch {
    rawAISeats.value = { agents: [], automations: [] }
  }
}

async function saveAISeatDeployment() {
  if (!aiTargetDeptId.value) return
  savingAI.value = true
  try {
    const sel = aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value)
    await updateOfficeAISeats(
      props.tenantId,
      props.companyAdmin ? aiTargetDeptId.value : undefined,
      { agent_ids: sel.agent_ids, automation_ids: sel.automation_ids },
    )
    MessagePlugin.success('AI 数字员工席位已同步到 3D 办公室')
    emit('updated')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '保存 AI 派驻失败')
  } finally {
    savingAI.value = false
  }
}

watch(
  () => props.visible,
  (open) => {
    if (open) {
      activeTab.value = props.companyAdmin ? 'zones' : 'roster'
      void refreshAll()
    }
  },
  { immediate: true },
)
</script>

<style scoped>
.arch-drawer {
  position: absolute;
  top: 78px;
  right: var(--app-space-4);
  bottom: 84px;
  width: min(420px, calc(100% - 32px));
  z-index: var(--office-z-drawer, 40);
  display: flex;
  flex-direction: column;
  border-radius: var(--app-radius-xl);
  border: 2px solid #c9ae8c;
  background: linear-gradient(
    180deg,
    rgba(255, 253, 248, 0.96) 0%,
    rgba(246, 236, 220, 0.95) 100%
  );
  backdrop-filter: blur(24px) saturate(1.45);
  box-shadow:
    inset 0 2px 0 rgba(255, 255, 255, 0.95),
    0 5px 0 #b3946e,
    0 20px 44px rgba(32, 24, 16, 0.22);
  overflow: hidden;
}

:root[theme-mode="dark"] .arch-drawer {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 32, 36, 0.94);
  box-shadow: 0 18px 42px rgba(0, 0, 0, 0.45);
}

.arch-drawer__head {
  padding: var(--app-space-3) var(--app-space-4) var(--app-space-2);
  border-bottom: 1px solid color-mix(in srgb, var(--app-surface-stroke) 65%, transparent);
  background: color-mix(in srgb, var(--td-bg-color-container) 60%, transparent);
}

.arch-drawer__title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.arch-drawer__badge {
  flex: none;
  width: 34px;
  height: 34px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
  color: #ffffff;
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.45),
    0 2px 0 #0369a1;
}

.arch-drawer__titles {
  flex: 1;
  min-width: 0;
}

.arch-drawer__title {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.arch-drawer__sub {
  margin: 2px 0 0;
  font-size: var(--app-text-2xs);
  color: #0284c7;
  font-weight: 600;
}

.arch-drawer__close {
  flex: none;
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  cursor: pointer;
}

.arch-drawer__tabs {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
  margin-top: 10px;
  padding: 3px;
  border-radius: var(--app-radius-pill);
  background: color-mix(in srgb, var(--td-bg-color-secondarycontainer) 80%, transparent);
}

.arch-drawer__tab {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  height: 28px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
}

.arch-drawer__tab.is-active {
  background: linear-gradient(180deg, #4f86f7 0%, var(--td-brand-color) 100%);
  color: #ffffff;
  box-shadow: 0 2px 0 var(--td-brand-color-active);
}

.arch-drawer__tab-count {
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: rgba(255, 255, 255, 0.22);
  font-size: var(--app-text-2xs);
}

.arch-drawer__body {
  flex: 1;
  overflow-y: auto;
  padding: var(--app-space-3) var(--app-space-4);
  display: flex;
  flex-direction: column;
  gap: 10px;
  scrollbar-width: thin;
}

.arch-card {
  padding: 10px 12px;
  border-radius: var(--app-radius-lg);
  border: 1px solid var(--app-surface-stroke);
  background: color-mix(in srgb, var(--td-bg-color-container) 90%, transparent);
  box-shadow: var(--app-clay-pill-shadow);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.arch-card--builder {
  border-color: color-mix(in srgb, #0284c7 38%, var(--app-surface-stroke));
  background: linear-gradient(
    180deg,
    color-mix(in srgb, #38bdf8 9%, var(--td-bg-color-container)) 0%,
    var(--td-bg-color-container) 100%
  );
}

.arch-card--alert {
  border-color: color-mix(in srgb, var(--td-warning-color) 45%, var(--app-surface-stroke));
}

.arch-card__head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  font-size: var(--app-text-sm);
}

.arch-card__tip {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.arch-builder-row,
.arch-roster-bar {
  display: flex;
  align-items: center;
  gap: 6px;
}

.arch-input,
.arch-select {
  height: 30px;
  line-height: 1.2;
  padding: 0 10px;
  border: 1.5px solid #cfb492;
  border-radius: var(--app-radius-md);
  background-color: var(--td-bg-color-container);
  box-shadow:
    inset 0 1.5px 3px rgba(86, 58, 32, 0.08),
    0 1px 0 rgba(255, 255, 255, 0.85);
  color: var(--td-text-color-primary);
  font-family: inherit;
  font-size: var(--app-text-xs);
  outline: none;
}

:root[theme-mode="dark"] .arch-input,
:root[theme-mode="dark"] .arch-select {
  border-color: var(--td-component-border);
  box-shadow: none;
}

.arch-select {
  appearance: none;
  -webkit-appearance: none;
  padding-top: 0;
  padding-bottom: 0;
  padding-right: 24px;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 24 24' fill='none' stroke='%23786a5c' stroke-width='2.4' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpolyline points='6 9 12 15 18 9'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 7px center;
  cursor: pointer;
}

.arch-floor-pills {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 2px;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
}

.arch-floor-pill {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 24px;
  padding: 0 8px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  line-height: 1;
  cursor: pointer;
}

.arch-floor-pills.is-sm .arch-floor-pill {
  height: 20px;
  padding: 0 6px;
}

.arch-floor-pill.is-active {
  background: linear-gradient(180deg, #4b84f5 0%, var(--td-brand-color) 100%);
  color: #ffffff;
  box-shadow: 0 1.5px 0 var(--td-brand-color-active);
}

.arch-hq-tag {
  flex: none;
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #f6bd60 0%, #e07a3c 100%);
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  line-height: 1.2;
}

.arch-input {
  flex: 1;
  min-width: 0;
}

.arch-input:focus,
.arch-select:focus {
  border-color: var(--td-brand-color);
}

.arch-select--narrow {
  width: 64px;
}

.arch-select--tiny {
  height: 24px;
  padding: 0 6px;
}

.arch-style-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px;
}

.arch-style-chip {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  padding: 6px 8px;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  text-align: left;
  cursor: pointer;
}

.arch-style-chip.is-active {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 10%, var(--td-bg-color-container));
}

.arch-style-chip__name {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.arch-style-chip__desc {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.arch-builder-foot,
.arch-zone-item__controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.arch-swatches {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.arch-swatch {
  width: 20px;
  height: 20px;
  border: 2px solid rgba(255, 255, 255, 0.9);
  border-radius: var(--app-radius-pill);
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.18);
  cursor: pointer;
}

.arch-swatch.is-sm {
  width: 16px;
  height: 16px;
}

.arch-swatch.is-picked {
  outline: 2px solid var(--td-brand-color);
  transform: scale(1.12);
}

.arch-section-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.arch-link-btn {
  border: 0;
  background: none;
  color: var(--td-brand-color);
  font-size: var(--app-text-xs);
  cursor: pointer;
}

.arch-zone-list,
.arch-member-list,
.arch-ai-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.arch-zone-item.is-disabled {
  opacity: 0.65;
}

.arch-zone-item__top,
.arch-member-item__top,
.arch-join-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.arch-zone-item__dot {
  width: 10px;
  height: 10px;
  flex: none;
  border-radius: var(--app-radius-pill);
}

.arch-zone-item__name-input {
  flex: 1;
  min-width: 0;
  border: 1px solid transparent;
  border-radius: var(--app-radius-xs);
  background: transparent;
  padding: 2px 4px;
  font-family: inherit;
  font-size: var(--app-text-sm);
  font-weight: 700;
  color: var(--td-text-color-primary);
}

.arch-zone-item__name-input:focus {
  border-color: var(--td-brand-color);
  background: var(--td-bg-color-container);
  outline: none;
}

.arch-zone-item__meta {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.arch-zone-item__styles,
.arch-zone-item__ops,
.arch-member-item__top-btns,
.arch-join-row__btns {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}

.arch-mini-pill,
.arch-mini-btn {
  height: 24px;
  padding: 0 8px;
  border: 1px solid var(--app-surface-stroke);
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-container);
  color: var(--td-text-color-secondary);
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.arch-mini-pill.is-active,
.arch-mini-btn.is-primary {
  border-color: var(--td-brand-color);
  background: color-mix(in srgb, var(--td-brand-color) 12%, var(--td-bg-color-container));
  color: var(--td-brand-color);
}

.arch-mini-btn.is-danger {
  color: var(--td-error-color);
  border-color: color-mix(in srgb, var(--td-error-color) 35%, var(--app-surface-stroke));
}

.arch-mini-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.arch-zone-item__archived {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.arch-member-item__who {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--app-text-xs);
}

.arch-member-item__dept {
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-bg-color-secondarycontainer);
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-secondary);
}

.arch-member-item__form {
  display: grid;
  grid-template-columns: 1fr 1.2fr 52px auto;
  gap: 5px;
  align-items: center;
}

.arch-input--sm,
.arch-select--sm,
.arch-input--seat {
  height: 26px;
  padding: 0 6px;
  font-size: var(--app-text-2xs);
}

.arch-ai-item {
  flex-direction: row;
  align-items: center;
  gap: 10px;
  cursor: pointer;
}

.arch-ai-item__info {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: var(--app-text-xs);
}

.arch-ai-item__info span {
  font-size: var(--app-text-2xs);
  color: var(--td-text-color-placeholder);
}

.arch-empty {
  margin: 6px 0;
  text-align: center;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
}

@container (max-width: 1320px) {
  .arch-drawer {
    top: 132px;
  }
}

@media (max-width: 1360px) {
  .arch-drawer {
    top: 132px;
  }
}
</style>
