<template>
  <div
    class="office-view"
    :class="{ 'is-night': isNightMode }"
    @keydown="onGlobalKeydown"
  >
    <!-- ==================== 1. 顶部毛玻璃统计与控制栏（三列对称网格，搜索框严格居中） ==================== -->
    <header class="office-topbar glass-panel">
      <div class="office-topbar__left">
        <div class="office-topbar__brand">
          <span class="office-topbar__logo" aria-hidden="true">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M3 10l9-7 9 7v10a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V10Z" />
              <path d="M9 22V12h6v10" />
            </svg>
          </span>
          <div class="office-topbar__titles">
            <h1 class="office-topbar__title">{{ t('officeCollaboration.hud.title') }}</h1>
            <span class="office-topbar__subtitle">{{ scopeName }}</span>
          </div>
        </div>

        <OfficeIconButton
          icon="panel-left"
          label="展开或收起部门空间列表"
          shortcut="D"
          size="sm"
          :variant="leftDrawerOpen ? 'primary' : 'default'"
          @click="leftDrawerOpen = !leftDrawerOpen"
        />

        <div class="office-topbar__metrics">
          <div class="office-metric-pill">
            <span class="office-metric-pill__label">部门总数</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.totalDepartments }}</strong>
          </div>
          <div class="office-metric-pill">
            <span class="office-metric-pill__label">真人成员</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.humanCount }}</strong>
          </div>
          <div class="office-metric-pill is-ai">
            <span class="office-metric-pill__label">AI 数字员工</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.aiCount }}</strong>
          </div>
          <div class="office-metric-pill is-highlight">
            <span class="office-metric-pill__label">工作中</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.workingCount }}</strong>
          </div>
        </div>
      </div>

      <div class="office-topbar__search">
        <svg class="office-topbar__search-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="11" cy="11" r="7" />
          <path d="M20 20l-3.5-3.5" />
        </svg>
        <input
          ref="searchInputRef"
          :value="searchKeyword"
          type="text"
          class="office-topbar__search-input"
          placeholder="搜索部门、员工或 AI 数字员工..."
          @input="onSearchInput"
        />
        <OfficeIconButton
          v-if="searchKeyword"
          icon="close"
          label="清空搜索"
          size="sm"
          variant="ghost"
          @click="clearSearch"
        />
      </div>

      <div class="office-topbar__actions">
        <div v-if="showViewSwitcher" class="office-view-group" role="radiogroup" aria-label="视图切换">
          <OfficeIconButton
            icon="view-3d"
            label="等距 3D 陶土视图"
            shortcut="1"
            size="sm"
            :variant="viewMode === '3d' ? 'primary' : 'ghost'"
            @click="viewMode = '3d'"
          />
          <OfficeIconButton
            icon="view-2d"
            label="2D 建筑平面视图"
            shortcut="2"
            size="sm"
            :variant="viewMode === '2d' ? 'primary' : 'ghost'"
            @click="viewMode = '2d'"
          />
          <OfficeIconButton
            icon="view-list"
            label="员工编队列表视图"
            shortcut="3"
            size="sm"
            :variant="viewMode === 'list' ? 'primary' : 'ghost'"
            @click="viewMode = 'list'"
          />
        </div>

        <OfficeIconButton
          :icon="isNightMode ? 'sun' : 'moon'"
          :label="isNightMode ? '切换日间暖阳' : '切换静谧夜景'"
          size="sm"
          @click="toggleNightMode"
        />

        <div class="office-clock-badge" aria-label="当前时间">
          <span class="office-clock-badge__dot" :class="{ 'is-live': streaming }"></span>
          <span class="office-clock-badge__time">{{ liveClockHMS }}</span>
        </div>

        <OfficeIconButton
          icon="panel-right"
          label="展开或收起右侧详情抽屉"
          size="sm"
          :variant="rightDrawerOpen ? 'primary' : 'default'"
          @click="rightDrawerOpen = !rightDrawerOpen"
        />
      </div>
    </header>

    <!-- ==================== 2. 全幅居中 3D 主舞台 + 左右按需滑出的毛玻璃悬浮抽屉 ==================== -->
    <div class="office-grid">
      <div
        v-if="leftDrawerOpen"
        class="office-drawer-backdrop"
        @click="leftDrawerOpen = false"
      ></div>
      <!-- 左侧悬浮抽屉（默认收起不常驻，按 D 或点击顶栏/舞台按钮展开）：真实部门空间列表 -->
      <aside
        class="office-left glass-panel"
        :class="{ 'is-drawer-open': leftDrawerOpen }"
        aria-label="部门空间列表"
      >
        <div class="office-panel-head">
          <div class="office-panel-head__titles">
            <h2 class="office-panel-head__title">部门空间</h2>
            <span class="office-panel-head__count">{{ simSnapshot.filteredDepartments.length }}</span>
          </div>
          <div class="office-panel-head__btns">
            <OfficeIconButton
              v-if="canAudit"
              icon="bot"
              label="派驻部门共享 AI 数字员工"
              shortcut="A"
              size="sm"
              :disabled="!simSnapshot.departments.length"
              @click="openAISeatModal()"
            />
            <OfficeIconButton
              v-if="canAudit"
              icon="user-plus"
              :label="
                pendingJoinCount > 0
                  ? `添加真实员工入驻（有 ${pendingJoinCount} 条待审批申请）`
                  : '添加真实员工账号入驻部门'
              "
              shortcut="E"
              size="sm"
              :variant="pendingJoinCount > 0 ? 'active' : 'default'"
              :disabled="!simSnapshot.departments.length"
              @click="openHumanAddModal()"
            />
            <OfficeIconButton
              v-if="authStore.isCompanyAdmin"
              icon="plus"
              label="新增真实部门空间"
              shortcut="N"
              size="sm"
              variant="primary"
              @click="openCreateDeptModal"
            />
            <OfficeIconButton
              icon="close"
              label="收起部门空间抽屉"
              shortcut="Esc"
              size="sm"
              variant="ghost"
              @click="leftDrawerOpen = false"
            />
          </div>
        </div>

        <div v-if="simSnapshot.filteredDepartments.length" class="office-dept-list">
          <div
            v-for="dept in simSnapshot.filteredDepartments"
            :key="dept.id"
            class="office-dept-card"
            :class="{
              'is-selected':
                simSnapshot.selection?.kind === 'department' && simSnapshot.selection.id === dept.id,
            }"
            role="button"
            tabindex="0"
            @click="selectDepartment(dept.id)"
            @keydown.enter.prevent="selectDepartment(dept.id)"
          >
            <div class="office-dept-card__top">
              <span class="office-dept-card__dot" :style="{ backgroundColor: dept.color }"></span>
              <span class="office-dept-card__name">{{ dept.name }}</span>
              <span v-if="dept.aiCount > 0" class="office-dept-card__ai-tag">🤖 {{ dept.aiCount }}</span>
              <span class="office-dept-card__ratio">{{ dept.humanCount }}/{{ dept.capacity }}</span>
            </div>

            <div class="office-dept-card__bar">
              <div
                class="office-dept-card__fill"
                :style="{
                  width: `${dept.loadPercent}%`,
                  backgroundColor: dept.color,
                }"
              ></div>
            </div>

            <div class="office-dept-card__foot">
              <span class="office-dept-card__status" :class="`is-${dept.loadStatus}`">
                {{ dept.loadLabel }}
              </span>
              <div v-if="canAudit" class="office-dept-card__actions" @click.stop>
                <OfficeIconButton
                  icon="bot"
                  label="派驻该部门 AI 数字员工"
                  size="sm"
                  variant="ghost"
                  @click="openAISeatModal(dept.backendTenantId)"
                />
                <OfficeIconButton
                  icon="user-plus"
                  label="添加真实员工入驻该部门"
                  size="sm"
                  variant="ghost"
                  @click="openHumanAddModal(dept.backendTenantId)"
                />
                <OfficeIconButton
                  v-if="authStore.isCompanyAdmin"
                  icon="edit"
                  label="编辑该部门空间"
                  size="sm"
                  variant="ghost"
                  @click="openEditDeptModal(dept)"
                />
                <OfficeIconButton
                  v-if="authStore.isCompanyAdmin && !dept.isHq"
                  icon="trash"
                  label="封存移除该部门"
                  size="sm"
                  variant="danger"
                  @click="requestDeleteDept(dept)"
                />
              </div>
            </div>
          </div>
        </div>

        <div v-else class="office-panel-empty">
          <p class="office-panel-empty__text">
            {{ searchKeyword ? '未找到匹配的部门或成员' : '暂无部门，点击下方图标创建第一个部门' }}
          </p>
        </div>

        <div v-if="authStore.isCompanyAdmin" class="office-left__footer">
          <OfficeIconButton
            icon="plus"
            label="新增真实部门空间"
            shortcut="N"
            size="lg"
            variant="primary"
            @click="openCreateDeptModal"
          />
        </div>
      </aside>

      <!-- 中栏 1fr：等距 3D 陶土主舞台（含 2D / 列表切换与空数据引导） -->
      <main class="office-center glass-panel">
        <div
          ref="sceneHost"
          class="office-view__stage"
          :class="{ 'is-hidden': effectiveMode !== '3d' }"
        ></div>

        <div v-if="effectiveMode === '3d'" class="office-stage-controls">
          <OfficeIconButton
            icon="panel-left"
            label="部门空间抽屉"
            shortcut="D"
            size="sm"
            :variant="leftDrawerOpen ? 'primary' : 'default'"
            @click="leftDrawerOpen = !leftDrawerOpen"
          />
          <OfficeIconButton
            icon="reset"
            label="重置 50°/45° 等距居中视角"
            shortcut="R"
            size="sm"
            @click="onResetCamera"
          />
          <OfficeIconButton
            icon="focus"
            label="特写聚焦当前选中对象"
            shortcut="F"
            size="sm"
            :disabled="!simSnapshot.selection"
            @click="onFocusSelected"
          />
        </div>

        <div v-if="simSnapshot.departments.length === 0 && !loading" class="office-empty-guide glass-panel">
          <div class="office-empty-guide__badge" aria-hidden="true">
            <svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.8">
              <path d="M12 3l8 4.5v9L12 21l-8-4.5v-9L12 3Z" />
              <path d="M12 8v8M8 12h8" />
            </svg>
          </div>
          <h3 class="office-empty-guide__title">欢迎来到数字陶土办公室</h3>
          <p class="office-empty-guide__desc">
            当前暂无活跃办公分区，点击下方图标添加第一个部门，即刻开启等距 3D 办公协同。
          </p>
          <OfficeIconButton
            v-if="authStore.isCompanyAdmin"
            icon="plus"
            label="添加第一个部门"
            shortcut="N"
            size="lg"
            variant="primary"
            @click="openCreateDeptModal"
          />
        </div>

        <!-- 2D 平面图 / 列表降级视图 -->
        <Office2DFloorPlan
          v-if="effectiveMode === '2d'"
          class="office-embedded-alt"
          :members="simMappedMembers"
          :screen-saver="screenSaver"
          :selected-ids="selectedIds"
          :selectable="canBatch"
          :campus-view="campusView"
          :active-floor="activeFloor"
          :floors="campusFloors"
          :rooms="simMappedRooms"
          :rooms-by-floor="campusRoomsByFloor"
          @pick="onPickAltMember"
          @pick-room="onPickAltRoom"
        />
        <OfficeMemberList
          v-else-if="effectiveMode === 'list'"
          class="office-embedded-alt"
          :members="simMappedMembers"
          :selected-ids="selectedIds"
          :selectable="canBatch"
          @pick="onPickAltMember"
          @toggle-select="toggleSelect"
          @toggle-select-all="setSelection"
          @bulk-directive="openBulkDrawer"
        />

        <div v-if="degraded" class="office-view__degrade">
          <t-icon name="info-circle" />
          <span>{{ t('officeCollaboration.degradedNotice') }}</span>
          <OfficeIconButton icon="reset" :label="t('officeCollaboration.retryWebGL')" size="sm" @click="retryWebGL" />
        </div>
      </main>

      <!-- 右栏 300px（窄窗口 < 1200px 自动收起为右侧抽屉）：选中部门 / 真人成员 / AI 数字员工详情卡 -->
      <div
        v-if="rightDrawerOpen"
        class="office-right-backdrop"
        @click="rightDrawerOpen = false"
      ></div>
      <aside
        class="office-right glass-panel"
        :class="{ 'is-drawer-open': rightDrawerOpen }"
        aria-label="选中详情面板"
      >
        <div class="office-panel-head">
          <h2 class="office-panel-head__title">
            {{
              selectedEmployee
                ? selectedEmployee.isAI
                  ? 'AI 数字员工详情'
                  : '员工账号详情'
                : selectedDepartment
                  ? '部门空间详情'
                  : '详情面板'
            }}
          </h2>
          <div class="office-panel-head__btns">
            <OfficeIconButton
              class="office-right__close-btn"
              icon="close"
              label="收起详情抽屉"
              size="sm"
              variant="ghost"
              @click="rightDrawerOpen = false"
            />
          </div>
        </div>

        <!-- 态 A1：选中【AI 数字员工】（独立于真人账号业务流） -->
        <div v-if="selectedEmployee && selectedEmployee.isAI" class="office-detail">
          <div class="office-detail__hero is-ai-hero">
            <span class="office-detail__avatar is-ai-avatar">🤖</span>
            <div class="office-detail__identity">
              <h3 class="office-detail__name">{{ selectedEmployee.name }}</h3>
              <span class="office-detail__sub">
                {{ selectedEmployee.seatKind === 'ai_automation' ? '流程自动化数字员工' : '共享智能体数字员工' }}
              </span>
            </div>
          </div>

          <div class="office-detail__kv">
            <div class="office-detail__row">
              <span class="office-detail__key">运行状态</span>
              <span class="office-detail__status-pill is-ai-pill">
                {{ selectedEmployee.screenBadge || EMPLOYEE_STATUS_META[selectedEmployee.status].label }}
              </span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">派驻部门</span>
              <span class="office-detail__val">{{ selectedEmployeeDept?.name || '未分配' }}</span>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">AI 数字员工交互与席位管理</span>
            <div class="office-detail__icon-bar">
              <OfficeIconButton
                icon="focus"
                label="镜头聚焦 AI 全息工位"
                size="md"
                @click="onFocusSelected"
              />
              <OfficeIconButton
                v-if="selectedEmployee.backendUserId"
                icon="directive"
                label="向该 AI 数字员工派发指令或确认执行"
                size="md"
                variant="primary"
                @click="onPickMember(selectedEmployee.backendUserId)"
              />
              <OfficeIconButton
                v-if="canAudit"
                icon="bot"
                label="管理本部门 AI 数字员工上下架"
                size="md"
                @click="openAISeatModal(selectedEmployee.backendDeptTenantId)"
              />
              <OfficeIconButton
                v-if="canAudit"
                icon="trash"
                label="从本部门撤下该 AI 数字员工"
                size="md"
                variant="danger"
                @click="requestRemoveAISeat(selectedEmployee)"
              />
            </div>
          </div>
        </div>

        <!-- 态 A2：选中【真实员工账号】（走真实岗位档案、批示时间轴、跨部调岗与离职交接） -->
        <div v-else-if="selectedEmployee" class="office-detail">
          <div class="office-detail__hero">
            <span
              class="office-detail__avatar"
              :style="{ backgroundColor: selectedEmployeeDept?.color || '#8FC9BE' }"
            >
              {{ selectedEmployee.name.slice(0, 1) }}
            </span>
            <div class="office-detail__identity">
              <h3 class="office-detail__name">{{ selectedEmployee.name }}</h3>
              <span class="office-detail__sub">
                {{
                  selectedEmployee.backendUserId && selectedDeptManagerIds.has(selectedEmployee.backendUserId)
                    ? `🛡️ 部门管理员 · ${selectedEmployee.role}`
                    : selectedEmployee.role
                }}
              </span>
            </div>
          </div>

          <div class="office-detail__kv">
            <div class="office-detail__row">
              <span class="office-detail__key">实时状态</span>
              <span
                class="office-detail__status-pill"
                :style="{
                  color: EMPLOYEE_STATUS_META[selectedEmployee.status].color,
                  backgroundColor: EMPLOYEE_STATUS_META[selectedEmployee.status].bg,
                }"
              >
                {{ EMPLOYEE_STATUS_META[selectedEmployee.status].badge }}
                {{ selectedEmployee.screenBadge || EMPLOYEE_STATUS_META[selectedEmployee.status].label }}
              </span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">所属部门</span>
              <span class="office-detail__val">{{ selectedEmployeeDept?.name || '未分配' }}</span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">待办批示</span>
              <strong class="office-detail__num">{{ selectedEmployee.pendingDirectiveCount ?? 0 }}</strong>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">真实员工业务操作</span>
            <div class="office-detail__icon-bar">
              <OfficeIconButton
                icon="focus"
                label="镜头聚焦员工"
                size="md"
                @click="onFocusSelected"
              />
              <OfficeIconButton
                v-if="selectedEmployee.backendUserId"
                icon="directive"
                :label="
                  selectedEmployee.backendUserId === authStore.user?.id
                    ? '打开我的个人控制台'
                    : canAudit
                      ? '查看推进时间轴与下发工作批示'
                      : '查看同僚工作状态摘要'
                "
                size="md"
                variant="primary"
                @click="onPickMember(selectedEmployee.backendUserId)"
              />
              <OfficeIconButton
                v-if="canAudit"
                icon="edit"
                label="修改员工岗位头衔与固定工位"
                size="md"
                @click="openHumanEditModal(selectedEmployee)"
              />
              <OfficeIconButton
                v-if="authStore.isCompanyAdmin && !selectedEmployeeDept?.isHq && selectedEmployee.backendUserId"
                icon="shield"
                :variant="selectedDeptManagerIds.has(selectedEmployee.backendUserId) ? 'active' : 'default'"
                :label="
                  selectedDeptManagerIds.has(selectedEmployee.backendUserId)
                    ? '取消该员工的部门管理员权限'
                    : '任命该员工为本部门管理员'
                "
                size="md"
                @click="toggleSelectedEmployeeManager"
              />
              <OfficeIconButton
                v-if="authStore.isCompanyAdmin && selectedEmployee.backendUserId !== authStore.user?.id"
                icon="transfer"
                label="办理跨部门调岗（真实权限迁移）"
                size="md"
                @click="openHumanLifecycle('transfer', selectedEmployee)"
              />
              <OfficeIconButton
                v-if="authStore.isCompanyAdmin && selectedEmployee.backendUserId !== authStore.user?.id"
                icon="trash"
                label="办理离职与知识资产交接"
                size="md"
                variant="danger"
                @click="openHumanLifecycle('offboard', selectedEmployee)"
              />
            </div>
          </div>
        </div>

        <!-- 态 B：选中【部门空间】（真人成员列表与 AI 数字员工列表清晰分栏展示） -->
        <div v-else-if="selectedDepartment" class="office-detail">
          <div class="office-detail__hero">
            <span
              class="office-detail__avatar"
              :style="{ backgroundColor: selectedDepartment.color }"
            >
              {{ selectedDepartment.name.slice(0, 1) }}
            </span>
            <div class="office-detail__identity">
              <h3 class="office-detail__name">{{ selectedDepartment.name }}</h3>
              <span class="office-detail__sub">{{ selectedDepartment.loadLabel }}</span>
            </div>
          </div>

          <p class="office-detail__desc">{{ selectedDepartment.description }}</p>

          <div class="office-detail__kv">
            <div class="office-detail__row">
              <span class="office-detail__key">真人成员 / 上限</span>
              <strong class="office-detail__num">
                {{ selectedDepartment.humanCount }} / {{ selectedDepartment.capacity }}
              </strong>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">已派驻 AI 员工</span>
              <strong class="office-detail__num">{{ selectedDepartment.aiCount }}</strong>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">空间负载</span>
              <strong class="office-detail__num">{{ selectedDepartment.loadPercent }}%</strong>
            </div>
          </div>

          <!-- 分区 1：真人账号成员 -->
          <div class="office-detail__section">
            <div class="office-detail__sec-head">
              <span class="office-detail__sec-title">真人成员 ({{ selectedDeptHumans.length }})</span>
              <OfficeIconButton
                v-if="canAudit"
                icon="user-plus"
                label="添加真实员工账号入驻本部门"
                size="sm"
                variant="primary"
                @click="openHumanAddModal(selectedDepartment.backendTenantId)"
              />
            </div>

            <div v-if="selectedDeptHumans.length" class="office-mini-roster">
              <div
                v-for="emp in selectedDeptHumans"
                :key="emp.id"
                class="office-mini-emp"
                role="button"
                tabindex="0"
                @click="selectEmployee(emp.id)"
                @keydown.enter.prevent="selectEmployee(emp.id)"
              >
                <span class="office-mini-emp__badge">{{ EMPLOYEE_STATUS_META[emp.status].badge }}</span>
                <div class="office-mini-emp__info">
                  <span class="office-mini-emp__name">{{ emp.name }}</span>
                  <span class="office-mini-emp__role">{{ emp.role }}</span>
                </div>
                <OfficeIconButton
                  v-if="authStore.isCompanyAdmin && emp.backendUserId !== authStore.user?.id"
                  icon="transfer"
                  label="跨部门调岗"
                  size="sm"
                  variant="ghost"
                  @click.stop="openHumanLifecycle('transfer', emp)"
                />
              </div>
            </div>
            <p v-else class="office-detail__empty-hint">暂无真人成员，点击右侧图标添加真实员工账号。</p>
          </div>

          <!-- 分区 2：独立共享 AI 数字员工席位 -->
          <div class="office-detail__section">
            <div class="office-detail__sec-head">
              <span class="office-detail__sec-title">AI 数字员工 ({{ selectedDeptAIs.length }})</span>
              <OfficeIconButton
                v-if="canAudit"
                icon="bot"
                label="派驻或管理本部门共享 AI 数字员工"
                size="sm"
                @click="openAISeatModal(selectedDepartment.backendTenantId)"
              />
            </div>

            <div v-if="selectedDeptAIs.length" class="office-mini-roster">
              <div
                v-for="ai in selectedDeptAIs"
                :key="ai.id"
                class="office-mini-emp is-ai-row"
                role="button"
                tabindex="0"
                @click="selectEmployee(ai.id)"
                @keydown.enter.prevent="selectEmployee(ai.id)"
              >
                <span class="office-mini-emp__badge">🤖</span>
                <div class="office-mini-emp__info">
                  <span class="office-mini-emp__name">{{ ai.name }}</span>
                  <span class="office-mini-emp__role">{{ ai.screenBadge || ai.role }}</span>
                </div>
                <OfficeIconButton
                  v-if="ai.backendUserId"
                  icon="directive"
                  label="向该 AI 数字员工派单"
                  size="sm"
                  variant="ghost"
                  @click.stop="onPickMember(ai.backendUserId)"
                />
              </div>
            </div>
            <p v-else class="office-detail__empty-hint">
              暂未派驻共享 AI 数字员工，点击右侧机器人图标即可从共享智能体/自动化中上架。
            </p>
          </div>

          <div v-if="authStore.isCompanyAdmin" class="office-detail__section">
            <span class="office-detail__sec-title">部门操作</span>
            <div class="office-detail__icon-bar">
              <OfficeIconButton
                icon="focus"
                label="镜头聚焦该房间"
                size="md"
                @click="onFocusSelected"
              />
              <OfficeIconButton
                icon="edit"
                label="修改部门名称/配色/上限"
                size="md"
                @click="openEditDeptModal(selectedDepartment)"
              />
              <OfficeIconButton
                v-if="!selectedDepartment.isHq"
                icon="trash"
                label="封存停用该部门"
                size="md"
                variant="danger"
                @click="requestDeleteDept(selectedDepartment)"
              />
            </div>
          </div>
        </div>

        <div v-else class="office-panel-empty">
          <p class="office-panel-empty__text">点击左侧列表或 3D 房间/小人查看详情</p>
        </div>
      </aside>
    </div>

    <!-- ==================== 3. 底部实时统计状态栏 + 纯图标快捷操作栏 ==================== -->
    <footer class="office-statusbar glass-panel">
      <div class="office-statusbar__stats">
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-online"></span>
          <span class="office-stat-item__label">在线席位</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.onlineCount }}</strong>
        </div>
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-ai"></span>
          <span class="office-stat-item__label">AI 员工</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.aiCount }}</strong>
        </div>
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-dept"></span>
          <span class="office-stat-item__label">活跃部门</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.totalDepartments }}</strong>
        </div>
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-load"></span>
          <span class="office-stat-item__label">平均负载</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.avgLoadPercent }}%</strong>
        </div>
      </div>

      <div class="office-statusbar__actions">
        <OfficeIconButton
          v-if="authStore.isCompanyAdmin"
          icon="plus"
          label="新增部门空间"
          shortcut="N"
          size="sm"
          @click="openCreateDeptModal"
        />
        <OfficeIconButton
          v-if="canAudit"
          icon="user-plus"
          label="添加真实员工账号"
          shortcut="E"
          size="sm"
          :disabled="!simSnapshot.departments.length"
          @click="openHumanAddModal()"
        />
        <OfficeIconButton
          v-if="canAudit"
          icon="bot"
          label="派驻部门共享 AI 数字员工"
          shortcut="A"
          size="sm"
          :disabled="!simSnapshot.departments.length"
          @click="openAISeatModal()"
        />
        <OfficeIconButton
          v-if="authStore.isCompanyAdmin"
          icon="palette"
          label="企业品牌与办公室外观配置"
          size="sm"
          @click="openBrandConfig"
        />
        <OfficeIconButton
          icon="reset"
          label="重置等距镜头"
          shortcut="R"
          size="sm"
          @click="onResetCamera"
        />
        <OfficeIconButton
          icon="sparkles"
          label="唤醒统一 AI 助手对话舱"
          shortcut="⌘J"
          size="sm"
          :variant="chatDockOpen || assistantStore.visible ? 'primary' : 'default'"
          @click="chatDockOpen = !chatDockOpen"
        />
        <OfficeIconButton
          icon="folder"
          label="本地文件夹项目工作区"
          size="sm"
          :variant="localProjectStore.hasProject ? 'active' : 'default'"
          @click="localProjectStore.openWorkspaceModal()"
        />
        <OfficeIconButton
          v-if="canAudit"
          icon="ledger"
          label="上级指令追溯台账"
          size="sm"
          @click="openLedger()"
        />
        <OfficeIconButton
          icon="console"
          label="展开个人控制台"
          size="sm"
          @click="consoleVisible = true"
        />
      </div>
    </footer>

    <!-- 可唤醒悬浮统一 AI 助手对话舱 -->
    <div v-if="chatDockOpen || isUnassigned" class="office-floating-chat">
      <OfficeBottomChatBar />
    </div>

    <UnassignedReceptionCard v-if="isUnassigned" />

    <!-- 企业既有协同抽屉（兼容真人批示时间轴与 AI 数字员工指令确认执行） -->
    <EmployeeActivityDrawer
      v-model:visible="drawerVisible"
      :tenant-id="tenantId"
      :target-user-id="drawerUserId"
      :batch-user-ids="batchMode ? selectedIds : []"
      :peer-mode="peerMode"
      @directive-sent="onDirectiveSent"
      @open-ledger="openLedger"
    />

    <!-- 原有真实员工跨部门调岗与离职资产交接向导 -->
    <MemberLifecycleDialog
      v-model:visible="lifecycleVisible"
      :mode="lifecycleMode"
      :member="lifecycleTarget"
      @completed="onConfigUpdated"
    />

    <OfficeConfigDrawer
      v-model:visible="configVisible"
      :tenant-id="tenantId"
      :preset-dept-tenant-id="deptTenantId || undefined"
      :company-admin="authStore.isCompanyAdmin"
      :department-admin="authStore.isDepartmentAdmin"
      :initial-tab="configInitialTab"
      @updated="onConfigUpdated"
    />

    <DirectiveAuditLedgerModal
      v-model:visible="ledgerVisible"
      :tenant-id="tenantId"
      :preset-target-user-id="ledgerPresetUser"
    />

    <PersonalConsoleOverlay v-model:visible="consoleVisible" @open-panel="openBusinessPanel" />

    <OfficeBusinessPanel
      :visible="businessPanelVisible"
      :title="businessPanelTitle"
      :description="businessPanelDescription"
      :items="businessPanelItems"
      :loading="businessPanelLoading"
      @close="businessPanelVisible = false"
      @open-full="openBusinessFull"
      @ask-assistant="askBusinessAssistant"
      @open-item="openBusinessItem"
    />

    <!-- 严格分流的三套真实后端业务弹窗（部门空间 / 真实员工账号 / 共享 AI 数字员工） -->
    <OfficeCrudModals
      :mode="modalMode"
      :tenant-id="tenantId"
      :company-admin="authStore.isCompanyAdmin"
      :can-manage="canAudit"
      :can-create-system-user="canCreateSystemUser"
      :departments="simSnapshot.departments"
      :editing-dept="editingDept"
      :editing-emp="editingEmp"
      :preset-dept-tenant-id="presetDeptTenantId"
      :confirm-title="confirmTitle"
      :confirm-message="confirmMessage"
      @close="modalMode = 'none'"
      @submit-dept="handleDeptSubmit"
      @refresh-backend="onConfigUpdated"
      @confirm-delete="handleConfirmDelete"
      @go-agents="goAgentsPage"
      @open-config="configVisible = true"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { useRoute, useRouter } from 'vue-router'

import { useAuthStore } from '@/stores/auth'
import { useOfficeCollaborationStore } from '@/stores/officeCollaboration'
import { useAssistantStore } from '@/stores/assistant'
import { useLocalProjectStore } from '@/stores/localProject'
import type { MonitorTextProvider } from '@/components/office3d/MonitorScreenRenderer'
import {
  assignCampusSeats,
  campusFloors as buildCampusFloors,
  campusLayoutSignature,
  campusPageOfSlot,
  campusPlanForFloor,
  campusRoomsKey,
  campusSeatSortKey,
  type CampusRoom,
  type CampusViewMode,
} from '@/components/office3d/officeCampusModel'
import Office2DFloorPlan from '@/components/office3d/Office2DFloorPlan.vue'
import OfficeMemberList from '@/components/office3d/OfficeMemberList.vue'
import EmployeeActivityDrawer from '@/components/office3d/EmployeeActivityDrawer.vue'
import DirectiveAuditLedgerModal from '@/components/office3d/DirectiveAuditLedgerModal.vue'
import OfficeConfigDrawer from '@/components/office3d/OfficeConfigDrawer.vue'
import OfficeIconButton from '@/components/office3d/OfficeIconButton.vue'
import OfficeCrudModals, { type OfficeModalMode } from '@/components/office3d/OfficeCrudModals.vue'
import MemberLifecycleDialog, {
  type LifecycleMemberTarget,
} from '@/components/settings/MemberLifecycleDialog.vue'
import {
  EMPLOYEE_STATUS_META,
  OfficeSimEngine,
  type SimDepartmentView,
  type SimEmployee,
  type SimEmployeeStatus,
  type SimRenderSnapshot,
} from '@/components/office3d/officeSimEngine'
import type { OfficeIsometricStageHandle } from '@/components/office3d/OfficeIsometricStage'
import OfficeBottomChatBar from '@/components/office-shell/OfficeBottomChatBar.vue'
import PersonalConsoleOverlay from '@/components/office-shell/PersonalConsoleOverlay.vue'
import OfficeBusinessPanel from '@/components/office-shell/OfficeBusinessPanel.vue'
import UnassignedReceptionCard from '@/components/office-shell/UnassignedReceptionCard.vue'
import type { OfficeSceneHandle } from '@/components/office3d/OfficeScene'
import {
  brandInputFrom,
  brandVersionOf,
  closeLogoBitmap,
  loadLogoBitmap,
  normalizeAccentColor,
  type OfficeLogoBitmap,
} from '@/components/office3d/officeBrandModel'
import type { OfficePresenceItem, SupervisorDirective } from '@/api/officeCollaboration'
import { getDirectiveInbox } from '@/api/officeCollaboration'
import {
  createDepartment,
  listDepartmentManagers,
  listPendingJoinRequests,
  setDepartmentManager,
  setDepartmentStatus,
  unsetDepartmentManager,
} from '@/api/organization/departments'
import {
  getOfficeAISeats,
  updateOfficeAISeats,
  updateOfficeDepartment,
} from '@/api/officeConfig'
import { listKnowledgeBases } from '@/api/knowledge-base'
import { listAutomations } from '@/api/automation'
import { listDocumentWorkflowsForScope } from '@/api/document-workflow'
import { useAssistantPageContext } from '@/composables/useAssistantPageContext'

const store = useOfficeCollaborationStore()
const authStore = useAuthStore()
const assistantStore = useAssistantStore()
const localProjectStore = useLocalProjectStore()
const { t, te } = useI18n()
const router = useRouter()
const route = useRoute()

const sceneHost = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const scene = ref<OfficeSceneHandle | null>(null)
const isoStage = shallowRef<OfficeIsometricStageHandle | null>(null)

const ledgerVisible = ref(false)
const ledgerPresetUser = ref('')
const consoleVisible = ref(false)
const configVisible = ref(false)
const configInitialTab = ref<'brand' | 'seats'>('brand')
const chatDockOpen = ref(false)
const leftDrawerOpen = ref(false)
const rightDrawerOpen = ref(false)
const isNightMode = ref(false)

// 原有真实员工跨部门调岗与离职向导状态
const lifecycleVisible = ref(false)
const lifecycleMode = ref<'transfer' | 'offboard'>('transfer')
const lifecycleTarget = ref<LifecycleMemberTarget | null>(null)

const canCreateSystemUser = computed(() =>
  Boolean(authStore.isCompanyAdmin || authStore.isSystemAdmin),
)
const pendingJoinCount = ref(0)
const selectedDeptManagerIds = ref<Set<string>>(new Set())

const nowRef = ref(new Date())
let clockTimer: number | null = null
const liveClockHMS = computed(() => {
  const d = nowRef.value
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
})

// ==================== 100% 权威真实后端态势投影引擎 ====================
const tenantId = computed(() => authStore.effectiveTenantId ?? 0)
const simEngine = new OfficeSimEngine({
  scopeKey: `tenant-${tenantId.value || 'guest'}`,
})
const simSnapshot = ref<SimRenderSnapshot>(simEngine.getSnapshot())

const unsubscribeSim = simEngine.subscribe((snap) => {
  simSnapshot.value = snap
  isoStage.value?.syncFromSnapshot(snap)
})

watch(tenantId, (nextTenant) => {
  simEngine.setScopeKey(`tenant-${nextTenant || 'guest'}`)
})

const selectedDepartment = computed<SimDepartmentView | null>(() => {
  const sel = simSnapshot.value.selection
  if (sel?.kind === 'department') {
    return simSnapshot.value.departments.find((d) => d.id === sel.id) ?? null
  }
  return null
})

const selectedEmployee = computed<SimEmployee | null>(() => {
  const sel = simSnapshot.value.selection
  if (sel?.kind === 'employee') {
    return simSnapshot.value.employees.find((e) => e.id === sel.id) ?? null
  }
  return null
})

const selectedEmployeeDept = computed<SimDepartmentView | null>(() => {
  const emp = selectedEmployee.value
  if (!emp) return null
  return simSnapshot.value.departments.find((d) => d.id === emp.deptId) ?? null
})

const selectedDeptHumans = computed<SimEmployee[]>(() => {
  const dept = selectedDepartment.value
  if (!dept) return []
  return simSnapshot.value.employees.filter((e) => e.deptId === dept.id && !e.isAI)
})

const selectedDeptAIs = computed<SimEmployee[]>(() => {
  const dept = selectedDepartment.value
  if (!dept) return []
  return simSnapshot.value.employees.filter((e) => e.deptId === dept.id && e.isAI)
})

// ==================== 严格分流的三套真实后端业务动作 ====================
const modalMode = ref<OfficeModalMode>('none')
const editingDept = ref<SimDepartmentView | null>(null)
const editingEmp = ref<SimEmployee | null>(null)
const presetDeptTenantId = ref<number | undefined>(undefined)
const confirmTitle = ref('')
const confirmMessage = ref('')
let pendingDangerAction:
  | { kind: 'archive-dept'; deptId: number; deptName: string }
  | { kind: 'remove-ai'; emp: SimEmployee }
  | null = null

function openCreateDeptModal() {
  editingDept.value = null
  modalMode.value = 'dept-create'
}

function openEditDeptModal(dept: SimDepartmentView) {
  editingDept.value = dept
  modalMode.value = 'dept-edit'
}

function openHumanAddModal(targetBackendDeptId?: number) {
  presetDeptTenantId.value =
    targetBackendDeptId || selectedDepartment.value?.backendTenantId || tenantId.value
  modalMode.value = 'human-add'
}

function openHumanEditModal(emp: SimEmployee) {
  if (emp.isAI) return
  editingEmp.value = emp
  modalMode.value = 'human-edit'
}

function openHumanLifecycle(mode: 'transfer' | 'offboard', emp: SimEmployee) {
  if (emp.isAI || !emp.backendUserId) return
  const dept = simSnapshot.value.departments.find((d) => d.id === emp.deptId)
  lifecycleMode.value = mode
  lifecycleTarget.value = {
    user_id: emp.backendUserId,
    username: emp.name,
    department_id: emp.backendDeptTenantId || dept?.backendTenantId,
    department_name: dept?.name,
  }
  lifecycleVisible.value = true
}

function openAISeatModal(targetBackendDeptId?: number) {
  presetDeptTenantId.value =
    targetBackendDeptId ||
    selectedDepartment.value?.backendTenantId ||
    selectedEmployee.value?.backendDeptTenantId ||
    tenantId.value
  modalMode.value = 'ai-seats'
}

function openBrandConfig() {
  configInitialTab.value = 'brand'
  configVisible.value = true
}

function goAgentsPage() {
  modalMode.value = 'none'
  void router.push('/platform/agents')
}

function requestDeleteDept(dept: SimDepartmentView) {
  if (!dept.backendTenantId || dept.isHq) return
  pendingDangerAction = {
    kind: 'archive-dept',
    deptId: dept.backendTenantId,
    deptName: dept.name,
  }
  confirmTitle.value = '确认封存移除部门'
  confirmMessage.value = `确定封存停用部门「${dept.name}」吗？停用后该部门 3D 房间将从办公室收缩隐藏（历史数据保留）。`
  modalMode.value = 'confirm-delete'
}

function requestRemoveAISeat(emp: SimEmployee) {
  if (!emp.isAI || !emp.aiEntityId) return
  pendingDangerAction = { kind: 'remove-ai', emp }
  confirmTitle.value = '确认下架 AI 数字员工'
  confirmMessage.value = `确定从当前部门撤下 AI 数字员工「${emp.name}」吗？（智能体/自动化本体不会被删除，随时可重新派驻）`
  modalMode.value = 'confirm-delete'
}

async function handleDeptSubmit(payload: {
  name: string
  color: string
  capacity: number
  description: string
  floorNo: number
  zoneStyle: string
}) {
  const currentMode = modalMode.value
  modalMode.value = 'none'
  if (!tenantId.value) return

  if (currentMode === 'dept-create') {
    try {
      const res = await createDepartment(payload.name)
      const createdDept = res?.department ?? res?.data?.department ?? res?.data ?? res
      const newTenantId = Number(createdDept?.id ?? 0)
      if (newTenantId > 0) {
        const createdCfg = createdDept?.office_config
        const resolvedFloor =
          payload.floorNo >= 1
            ? payload.floorNo
            : (createdCfg?.floor_no && createdCfg.floor_no >= 1 ? createdCfg.floor_no : 1)
        const resolvedSort =
          typeof createdCfg?.sort_order === 'number'
            ? createdCfg.sort_order
            : (simSnapshot.value.departments.length + 1) * 10
        simEngine.setDepartmentRoomMeta(newTenantId, {
          capacity: payload.capacity,
          description: payload.description,
        })
        await updateOfficeDepartment(tenantId.value, newTenantId, {
          name: payload.name,
          office_config: {
            zone_color: payload.color,
            floor_no: resolvedFloor,
            sort_order: resolvedSort,
            zone_style: payload.zoneStyle || createdCfg?.zone_style || 'modern_glass',
          },
        })
        await onConfigUpdated()
        simEngine.select({ kind: 'department', id: `dept-${newTenantId}` })
        MessagePlugin.success(`真实部门「${payload.name}」已创建`)
      }
    } catch (err: any) {
      MessagePlugin.error(err?.message || '创建部门失败')
    }
  } else if (currentMode === 'dept-edit' && editingDept.value?.backendTenantId) {
    const targetId = editingDept.value.backendTenantId
    const preservedFloor =
      payload.floorNo >= 1 ? payload.floorNo : (editingDept.value.floorNo || 1)
    const preservedSort =
      typeof editingDept.value.sortOrder === 'number' ? editingDept.value.sortOrder : 10
    const preservedStyle =
      payload.zoneStyle || editingDept.value.zoneStyle || 'modern_glass'
    try {
      simEngine.setDepartmentRoomMeta(targetId, {
        capacity: payload.capacity,
        description: payload.description,
      })
      await updateOfficeDepartment(tenantId.value, targetId, {
        name: payload.name,
        office_config: {
          zone_color: payload.color,
          floor_no: preservedFloor,
          sort_order: preservedSort,
          zone_style: preservedStyle,
        },
      })
      await onConfigUpdated()
      MessagePlugin.success(`部门「${payload.name}」已更新`)
    } catch (err: any) {
      MessagePlugin.error(err?.message || '更新部门失败')
    }
  }
}

async function handleConfirmDelete() {
  const action = pendingDangerAction
  pendingDangerAction = null
  modalMode.value = 'none'
  if (!action) return

  if (action.kind === 'archive-dept') {
    try {
      await setDepartmentStatus(action.deptId, 'disabled')
      await onConfigUpdated()
      MessagePlugin.success(`已封存部门「${action.deptName}」`)
    } catch (err: any) {
      MessagePlugin.error(err?.message || '封存部门失败')
    }
  } else if (action.kind === 'remove-ai') {
    const emp = action.emp
    const deptId = emp.backendDeptTenantId
    if (!tenantId.value || !deptId || !emp.aiEntityId) return
    try {
      const resp = await getOfficeAISeats(
        tenantId.value,
        authStore.isCompanyAdmin ? deptId : undefined,
      )
      const data = resp?.data || resp
      const nextAgents = (data?.agents || [])
        .filter((a: any) => a.office_seat_enabled && a.id !== emp.aiEntityId)
        .map((a: any) => a.id)
      const nextAutos = (data?.automations || [])
        .filter((au: any) => au.office_seat_enabled && au.id !== emp.aiEntityId)
        .map((au: any) => au.id)
      await updateOfficeAISeats(
        tenantId.value,
        authStore.isCompanyAdmin ? deptId : undefined,
        { agent_ids: nextAgents, automation_ids: nextAutos },
      )
      await onConfigUpdated()
      MessagePlugin.success(`已从部门撤下 AI 数字员工「${emp.name}」`)
    } catch (err: any) {
      MessagePlugin.error(err?.message || '撤下 AI 数字员工失败')
    }
  }
}

function selectDepartment(deptId: string) {
  simEngine.select({ kind: 'department', id: deptId })
  leftDrawerOpen.value = false
  rightDrawerOpen.value = true
}

function selectEmployee(empId: string) {
  simEngine.select({ kind: 'employee', id: empId })
  leftDrawerOpen.value = false
  rightDrawerOpen.value = true
}

function onSearchInput(ev: Event) {
  const val = (ev.target as HTMLInputElement).value
  searchKeyword.value = val
  simEngine.setSearchQuery(val)
}

function clearSearch() {
  searchKeyword.value = ''
  simEngine.setSearchQuery('')
}

function toggleNightMode() {
  isNightMode.value = !isNightMode.value
  isoStage.value?.setNightMode(isNightMode.value)
}

function onFocusSelected() {
  if (simSnapshot.value.selection) {
    isoStage.value?.focusEntity(simSnapshot.value.selection)
  }
}

function onGlobalKeydown(ev: KeyboardEvent) {
  const tag = (ev.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') {
    if (ev.key === 'Escape') {
      ;(ev.target as HTMLElement).blur()
    }
    return
  }
  if (ev.key === 'Escape') {
    if (modalMode.value !== 'none') modalMode.value = 'none'
    else if (chatDockOpen.value) chatDockOpen.value = false
    else if (leftDrawerOpen.value) leftDrawerOpen.value = false
    else if (rightDrawerOpen.value) rightDrawerOpen.value = false
    return
  }
  if (ev.metaKey || ev.ctrlKey || ev.altKey) return
  const k = ev.key.toLowerCase()
  if (k === 'd') {
    ev.preventDefault()
    leftDrawerOpen.value = !leftDrawerOpen.value
  } else if (k === 'n' && authStore.isCompanyAdmin) {
    ev.preventDefault()
    openCreateDeptModal()
  } else if (k === 'e' && canAudit.value && simSnapshot.value.departments.length > 0) {
    ev.preventDefault()
    openHumanAddModal()
  } else if (k === 'a' && canAudit.value && simSnapshot.value.departments.length > 0) {
    ev.preventDefault()
    openAISeatModal()
  } else if (k === 'r') {
    ev.preventDefault()
    onResetCamera()
  } else if (k === 'f') {
    ev.preventDefault()
    onFocusSelected()
  }
}

// ==================== 高频业务内嵌面板与既有企业能力桥接 ====================
type PanelKind = 'knowledge-bases' | 'automations' | 'document-workflows' | 'my-collaboration'
const businessPanelVisible = ref(false)
const businessPanelKind = ref<PanelKind>('document-workflows')

const PANEL_PATHS: Record<string, PanelKind> = {
  'knowledge-bases': 'knowledge-bases',
  automations: 'automations',
  'document-workflows': 'document-workflows',
  'my-collaboration': 'my-collaboration',
}

const businessPanelTitle = computed(() => {
  const keys: Record<PanelKind, string> = {
    'knowledge-bases': 'menu.knowledgeBase',
    automations: 'menu.automations',
    'document-workflows': 'menu.documentWorkflows',
    'my-collaboration': 'menu.myCollaboration',
  }
  return t(keys[businessPanelKind.value])
})

const businessPanelDescription = computed(() => {
  const keys: Record<PanelKind, string> = {
    'knowledge-bases': 'officeShell.panel.descKnowledgeBase',
    automations: 'officeShell.panel.descAutomations',
    'document-workflows': 'officeShell.panel.descDocumentWorkflows',
    'my-collaboration': 'officeShell.panel.descMyCollaboration',
  }
  const key = keys[businessPanelKind.value]
  return te(key) ? t(key) : ''
})

const businessPanelItems = ref<Array<{ id: string; title: string; meta?: string }>>([])
const businessPanelLoading = ref(false)
let businessPanelToken = 0

const STATUS_FALLBACK: Record<string, string> = {
  draft: '草稿',
  in_review: '待审批',
  approved: '已批准',
  rejected: '已驳回',
  published: '已下发',
  sent: '已发送',
  delivered: '已送达',
  read: '已读',
  replied: '已回复',
  completed: '已完成',
  paused: '已暂停',
}

function workflowStatusLabel(status: string): string {
  const key = `officeShell.panel.workflowStatus.${status}`
  return te(key) ? t(key) : (STATUS_FALLBACK[status] ?? status)
}

async function loadBusinessPanelItems(kind: PanelKind) {
  const token = ++businessPanelToken
  const tenant = tenantId.value
  if (!tenant) {
    businessPanelItems.value = []
    businessPanelLoading.value = false
    return
  }
  businessPanelLoading.value = true
  businessPanelItems.value = []
  try {
    let rows: Array<{ id: string; title: string; meta?: string }> = []
    if (kind === 'knowledge-bases') {
      const res = (await listKnowledgeBases()) as {
        data?: Array<{ id?: string; name?: string; description?: string; knowledge_count?: number }>
      }
      rows = (res?.data ?? [])
        .filter((kb) => kb.id)
        .slice(0, 8)
        .map((kb) => ({
          id: String(kb.id),
          title: kb.name || '未命名知识库',
          meta: typeof kb.knowledge_count === 'number' ? `${kb.knowledge_count} 篇文档` : undefined,
        }))
    } else if (kind === 'automations') {
      const res = (await listAutomations()) as {
        data?: Array<{ id?: string; name?: string; enabled?: boolean; next_run_at?: string | null }>
      }
      rows = (res?.data ?? [])
        .filter((item) => item.id)
        .slice(0, 8)
        .map((item) => ({
          id: String(item.id),
          title: item.name || '未命名自动化',
          meta: item.enabled ? '运行中' : '已暂停',
        }))
    } else if (kind === 'document-workflows') {
      const scopeTenant = authStore.isCompanyAdmin ? 0 : tenant
      const res = await listDocumentWorkflowsForScope(scopeTenant, 20)
      rows = (res?.data ?? [])
        .filter((wf) => wf.id)
        .slice(0, 8)
        .map((wf) => ({
          id: String(wf.id),
          title: wf.title || '未命名文档',
          meta: workflowStatusLabel(wf.status),
        }))
    } else {
      const res = await getDirectiveInbox(tenant, 20)
      rows = (res?.data?.items ?? [])
        .filter((item) => item.id)
        .slice(0, 8)
        .map((item) => ({
          id: String(item.id),
          title: item.title || '上级批示',
          meta: item.status ? workflowStatusLabel(item.status) : undefined,
        }))
    }
    if (token !== businessPanelToken) return
    businessPanelItems.value = rows
  } catch (err) {
    if (token !== businessPanelToken) return
    console.warn('[office] 业务面板列表加载失败', kind, err)
    businessPanelItems.value = []
  } finally {
    if (token === businessPanelToken) businessPanelLoading.value = false
  }
}

function openBusinessPanel(path: string) {
  const kind = PANEL_PATHS[path]
  if (!kind) return
  businessPanelKind.value = kind
  businessPanelVisible.value = true
  void loadBusinessPanelItems(kind)
}

function openBusinessFull() {
  const path = businessPanelKind.value
  businessPanelVisible.value = false
  void router.push(`/platform/${path}`)
}

function askBusinessAssistant() {
  businessPanelVisible.value = false
  const prompts: Record<PanelKind, string> = {
    'knowledge-bases': t('officeShell.console.prompts.knowledgeBase'),
    automations: t('officeShell.console.prompts.automations'),
    'document-workflows': t('officeShell.console.prompts.documentWorkflows'),
    'my-collaboration': t('officeShell.console.prompts.myCollaboration'),
  }
  assistantStore.open({ query: prompts[businessPanelKind.value] })
}

function openBusinessItem(item: { id: string }) {
  businessPanelVisible.value = false
  const kind = businessPanelKind.value
  if (kind === 'knowledge-bases') {
    void router.push(`/platform/knowledge-bases/${item.id}`)
    return
  }
  if (kind === 'document-workflows') {
    void router.push(`/platform/document-workflows?highlight=${encodeURIComponent(item.id)}`)
    return
  }
  if (kind === 'automations') {
    void router.push(`/platform/automations?highlight=${encodeURIComponent(item.id)}`)
    return
  }
  void router.push(`/platform/my-collaboration?directive_id=${encodeURIComponent(item.id)}`)
}

const drawerVisible = ref(false)
const drawerUserId = ref('')
const batchMode = ref(false)
const viewMode = ref<'3d' | '2d' | 'list'>('3d')
const degraded = ref(false)
const campusViewState = ref<CampusViewMode>('overview')
const activeFloor = ref(1)

const campusView = computed<CampusViewMode>({
  get: () => campusViewState.value,
  set: (value: CampusViewMode) => {
    if (value === 'overview') {
      backToOverview()
      return
    }
    campusViewState.value = 'department'
  },
})

const deptTenantId = computed({
  get: () => store.deptTenantId,
  set: (value: number) => {
    if (!value && campusViewState.value !== 'overview' && canOverview.value) {
      campusViewState.value = 'overview'
    }
    store.setDept(value)
    store.stopStream()
    activePage.value = 0
    selectedIds.value = []
    void reload()
    if (tenantId.value) store.startStream(tenantId.value, value)
  },
})

const activePage = ref(0)
const searchKeyword = ref('')
const selectedIds = ref<string[]>([])

const items = computed(() => store.items)
const departments = computed(() => store.departments)
const loading = computed(() => store.loading)
const streaming = computed(() => store.streaming)
const zones = computed(() => store.zones)
const showCampusNav = computed(() => zones.value.length > 0)
const canOverview = computed(() => authStore.isCompanyAdmin && showCampusNav.value)

const isUnassigned = computed(() => store.scope === 'unassigned' || !tenantId.value)
const peerMode = computed(() => store.scope === 'department_peer')

const simMappedZones = computed(() =>
  simSnapshot.value.departments.map((d, idx) => ({
    tenant_id: d.backendTenantId ?? idx + 100,
    name: d.name,
    floor_no: d.floorNo ?? 1,
    sort_order: d.sortOrder ?? idx + 1,
    zone_color: d.color,
    zone_style: d.zoneStyle,
    is_hq: Boolean(d.isHq),
    total_members: d.memberCount,
    working_members: d.workingCount,
    ai_seat_count: d.aiCount,
  })),
)

const campusFloors = computed(() => buildCampusFloors(simMappedZones.value))
const campusPlan = computed(() => campusPlanForFloor(simMappedZones.value, activeFloor.value))
const campusRooms = computed<CampusRoom[]>(() => campusPlan.value.rooms)
const simMappedRooms = computed<CampusRoom[]>(() => campusRooms.value)

const campusRoomsByFloor = computed<Record<number, CampusRoom[]>>(() => {
  const out: Record<number, CampusRoom[]> = {}
  for (const floorNo of campusFloors.value) {
    out[floorNo] = campusPlanForFloor(simMappedZones.value, floorNo).rooms
  }
  return out
})

const simMappedMembers = computed<OfficePresenceItem[]>(() =>
  simSnapshot.value.filteredEmployees.map((emp, index) => {
    const deptIdx = simSnapshot.value.departments.findIndex((d) => d.id === emp.deptId)
    const dept = simSnapshot.value.departments[deptIdx]
    const statusMap: Record<SimEmployeeStatus, OfficePresenceItem['status']> = {
      working: 'drafting',
      break: 'idle',
      meeting: 'waiting_approval',
      offline: 'idle',
    }
    return {
      user_id: emp.backendUserId || emp.id,
      user_name: emp.name,
      dept_tenant_id: emp.backendDeptTenantId ?? dept?.backendTenantId ?? 1,
      dept_name: dept?.name || '办公区',
      status: statusMap[emp.status],
      screen_badge: emp.screenBadge || EMPLOYEE_STATUS_META[emp.status].label,
      topic_label: emp.role,
      pending_directive_count: emp.pendingDirectiveCount ?? 0,
      seat_kind: emp.seatKind,
      ai_entity_id: emp.aiEntityId,
      seat_index: emp.seatIndex ?? index + 1,
      job_title: emp.role,
      job_category: emp.jobCategory,
      online_state:
        emp.status === 'offline' ? 'offline' : emp.status === 'break' ? 'idle' : 'working',
      since: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    } as OfficePresenceItem
  }),
)

const activeDeptTenantId = computed(() => {
  if (campusView.value === 'overview') return deptTenantId.value
  return deptTenantId.value || store.snapshot?.scope_tenant_id || 0
})

const deptSlots = computed(() => {
  const members = items.value.filter(
    (item) => item.dept_tenant_id === activeDeptTenantId.value,
  )
  const slots = assignCampusSeats(
    members.map((item) => ({ userId: item.user_id, seatIndex: item.seat_index })),
  )
  return { members, slots }
})

const visibleMembers = computed(() => {
  if (campusView.value === 'overview') return items.value
  const { members, slots } = deptSlots.value
  return members
    .filter((member) => campusPageOfSlot(slots.get(member.user_id) ?? 0) === activePage.value)
    .sort(
      (a, b) =>
        campusSeatSortKey(slots.get(a.user_id) ?? 0) - campusSeatSortKey(slots.get(b.user_id) ?? 0) ||
        a.user_id.localeCompare(b.user_id),
    )
})

const MOBILE_QUERY = '(max-width: 767px)'
const isMobileViewport = ref(
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(MOBILE_QUERY).matches
    : false,
)
let mobileQuery: MediaQueryList | null = null
function onMobileViewportChange(event: MediaQueryListEvent) {
  isMobileViewport.value = event.matches
}

const effectiveMode = computed<'3d' | '2d' | 'list'>(() => {
  if (isMobileViewport.value) return 'list'
  if (viewMode.value !== '3d') return viewMode.value
  return degraded.value ? '2d' : '3d'
})

const showViewSwitcher = computed(() => !isMobileViewport.value)

const scopeName = computed(() => {
  const scope = store.scope
  if (scope === 'company') return t('officeCollaboration.hud.scopeCompany')
  if (scope === 'department' || scope === 'department_peer') {
    const scopeTenant = store.snapshot?.scope_tenant_id
    const fromList = departments.value.find((d) => d.tenant_id === scopeTenant)?.name
    if (fromList) return fromList
    const own = store.snapshot?.items?.find((m) => m.user_id === authStore.user?.id)
    if (own?.dept_name) return own.dept_name
    return scope === 'department_peer'
      ? t('officeCollaboration.hud.scopeDepartmentPeer')
      : t('officeCollaboration.hud.scopeDepartment')
  }
  if (scope === 'unassigned') return t('officeCollaboration.hud.scopeUnassigned')
  if (scope === 'self') return t('officeCollaboration.hud.scopeSelf')
  return ''
})

const assistantPageContext = computed(() => {
  const selEmp = selectedEmployee.value
  return {
    page: 'office_collaboration' as const,
    section: effectiveMode.value,
    officeViewMode: effectiveMode.value,
    officeCampusView: campusViewState.value === 'overview' ? ('overview' as const) : ('department' as const),
    officeDeptTenantId: store.snapshot?.scope_tenant_id ?? 0,
    officeDeptName: selectedDepartment.value?.name || scopeName.value,
    officeSeatUserId: selEmp?.backendUserId ?? '',
    officeSeatName: selEmp?.name ?? '',
    officeSeatKind: selEmp?.seatKind ?? 'human',
  }
})
useAssistantPageContext(() => assistantPageContext.value)

const canBatch = computed(() => authStore.isCompanyAdmin || authStore.isDepartmentAdmin)
const canAudit = computed(() => authStore.isCompanyAdmin || authStore.isDepartmentAdmin)

function onResetCamera() {
  isoStage.value?.resetCamera()
  scene.value?.resetCamera()
}

async function onConfigUpdated() {
  await reload()
  if (tenantId.value) store.startStream(tenantId.value, deptTenantId.value)
}

const monitorText = computed<MonitorTextProvider>(() => ({
  badgeFor: (status) => t(`officeCollaboration.status.${status}`),
  funScreenTitle: (kind) => t(`officeCollaboration.screens.${kind}.title`),
  funScreenSubtitle: (kind) => t(`officeCollaboration.screens.${kind}.subtitle`),
  idleStandby: t('officeCollaboration.screens.business.standby'),
  idleFriendly: t('officeCollaboration.screens.funTitle'),
  pendingDirective: t('officeCollaboration.screens.pendingDirective'),
  acknowledged: t('officeCollaboration.screens.acknowledged'),
  workingFallback: t('officeCollaboration.screens.workingFallback'),
  companyName: store.snapshot?.company_brand?.name || '',
  accentColor: normalizeAccentColor(store.snapshot?.company_brand?.accent_color),
  offlineStandby: t('officeCollaboration.screens.offlineStandby'),
}))

function toScreenState(member: (typeof items.value)[number]) {
  return {
    userId: member.user_id,
    userName: member.user_name,
    status: member.status,
    screenBadge: member.screen_badge,
    topicLabel: member.topic_label,
    pendingDirectiveCount: member.pending_directive_count,
    jobTitle: member.job_title,
    jobCategory: member.job_category,
    onlineState: member.online_state,
    seatKind: member.seat_kind,
  }
}

const avatarSkin = computed(() => store.avatarSkin)
const screenSaver = computed(() => store.screenSaver)

const logoBitmap = ref<OfficeLogoBitmap | null>(null)
let logoLoadToken = 0

function swapLogoBitmap(next: OfficeLogoBitmap | null) {
  if (logoBitmap.value && logoBitmap.value !== next) closeLogoBitmap(logoBitmap.value)
  logoBitmap.value = next
}

async function refreshLogoBitmap() {
  const url = store.snapshot?.company_brand?.logo_url
  const token = ++logoLoadToken
  if (!url) {
    swapLogoBitmap(null)
    return
  }
  const bitmap = await loadLogoBitmap(url, { tenantId: tenantId.value })
  if (token !== logoLoadToken) {
    closeLogoBitmap(bitmap)
    return
  }
  swapLogoBitmap(bitmap)
}

const brandVersion = computed(() =>
  brandVersionOf(brandInputFrom(store.snapshot?.company_brand)),
)

function syncBrandToScene() {
  const brand = brandInputFrom(store.snapshot?.company_brand)
  scene.value?.setBrand(brand, logoBitmap.value)
  scene.value?.setMonitorText(monitorText.value)
}

watch(brandVersion, async () => {
  await refreshLogoBitmap()
  syncBrandToScene()
})

function deptNameOf(userId: string): string {
  return items.value.find((m) => m.user_id === userId)?.dept_name || ''
}

function preferredVariantOf(userId: string): string | undefined {
  return items.value.find((m) => m.user_id === userId)?.avatar_variant
}

function enterDepartment(targetTenantId: number) {
  if (!targetTenantId) return
  campusViewState.value = 'department'
  activePage.value = 0
  if (targetTenantId !== deptTenantId.value) {
    deptTenantId.value = targetTenantId
  }
}

/** 返回园区总览（公司管理员专属；部门管理员没有总览）。 */
function backToOverview() {
  if (!canOverview.value) return
  campusViewState.value = 'overview'
  drawerVisible.value = false
  if (deptTenantId.value !== 0) deptTenantId.value = 0
  activePage.value = 0
}

/** 初始化 3D 场景（保留企业既有 OfficeScene 守护路径）。 */
async function mountScene() {
  if (!sceneHost.value || scene.value) return
  try {
    const [{ createOfficeScene, isWebGLAvailable }] = await Promise.all([
      import('@/components/office3d/OfficeScene'),
    ])
    if (!isWebGLAvailable()) {
      degraded.value = true
      MessagePlugin.warning(t('officeCollaboration.degradedNotice'))
      return
    }
    scene.value = createOfficeScene({
      container: sceneHost.value,
      members: visibleMembers.value.map(toScreenState),
      deptNameOf,
      skin: avatarSkin.value,
      screenSaver: screenSaver.value,
      monitorText: monitorText.value,
      preferredVariantOf,
      onPick: onPickMember,
      viewMode: campusView.value,
      campusRooms: campusRooms.value,
      onPickRoom: enterDepartment,
      floorNo: activeFloor.value,
      brand: brandInputFrom(store.snapshot?.company_brand),
      logoBitmap: logoBitmap.value,
    })
    scene.value.setPaused(sceneOccluded.value || pageHidden.value)
  } catch (err) {
    degraded.value = true
    console.warn('[office] 3D 场景初始化失败，已降级为 2D 平面图', err)
  }
}

/** 挂载正交等距陶土 3D 舞台（俯仰 50°、方位 45° + CSS2DRenderer + 真人小人与 AI 全息机器人）。 */
async function mountIsometricStage() {
  if (!sceneHost.value || isoStage.value) return
  try {
    const [{ isWebGLAvailable }, { createOfficeIsometricStage }] = await Promise.all([
      import('@/components/office3d/OfficeScene'),
      import('@/components/office3d/OfficeIsometricStage'),
    ])
    if (!isWebGLAvailable()) {
      degraded.value = true
      MessagePlugin.warning(t('officeCollaboration.degradedNotice'))
      return
    }
    isoStage.value = createOfficeIsometricStage({
      container: sceneHost.value,
      onSelect(picked) {
        if (!picked) {
          leftDrawerOpen.value = false
          rightDrawerOpen.value = false
          return
        }
        if (picked.kind === 'department') {
          simEngine.select({ kind: 'department', id: picked.id })
        } else {
          simEngine.select({ kind: 'employee', id: picked.id })
        }
        leftDrawerOpen.value = false
        rightDrawerOpen.value = true
      },
    })
    isoStage.value.setNightMode(isNightMode.value)
    isoStage.value.setPaused(sceneOccluded.value || pageHidden.value)
    isoStage.value.syncFromSnapshot(simSnapshot.value)
  } catch (err) {
    degraded.value = true
    console.warn('[office] 等距 3D 舞台初始化失败，已降级为 2D 平面图', err)
  }
}

function unmountScene() {
  isoStage.value?.dispose()
  isoStage.value = null
  scene.value?.dispose()
  scene.value = null
}

async function retryWebGL() {
  degraded.value = false
  await nextTick()
  await mountIsometricStage()
  if (degraded.value) {
    MessagePlugin.warning(t('officeCollaboration.degradedNotice'))
  }
}

const layoutSignature = computed(() =>
  campusLayoutSignature({
    orgVersion: store.snapshot?.org_version ?? 0,
    viewMode: campusView.value,
    floorNo: activeFloor.value,
    activeDeptTenantId: activeDeptTenantId.value,
    members: visibleMembers.value.map((member) => ({
      user_id: member.user_id,
      seat_index: member.seat_index,
      job_category: member.job_category,
      seat_kind: member.seat_kind,
    })),
    skin: avatarSkin.value,
    brandVersion: brandVersion.value,
    roomsKey: campusRoomsKey(campusRooms.value),
  }),
)

function onPickAltMember(userId: string) {
  const emp = simSnapshot.value.employees.find(
    (e) => e.id === userId || e.backendUserId === userId,
  )
  if (emp) {
    selectEmployee(emp.id)
  }
  onPickMember(userId)
}

function onPickAltRoom(roomTenantId: number) {
  const dept = simSnapshot.value.departments.find(
    (d, i) => (d.backendTenantId ?? i + 100) === roomTenantId,
  )
  if (dept) {
    selectDepartment(dept.id)
  }
}

function onPickMember(userId: string) {
  if (userId && userId === authStore.user?.id) {
    consoleVisible.value = true
    return
  }
  drawerUserId.value = userId
  drawerVisible.value = true
  onFocusMember(userId)
}

function onFocusMember(userId: string) {
  if (!userId) return
  const target = items.value.find((m) => m.user_id === userId)
  if (!target) {
    if (effectiveMode.value === '3d') scene.value?.focusMember(userId)
    return
  }
  if (!focusInDepartment(target)) return
  void nextTick(() => {
    if (effectiveMode.value !== '3d') return
    scene.value?.focusMember(userId)
  })
}

function focusInDepartment(target: (typeof items.value)[number]): boolean {
  const targetDept = target.dept_tenant_id || 0
  const needsDeptSwitch = campusView.value !== 'department' || targetDept !== activeDeptTenantId.value
  if (needsDeptSwitch && targetDept) {
    enterDepartment(targetDept)
  }
  const deptMembers = targetDept
    ? items.value.filter((m) => m.dept_tenant_id === targetDept)
    : items.value
  const slots = assignCampusSeats(
    deptMembers.map((m) => ({ userId: m.user_id, seatIndex: m.seat_index })),
  )
  const slot = slots.get(target.user_id)
  if (slot === undefined) return false
  const page = campusPageOfSlot(slot)
  if (page !== activePage.value) activePage.value = page
  return true
}

/** 抽屉发令成功：立刻播一条本地流光信标（不等 SSE 回来，交互要跟手）。 */
function onDirectiveSent(directive: SupervisorDirective) {
  store.pushBeacon({
    key: `${directive.id}:sent`,
    directiveId: directive.id,
    targetUserId: directive.target_user_id,
    kind: 'sent',
    directiveType: directive.directive_type,
  })
}

function openLedger(userId?: string) {
  ledgerPresetUser.value = userId || ''
  ledgerVisible.value = true
}

function toggleSelect(userId: string) {
  const index = selectedIds.value.indexOf(userId)
  if (index >= 0) selectedIds.value.splice(index, 1)
  else selectedIds.value.push(userId)
}

function setSelection(userIds: string[]) {
  selectedIds.value = [...userIds]
}

function openBulkDrawer() {
  const first = selectedIds.value[0]
  if (!first) return
  batchMode.value = true
  drawerUserId.value = first
  drawerVisible.value = true
}

async function refreshSelectedDeptManagers() {
  const dept = selectedEmployeeDept.value || selectedDepartment.value
  if (!authStore.isCompanyAdmin || !dept?.backendTenantId || dept.isHq) {
    selectedDeptManagerIds.value = new Set()
    return
  }
  try {
    const res = await listDepartmentManagers(dept.backendTenantId)
    const managers = Array.isArray(res?.managers) ? res.managers : []
    selectedDeptManagerIds.value = new Set(
      managers.map((m: any) => String(m.user_id || '')).filter(Boolean),
    )
  } catch {
    selectedDeptManagerIds.value = new Set()
  }
}

async function toggleSelectedEmployeeManager() {
  const emp = selectedEmployee.value
  const dept = selectedEmployeeDept.value
  if (!authStore.isCompanyAdmin || !emp?.backendUserId || !dept?.backendTenantId || dept.isHq) return
  try {
    if (selectedDeptManagerIds.value.has(emp.backendUserId)) {
      await unsetDepartmentManager(dept.backendTenantId, emp.backendUserId)
      MessagePlugin.success(`已取消「${emp.name}」的部门管理员权限`)
    } else {
      await setDepartmentManager(dept.backendTenantId, emp.backendUserId)
      MessagePlugin.success(`已任命「${emp.name}」为「${dept.name}」部门管理员`)
    }
    await refreshSelectedDeptManagers()
    await onConfigUpdated()
  } catch (err: any) {
    MessagePlugin.error(err?.message || '变更部门管理员权限失败')
  }
}

watch(
  () => [selectedEmployeeDept.value?.backendTenantId, selectedDepartment.value?.backendTenantId] as const,
  () => {
    void refreshSelectedDeptManagers()
  },
)

async function reload() {
  if (!tenantId.value) return
  await store.load(tenantId.value)
  simEngine.syncFromBackend(store.zones, store.items, scopeName.value)
  if (authStore.isCompanyAdmin) {
    listPendingJoinRequests()
      .then((res) => {
        pendingJoinCount.value = Array.isArray(res?.requests) ? res.requests.length : 0
      })
      .catch(() => {
        pendingJoinCount.value = 0
      })
    void refreshSelectedDeptManagers()
  } else {
    pendingJoinCount.value = 0
  }
}

function syncSceneStructure() {
  if (effectiveMode.value !== '3d' || !scene.value) return
  if (campusView.value === 'overview') {
    scene.value.showOverview(campusRooms.value, activeFloor.value)
    return
  }
  scene.value.showDepartment(visibleMembers.value.map(toScreenState), avatarSkin.value)
}

function syncSceneStates() {
  if (effectiveMode.value !== '3d' || !scene.value) return
  if (campusView.value === 'overview') {
    for (const room of campusRooms.value) scene.value.updateCampusRoom(room)
    return
  }
  for (const member of visibleMembers.value) {
    scene.value.updateMember(toScreenState(member))
  }
}

watch(
  () => [store.zones, store.items] as const,
  ([nextZones, nextItems]) => {
    simEngine.syncFromBackend(nextZones, nextItems, scopeName.value)
  },
)

watch(effectiveMode, async (mode) => {
  if (mode === '3d') {
    await nextTick()
    await mountIsometricStage()
  } else {
    unmountScene()
  }
})

watch(layoutSignature, () => {
  syncSceneStructure()
})

watch(
  () => items.value.map((m) => `${m.user_id}:${m.status}:${m.online_state ?? ''}`).join('|'),
  () => {
    syncSceneStates()
  },
)

const sceneOccluded = computed(
  () =>
    businessPanelVisible.value ||
    drawerVisible.value ||
    configVisible.value ||
    ledgerVisible.value ||
    consoleVisible.value ||
    lifecycleVisible.value,
)

const pageHidden = ref(false)
function onDocumentVisibilityChange() {
  pageHidden.value = typeof document !== 'undefined' && document.visibilityState === 'hidden'
}

watch(
  [sceneOccluded, pageHidden],
  ([occluded, hidden]) => {
    const p = occluded || hidden
    isoStage.value?.setPaused(p)
    scene.value?.setPaused(p)
  },
  { immediate: true },
)

onMounted(async () => {
  if (route.query.console === '1') {
    consoleVisible.value = true
    const next = { ...route.query }
    delete next.console
    void router.replace({ path: route.path, query: next })
  }
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    mobileQuery = window.matchMedia(MOBILE_QUERY)
    mobileQuery.addEventListener('change', onMobileViewportChange)
  }
  if (typeof document !== 'undefined') {
    onDocumentVisibilityChange()
    document.addEventListener('visibilitychange', onDocumentVisibilityChange)
  }
  clockTimer = window.setInterval(() => {
    nowRef.value = new Date()
  }, 1000)

  await reload()
  if (!canOverview.value) campusViewState.value = 'department'
  if (tenantId.value) store.startStream(tenantId.value, deptTenantId.value)
  await refreshLogoBitmap()
  if (effectiveMode.value === '3d') {
    await nextTick()
    await mountIsometricStage()
  }
})

onBeforeUnmount(() => {
  unsubscribeSim()
  if (mobileQuery) {
    mobileQuery.removeEventListener('change', onMobileViewportChange)
    mobileQuery = null
  }
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', onDocumentVisibilityChange)
  }
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
    clockTimer = null
  }
  store.stopStream()
  unmountScene()
  logoLoadToken += 1
  swapLogoBitmap(null)
})

defineExpose({ backToOverview, enterDepartment, mountScene })
</script>

<script lang="ts">
export default { name: 'OfficeCollaborationView' }
</script>

<style scoped>
/* 办公室壳层 6 档局部层级栈 + 严格 8px 网格与深浅色图标按钮变量 */
.office-view {
  --office-z-canvas: 0;
  --office-z-alt-view: 10;
  --office-z-hud: 20;
  --office-z-assistant: 30;
  --office-z-drawer: 40;
  --office-z-modal: 50;

  --office-btn-fg: #334155;
  --office-btn-bg: rgba(255, 255, 255, 0.78);
  --office-btn-border: rgba(255, 255, 255, 0.82);

  position: relative;
  isolation: isolate;
  width: 100%;
  height: 100%;
  min-height: 0;
  padding: 16px;
  box-sizing: border-box;
  display: grid;
  grid-template-rows: 56px minmax(0, 1fr) 48px;
  gap: 16px;
  overflow: hidden;
  background: linear-gradient(135deg, #f3ede3 0%, #e7dfd2 100%);
  color: #1e293b;
}

.office-view.is-night {
  --office-btn-fg: #e2e8f0;
  --office-btn-bg: rgba(30, 41, 59, 0.85);
  --office-btn-border: rgba(255, 255, 255, 0.16);

  background: linear-gradient(135deg, #1b2336 0%, #111827 100%);
  color: #f1f5f9;
}

.glass-panel {
  border-radius: var(--app-radius-xl);
  border: 1px solid rgba(255, 255, 255, 0.72);
  background: rgba(255, 253, 249, 0.78);
  backdrop-filter: blur(20px) saturate(1.4);
  -webkit-backdrop-filter: blur(20px) saturate(1.4);
  box-shadow: 0 8px 24px rgba(15, 23, 42, 0.06);
}

.office-view.is-night .glass-panel {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(15, 23, 42, 0.78);
  color: #f1f5f9;
}

/* ==================== 顶部栏（三列对称网格，搜索框永远水平+垂直绝对居中） ==================== */
.office-topbar {
  z-index: var(--office-z-hud);
  box-sizing: border-box;
  height: 56px;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  align-items: center;
  gap: 16px;
  padding: 0 16px;
}

.office-topbar__left {
  justify-self: start;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-topbar__brand {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-topbar__logo {
  width: 36px;
  height: 36px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--app-radius-lg);
  background: linear-gradient(180deg, #8fc9be 0%, #68b0a3 100%);
  color: #ffffff;
  box-shadow: 0 4px 10px rgba(104, 176, 163, 0.28);
}

.office-topbar__titles {
  display: flex;
  flex-direction: column;
}

.office-topbar__title {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 700;
  line-height: 1.2;
  text-align: left;
}

.office-topbar__subtitle {
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
}

.office-view.is-night .office-topbar__subtitle {
  color: #94a3b8;
}

.office-topbar__metrics {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-metric-pill {
  display: inline-flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  height: 36px;
  padding: 0 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(255, 255, 255, 0.65);
  background: rgba(255, 255, 255, 0.56);
}

.office-view.is-night .office-metric-pill {
  border-color: rgba(255, 255, 255, 0.12);
  background: rgba(30, 41, 59, 0.65);
}

.office-metric-pill.is-ai {
  background: rgba(56, 189, 248, 0.16);
  border-color: rgba(56, 189, 248, 0.42);
}

.office-metric-pill.is-highlight {
  background: rgba(143, 201, 190, 0.22);
  border-color: rgba(143, 201, 190, 0.5);
}

.office-metric-pill__label {
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
  white-space: nowrap;
}

.office-view.is-night .office-metric-pill__label {
  color: #cbd5e1;
}

.office-metric-pill__num {
  font-size: var(--app-text-base);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.office-topbar__search {
  justify-self: center;
  box-sizing: border-box;
  width: clamp(224px, 26vw, 336px);
  height: 36px;
  padding: 0 8px 0 14px;
  display: flex;
  align-items: center;
  gap: 8px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(148, 163, 184, 0.32);
  background: rgba(255, 255, 255, 0.72);
}

.office-view.is-night .office-topbar__search {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 41, 59, 0.65);
}

.office-topbar__search-icon {
  flex: 0 0 auto;
  display: block;
  color: #64748b;
}

.office-topbar__search-input {
  box-sizing: border-box;
  flex: 1;
  min-width: 0;
  height: 34px;
  margin: 0;
  padding: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: inherit;
  font-family: inherit;
  font-size: var(--app-text-sm);
  line-height: 34px;
}

.office-topbar__actions {
  justify-self: end;
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-view-group {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 0 4px;
}

.office-clock-badge {
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 12px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(148, 163, 184, 0.25);
  background: rgba(255, 255, 255, 0.65);
}

.office-view.is-night .office-clock-badge {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(30, 41, 59, 0.65);
}

.office-clock-badge__dot {
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
  background: #94a3b8;
}

.office-clock-badge__dot.is-live {
  background: #10b981;
  box-shadow: 0 0 8px rgba(16, 185, 129, 0.55);
}

.office-clock-badge__time {
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-sm);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

/* ==================== 全幅居中 3D 主舞台 + 左右磨砂玻璃抽屉 ==================== */
.office-grid {
  position: relative;
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
}

.office-drawer-backdrop,
.office-right-backdrop {
  position: absolute;
  inset: 0;
  z-index: var(--office-z-assistant);
  border-radius: var(--app-radius-xl);
  background: rgba(15, 23, 42, 0.08);
}

.office-left,
.office-right {
  position: absolute;
  top: 16px;
  bottom: 16px;
  z-index: var(--office-z-drawer);
  box-sizing: border-box;
  min-height: 0;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  overflow: hidden;
  background: rgba(255, 253, 249, 0.9);
  backdrop-filter: blur(24px) saturate(1.5);
  -webkit-backdrop-filter: blur(24px) saturate(1.5);
  box-shadow: 0 16px 40px rgba(15, 23, 42, 0.14);
  opacity: 0;
  pointer-events: none;
  transition:
    transform var(--app-motion-base) ease,
    opacity var(--app-motion-fast) ease;
}

.office-view.is-night .office-left,
.office-view.is-night .office-right {
  background: rgba(15, 23, 42, 0.9);
  box-shadow: 0 16px 40px rgba(2, 6, 23, 0.45);
}

.office-left {
  left: 16px;
  width: min(312px, calc(100% - 32px));
  transform: translateX(-344px);
}

.office-left.is-drawer-open {
  transform: translateX(0);
  opacity: 1;
  pointer-events: auto;
}

.office-right {
  right: 16px;
  width: min(312px, calc(100% - 32px));
  transform: translateX(344px);
}

.office-right.is-drawer-open {
  transform: translateX(0);
  opacity: 1;
  pointer-events: auto;
}

.office-panel-head {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.office-panel-head__titles {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  white-space: nowrap;
}

.office-panel-head__title {
  margin: 0;
  font-size: var(--app-text-base);
  font-weight: 700;
  text-align: left;
  white-space: nowrap;
}

.office-panel-head__count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  background: rgba(148, 163, 184, 0.18);
  font-size: var(--app-text-xs);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  text-align: center;
}

.office-panel-head__btns {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 4px;
}

/* 左栏部门卡片列表（深浅色均保持高对比度） */
.office-dept-list {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  scrollbar-width: thin;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-dept-card {
  padding: 16px;
  border-radius: var(--app-radius-xl);
  border: 1px solid rgba(255, 255, 255, 0.72);
  background: rgba(255, 255, 255, 0.66);
  display: flex;
  flex-direction: column;
  gap: 8px;
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast) ease,
    background-color var(--app-motion-fast) ease,
    box-shadow var(--app-motion-fast) ease;
}

.office-dept-card:hover {
  background: rgba(255, 255, 255, 0.9);
  border-color: rgba(59, 130, 246, 0.35);
}

.office-dept-card.is-selected {
  border-color: rgba(59, 130, 246, 0.65);
  background: rgba(255, 255, 255, 0.96);
  box-shadow: 0 4px 16px rgba(59, 130, 246, 0.12);
}

.office-view.is-night .office-dept-card {
  border-color: rgba(255, 255, 255, 0.12);
  background: rgba(30, 41, 59, 0.68);
  color: #f1f5f9;
}

.office-view.is-night .office-dept-card:hover {
  border-color: rgba(96, 165, 250, 0.45);
  background: rgba(30, 41, 59, 0.92);
}

.office-view.is-night .office-dept-card.is-selected {
  border-color: #60a5fa;
  background: rgba(30, 58, 138, 0.52);
  color: #ffffff;
  box-shadow: 0 4px 16px rgba(37, 99, 235, 0.28);
}

.office-dept-card__top {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-dept-card__dot {
  flex: 0 0 auto;
  width: 10px;
  height: 10px;
  border-radius: var(--app-radius-pill);
}

.office-dept-card__name {
  flex: 1 1 auto;
  min-width: 0;
  font-size: var(--app-text-sm);
  font-weight: 600;
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-dept-card__ai-tag {
  flex: 0 0 auto;
  padding: 2px 6px;
  border-radius: var(--app-radius-pill);
  background: rgba(56, 189, 248, 0.18);
  color: #0284c7;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.office-view.is-night .office-dept-card__ai-tag {
  color: #7dd3fc;
}

.office-dept-card__ratio {
  flex: 0 0 auto;
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #64748b;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.office-view.is-night .office-dept-card__ratio {
  color: #cbd5e1;
}

.office-dept-card__bar {
  width: 100%;
  height: 8px;
  border-radius: var(--app-radius-pill);
  background: rgba(148, 163, 184, 0.18);
  overflow: hidden;
}

.office-dept-card__fill {
  height: 100%;
  border-radius: var(--app-radius-pill);
  transition: width var(--app-motion-base) ease;
}

.office-dept-card__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.office-dept-card__status {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: #0f766e;
  text-align: left;
}

.office-view.is-night .office-dept-card__status {
  color: #5eead4;
}

.office-dept-card__status.is-empty {
  color: #64748b;
}

.office-dept-card__status.is-busy {
  color: #b45309;
}

.office-dept-card__status.is-full {
  color: #dc2626;
}

.office-dept-card__actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.office-left__footer {
  flex: 0 0 auto;
  display: flex;
  justify-content: center;
  padding-top: 8px;
  border-top: 1px solid rgba(148, 163, 184, 0.18);
}

/* ==================== 中央 3D 舞台 ==================== */
.office-center {
  position: relative;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
}

.office-view__stage {
  position: absolute;
  inset: 0;
  z-index: var(--office-z-canvas);
}

.office-view__stage.is-hidden {
  visibility: hidden;
  pointer-events: none;
}

.office-stage-controls {
  position: absolute;
  top: 16px;
  left: 16px;
  z-index: var(--office-z-hud);
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-embedded-alt {
  padding: 24px;
  scrollbar-width: thin;
}

.office-empty-guide {
  position: absolute;
  left: 50%;
  top: 50%;
  transform: translate(-50%, -50%);
  z-index: var(--office-z-hud);
  width: min(360px, calc(100% - 32px));
  padding: 32px 24px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
  text-align: center;
}

.office-empty-guide__badge {
  width: 56px;
  height: 56px;
  border-radius: var(--app-radius-xl);
  background: rgba(143, 201, 190, 0.24);
  color: #0f766e;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.office-empty-guide__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 700;
}

.office-empty-guide__desc {
  margin: 0;
  font-size: var(--app-text-sm);
  line-height: 1.6;
  color: #64748b;
}

/* CSS2DRenderer 浮动房间信息卡与小人/AI 头顶气泡样式 */
.office-view__stage :deep(.iso-room-card) {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: var(--app-radius-xl);
  border: 1px solid rgba(255, 255, 255, 0.9);
  background: rgba(255, 253, 249, 0.92);
  backdrop-filter: blur(12px);
  box-shadow: 0 6px 18px rgba(15, 23, 42, 0.12);
  color: #1e293b;
  white-space: nowrap;
  z-index: 3;
}

.office-view__stage :deep(.iso-room-card.is-highlighted) {
  border-color: #3b82f6;
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.24), 0 8px 20px rgba(15, 23, 42, 0.16);
}

.office-view__stage :deep(.iso-room-card__dot) {
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
}

.office-view__stage :deep(.iso-room-card__name) {
  font-size: var(--app-text-sm);
  font-weight: 700;
}

.office-view__stage :deep(.iso-room-card__ratio) {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #475569;
  font-variant-numeric: tabular-nums;
}

.office-view__stage :deep(.iso-room-card__ai) {
  padding: 2px 6px;
  border-radius: var(--app-radius-pill);
  background: rgba(56, 189, 248, 0.2);
  color: #0284c7;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-view__stage :deep(.iso-room-card__badge) {
  padding: 2px 8px;
  border-radius: var(--app-radius-pill);
  background: rgba(143, 201, 190, 0.26);
  color: #0f766e;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-view__stage :deep(.iso-room-card__badge.is-empty) {
  background: rgba(148, 163, 184, 0.2);
  color: #64748b;
}

.office-view__stage :deep(.iso-room-card__badge.is-full) {
  background: rgba(239, 68, 68, 0.16);
  color: #dc2626;
}

.office-view__stage :deep(.iso-emp-bubble) {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(255, 255, 255, 0.9);
  background: rgba(255, 255, 255, 0.9);
  box-shadow: 0 4px 10px rgba(15, 23, 42, 0.1);
  color: #1e293b;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  white-space: nowrap;
  z-index: 2;
}

.office-view__stage :deep(.iso-emp-bubble.is-ai-emp) {
  border-color: rgba(56, 189, 248, 0.72);
  background: rgba(240, 249, 255, 0.94);
  color: #0369a1;
}

.office-view__stage :deep(.iso-emp-bubble.is-highlighted) {
  border-color: #3b82f6;
  background: #eff6ff;
}

.office-view__stage :deep(.iso-emp-bubble__state) {
  color: #64748b;
}

/* ==================== 右侧详情抽屉 ==================== */
.office-right__close-btn {
  display: inline-flex;
}

.office-detail {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  scrollbar-width: thin;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.office-detail__hero {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 16px;
  border-radius: var(--app-radius-xl);
  border: 1px solid rgba(255, 255, 255, 0.72);
  background: rgba(255, 255, 255, 0.62);
}

.office-detail__hero.is-ai-hero {
  border-color: rgba(56, 189, 248, 0.45);
  background: rgba(240, 249, 255, 0.72);
}

.office-view.is-night .office-detail__hero {
  border-color: rgba(255, 255, 255, 0.12);
  background: rgba(30, 41, 59, 0.65);
}

.office-detail__avatar {
  flex: 0 0 auto;
  width: 48px;
  height: 48px;
  border-radius: var(--app-radius-xl);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #ffffff;
  font-size: var(--app-text-xl);
  font-weight: 700;
  box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.45);
}

.office-detail__avatar.is-ai-avatar {
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
}

.office-detail__identity {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.office-detail__name {
  margin: 0;
  font-size: var(--app-text-lg);
  font-weight: 700;
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-detail__sub {
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
}

.office-view.is-night .office-detail__sub {
  color: #cbd5e1;
}

.office-detail__desc {
  margin: 0;
  font-size: var(--app-text-xs);
  line-height: 1.6;
  color: #64748b;
  text-align: left;
}

.office-view.is-night .office-detail__desc {
  color: #cbd5e1;
}

.office-detail__kv {
  padding: 16px;
  border-radius: var(--app-radius-xl);
  border: 1px solid rgba(255, 255, 255, 0.68);
  background: rgba(255, 255, 255, 0.56);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-view.is-night .office-detail__kv {
  border-color: rgba(255, 255, 255, 0.12);
  background: rgba(30, 41, 59, 0.65);
}

.office-detail__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.office-detail__key {
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
}

.office-view.is-night .office-detail__key {
  color: #cbd5e1;
}

.office-detail__val {
  font-size: var(--app-text-sm);
  font-weight: 600;
  text-align: right;
}

.office-detail__num {
  font-size: var(--app-text-sm);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.office-detail__status-pill {
  padding: 4px 8px;
  border-radius: var(--app-radius-pill);
  font-size: var(--app-text-xs);
  font-weight: 600;
}

.office-detail__status-pill.is-ai-pill {
  background: rgba(56, 189, 248, 0.2);
  color: #0284c7;
}

.office-detail__section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-detail__sec-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.office-detail__sec-title {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #64748b;
  text-align: left;
}

.office-view.is-night .office-detail__sec-title {
  color: #cbd5e1;
}

.office-detail__icon-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.office-mini-roster {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-mini-emp {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(255, 255, 255, 0.68);
  background: rgba(255, 255, 255, 0.62);
  cursor: pointer;
}

.office-mini-emp.is-ai-row {
  border-color: rgba(56, 189, 248, 0.35);
  background: rgba(240, 249, 255, 0.72);
}

.office-view.is-night .office-mini-emp {
  border-color: rgba(255, 255, 255, 0.12);
  background: rgba(30, 41, 59, 0.65);
}

.office-mini-emp__info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.office-mini-emp__name {
  font-size: var(--app-text-sm);
  font-weight: 600;
  text-align: left;
}

.office-mini-emp__role {
  font-size: var(--app-text-2xs);
  color: #64748b;
  text-align: left;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office-view.is-night .office-mini-emp__role {
  color: #cbd5e1;
}

.office-detail__empty-hint,
.office-panel-empty__text {
  margin: 0;
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
  line-height: 1.6;
}

.office-view.is-night .office-detail__empty-hint,
.office-view.is-night .office-panel-empty__text {
  color: #94a3b8;
}

.office-panel-empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

/* ==================== 底部状态栏 ==================== */
.office-statusbar {
  z-index: var(--office-z-hud);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 8px 16px;
}

.office-statusbar__stats {
  display: flex;
  align-items: center;
  gap: 24px;
}

.office-stat-item {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.office-stat-item__dot {
  width: 8px;
  height: 8px;
  border-radius: var(--app-radius-pill);
}

.office-stat-item__dot.is-online {
  background: #10b981;
}

.office-stat-item__dot.is-ai {
  background: #38bdf8;
}

.office-stat-item__dot.is-dept {
  background: #3b82f6;
}

.office-stat-item__dot.is-load {
  background: #f59e0b;
}

.office-stat-item__label {
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
}

.office-view.is-night .office-stat-item__label {
  color: #cbd5e1;
}

.office-stat-item__num {
  min-width: 24px;
  font-size: var(--app-text-sm);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  text-align: right;
}

.office-statusbar__actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-floating-chat {
  position: absolute;
  left: 50%;
  bottom: 72px;
  transform: translateX(-50%);
  width: min(720px, calc(100% - 64px));
  z-index: var(--office-z-assistant);
}

.office-view__degrade {
  position: absolute;
  bottom: 16px;
  left: 50%;
  transform: translateX(-50%);
  z-index: var(--office-z-hud);
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: var(--app-radius-xl);
  background: rgba(255, 255, 255, 0.9);
  font-size: var(--app-text-sm);
}

@media (max-width: 1380px) {
  .office-topbar__metrics {
    display: none;
  }
}

@media (max-width: 900px) {
  .office-topbar {
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: 8px;
  }

  .office-topbar__titles {
    display: none;
  }

  .office-topbar__search {
    width: 100%;
    max-width: 260px;
  }
}

@media (max-width: 767px) {
  .office-view {
    padding: 8px;
    gap: 8px;
    grid-template-rows: 48px minmax(0, 1fr) 48px;
  }

  .office-clock-badge {
    display: none;
  }

  .office-statusbar__stats {
    gap: 16px;
  }
}
</style>
