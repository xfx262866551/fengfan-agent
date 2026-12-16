<template>
  <div
    class="office-view"
    :class="[`phase-${effectiveTimePhase}`, { 'is-night': isNightMode }]"
    :style="officeViewClearanceStyle"
  >
    <!-- ==================== 1. 顶部毛玻璃统计与控制栏（三列对称网格，搜索框严格居中） ==================== -->
    <header
      class="office-topbar glass-panel"
      :class="{ 'is-assistant-open': assistantStore.visible }"
    >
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

        <button
          type="button"
          class="office-clay-capsule"
          :class="{ 'is-active': leftDrawerOpen }"
          :title="ov.toggleDeptDrawerTitle"
          @click="leftDrawerOpen = !leftDrawerOpen"
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
            <rect x="3" y="3" width="18" height="18" rx="2" />
            <path d="M9 3v18" />
          </svg>
          <span>{{ ov.deptSpacesLabel }}</span>
          <strong class="office-clay-capsule__count">{{ simSnapshot.stats.totalDepartments }}</strong>
        </button>

        <div class="office-topbar__metrics">
          <div class="office-metric-pill">
            <span class="office-metric-pill__label">{{ ov.metricDepts }}</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.totalDepartments }}</strong>
          </div>
          <div class="office-metric-pill">
            <span class="office-metric-pill__label">{{ ov.metricHumans }}</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.humanCount }}</strong>
          </div>
          <div class="office-metric-pill is-ai">
            <span class="office-metric-pill__label">{{ ov.metricAI }}</span>
            <strong class="office-metric-pill__num">{{ simSnapshot.stats.aiCount }}</strong>
          </div>
          <div class="office-metric-pill is-highlight">
            <span class="office-metric-pill__label">{{ ov.metricWorking }}</span>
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
          :placeholder="ov.searchPlaceholder"
          @input="onSearchInput"
        />
        <OfficeIconButton
          v-if="searchKeyword"
          icon="close"
          :label="ov.clearSearchLabel"
          size="sm"
          variant="ghost"
          @click="clearSearch"
        />
      </div>

      <div class="office-topbar__actions">
        <!-- 任务220/A126：收到的待响应敲门轻会话顶栏提醒胶囊（专注免扰开启时不自动打断） -->
        <div
          v-if="knockInbox.length > 0 && !isUnassigned && !myFocusMode"
          class="office-knock-pill"
          role="status"
          aria-live="polite"
        >
          <span class="office-knock-pill__dot" aria-hidden="true" />
          <span class="office-knock-pill__text" :title="knockInbox[0].topic">
            {{ t('officeCollaboration.drawer.knock.inboxFrom', { name: knockInbox[0].sender_name }) }}：{{ knockInbox[0].topic }}
            <template v-if="knockInbox[0].knowledge_title">
              [{{ knockInbox[0].knowledge_title }}]
            </template>
            <template v-else-if="knockInbox[0].canvas_title">
              [{{ knockInbox[0].canvas_title }}]
            </template>
          </span>
          <button type="button" class="office-knock-pill__btn is-accept" @click="handleAcceptKnock(knockInbox[0])">
            {{ t('officeCollaboration.drawer.knock.accept') }}
          </button>
          <button type="button" class="office-knock-pill__btn" @click="handleDismissKnock(knockInbox[0])">
            {{ t('officeCollaboration.drawer.knock.dismiss') }}
          </button>
        </div>

        <button
          v-if="!isUnassigned"
          type="button"
          class="office-clay-capsule"
          :class="{ 'is-active': myFocusMode }"
          :aria-pressed="myFocusMode"
          :title="myFocusMode ? t('officeCollaboration.hud.focusActiveHint') : t('officeCollaboration.hud.focusIdleHint')"
          @click="toggleOfficeFocusMode"
        >
          <t-icon :name="myFocusMode ? 'notification-off' : 'notification'" size="14px" />
          <span>{{ t('officeCollaboration.hud.focusToggle') }}</span>
        </button>

        <!-- 一级显式陶土业务入口：上级下发批示/员工我的批示 + 历史指令追溯台账 -->
        <button
          v-if="!isUnassigned"
          type="button"
          class="office-clay-capsule is-primary"
          :title="canAudit ? ov.directiveTitleAudit : ov.directiveTitleSelf"
          @click="openQuickDirectiveEntry"
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
            <path d="M22 2L11 13" />
            <path d="M22 2l-7 20-4-9-9-4 20-7Z" />
          </svg>
          <span>{{ canAudit ? ov.issueDirectiveBtn : ov.myDirectivesBtn }}</span>
          <strong v-if="totalPendingDirectives > 0" class="office-clay-capsule__badge">
            {{ totalPendingDirectives }}
          </strong>
        </button>

        <button
          v-if="!isUnassigned"
          type="button"
          class="office-clay-capsule"
          :title="ov.openWorkflowTitle"
          @click="router.push('/platform/workflows')"
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
            <rect x="3" y="4" width="6" height="5" rx="1.5" />
            <rect x="15" y="4" width="6" height="5" rx="1.5" />
            <rect x="9" y="15" width="6" height="5" rx="1.5" />
            <path d="M9 6.5h6M12 6.5V15" />
          </svg>
          <span>{{ ov.workflowBtn }}</span>
        </button>

        <button
          v-if="!isUnassigned"
          type="button"
          class="office-clay-capsule"
          :title="ov.ledgerTitle"
          @click="openLedger()"
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
            <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z" />
            <path d="M14 2v6h6M8 13h8M8 17h5" />
          </svg>
          <span>{{ ov.ledgerBtn }}</span>
        </button>

        <div v-if="showViewSwitcher" class="office-view-group" role="radiogroup" :aria-label="ov.viewSwitcherAria">
          <OfficeIconButton
            icon="view-3d"
            :label="ov.view3DLabel"
            shortcut="1"
            size="sm"
            :variant="viewMode === '3d' ? 'primary' : 'ghost'"
            @click="viewMode = '3d'"
          />
          <OfficeIconButton
            icon="view-2d"
            :label="ov.view2DLabel"
            shortcut="2"
            size="sm"
            :variant="viewMode === '2d' ? 'primary' : 'ghost'"
            @click="viewMode = '2d'"
          />
          <OfficeIconButton
            icon="view-list"
            :label="ov.viewListLabel"
            shortcut="3"
            size="sm"
            :variant="viewMode === 'list' ? 'primary' : 'ghost'"
            @click="viewMode = 'list'"
          />
        </div>

        <OfficeIconButton
          :icon="isNightMode ? 'sun' : 'moon'"
          :label="isNightMode ? ov.switchDayLabel : ov.switchNightLabel"
          size="sm"
          @click="toggleNightMode"
        />

        <button
          v-if="effectiveMode === '3d'"
          type="button"
          class="office-clay-capsule"
          :title="fmtOfficeWorkspace(ov.qualityTitle, { quality: qualityPreferenceLabel })"
          @click="cycleQualityPreference"
        >
          <span>{{ fmtOfficeWorkspace(ov.qualityBadge, { quality: qualityPreferenceLabel }) }}</span>
        </button>

        <div class="office-clock-badge" :aria-label="ov.clockAria">
          <span class="office-clock-badge__dot" :class="{ 'is-live': streaming }"></span>
          <span class="office-clock-badge__time">{{ liveClockHMS }}</span>
        </div>

        <OfficeIconButton
          icon="panel-right"
          :label="ov.toggleDetailLabel"
          size="sm"
          :variant="rightDrawerOpen ? 'primary' : 'default'"
          @click="rightDrawerOpen = !rightDrawerOpen"
        />

        <button
          type="button"
          class="office-clay-capsule office-logout-pill"
          :title="fmtOfficeWorkspace(ov.logoutTitle, { user: authStore.user?.username || authStore.user?.email || ov.loggedInFallback })"
          :aria-label="ov.logoutAria"
          @click="handleOfficeLogout"
        >
          <svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true">
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
            <polyline points="16 17 21 12 16 7" />
            <line x1="21" y1="12" x2="9" y2="12" />
          </svg>
          <span>{{ ov.logoutBtn }}</span>
        </button>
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
        :aria-label="ov.deptListAria"
      >
        <div class="office-panel-head">
          <div class="office-panel-head__titles">
            <h2 class="office-panel-head__title">{{ ov.deptSpacesLabel }}</h2>
            <span class="office-panel-head__count">{{ simSnapshot.filteredDepartments.length }}</span>
          </div>
          <div class="office-panel-head__btns">
            <OfficeIconButton
              v-if="canAudit"
              icon="bot"
              :label="ov.deployAILabel"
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
                  ? fmtOfficeWorkspace(ov.addHumanWithPending, { count: pendingJoinCount })
                  : ov.addHumanLabel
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
              :label="ov.addDeptLabel"
              shortcut="N"
              size="sm"
              variant="primary"
              @click="openCreateDeptModal"
            />
            <OfficeIconButton
              icon="close"
              :label="ov.collapseDeptDrawerLabel"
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
              <span v-if="dept.aiCount > 0" class="office-dept-card__ai-tag">AI {{ dept.aiCount }}</span>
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
                  :label="ov.deployDeptAILabel"
                  size="sm"
                  variant="ghost"
                  @click="openAISeatModal(dept.backendTenantId)"
                />
                <OfficeIconButton
                  icon="user-plus"
                  :label="ov.addDeptHumanLabel"
                  size="sm"
                  variant="ghost"
                  @click="openHumanAddModal(dept.backendTenantId)"
                />
                <OfficeIconButton
                  v-if="authStore.isCompanyAdmin"
                  icon="edit"
                  :label="ov.editDeptLabel"
                  size="sm"
                  variant="ghost"
                  @click="openEditDeptModal(dept)"
                />
                <OfficeIconButton
                  v-if="authStore.isCompanyAdmin && !dept.isHq"
                  icon="trash"
                  :label="ov.archiveDeptLabel"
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
            {{ searchKeyword ? ov.searchEmpty : ov.noDeptHint }}
          </p>
        </div>

        <div v-if="authStore.isCompanyAdmin" class="office-left__footer">
          <OfficeIconButton
            icon="plus"
            :label="ov.addDeptLabel"
            shortcut="N"
            size="lg"
            variant="primary"
            @click="openCreateDeptModal"
          />
        </div>
      </aside>

      <!-- 中栏 1fr：等距 3D 陶土主舞台（含 2D / 列表切换与空数据引导） -->
      <main class="office-center glass-panel" data-guide="office-campus-stage">
        <div
          ref="sceneHost"
          class="office-view__stage"
          :class="{ 'is-hidden': effectiveMode !== '3d' }"
        ></div>

        <div v-if="effectiveMode === '3d'" class="office-stage-controls">
          <OfficeIconButton
            icon="panel-left"
            :label="ov.deptDrawerBtnLabel"
            shortcut="D"
            size="sm"
            :variant="leftDrawerOpen ? 'primary' : 'default'"
            @click="leftDrawerOpen = !leftDrawerOpen"
          />
          <OfficeIconButton
            icon="reset"
            :label="ov.resetCameraLabel"
            shortcut="R"
            size="sm"
            @click="onResetCamera"
          />
          <OfficeIconButton
            icon="focus"
            :label="ov.focusSelectedLabel"
            shortcut="F"
            size="sm"
            :disabled="!simSnapshot.selection"
            @click="onFocusSelected"
          />
          <div class="office-zoom-group" role="group" :aria-label="ov.zoomGroupAria">
            <button
              type="button"
              class="office-zoom-btn"
              :title="ov.zoomOutTitle"
              :aria-label="ov.zoomOutAria"
              @click="onZoomStage(0.76)"
            >
              −
            </button>
            <button
              type="button"
              class="office-zoom-btn"
              :title="ov.zoomInTitle"
              :aria-label="ov.zoomInAria"
              @click="onZoomStage(1.34)"
            >
              +
            </button>
          </div>
          <div class="office-cam-hint" :title="ov.camHintTitle">
            <span class="office-cam-hint__keys" aria-hidden="true">↑↓←→</span>
            <span class="office-cam-hint__text">{{ ov.camHintText }}</span>
          </div>
        </div>

        <!-- 园区多楼层（1F/2F/3F）与大部门分区筛选胶囊 -->
        <div
          v-if="(effectiveMode === '3d' || effectiveMode === '2d') && campusWingOptions.length > 1"
          class="office-wing-bar"
          role="tablist"
          :aria-label="ov.floorFilterAria"
        >
          <button
            v-for="wing in campusWingOptions"
            :key="wing.key"
            type="button"
            role="tab"
            class="office-wing-pill"
            :class="{ 'is-active': activeWingKey === wing.key }"
            :aria-selected="activeWingKey === wing.key"
            @click="activeWingKey = wing.key"
          >
            <span>{{ wing.label }}</span>
            <strong class="office-wing-pill__count">{{ wing.count }}</strong>
          </button>
        </div>

        <!-- 舞台右上常驻：实时时钟 + 四段昼夜 + 实况与四态天气矢量胶囊 -->
        <div v-if="effectiveMode === '3d'" class="office-env-hud">
          <button
            type="button"
            class="office-env-pill"
            :title="ov.timeCycleTitle"
            @click="cycleTimePhase"
          >
            <svg
              class="office-env-icon"
              viewBox="0 0 24 24"
              width="14"
              height="14"
              fill="none"
              stroke="currentColor"
              stroke-width="1.9"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <template v-if="effectiveTimePhase === 'morning'">
                <path d="M12 2v3M4.93 10.93l1.41 1.41M2 18h20M19.07 10.93l-1.41 1.41" />
                <path d="M16 18a4 4 0 0 0-8 0" />
              </template>
              <template v-else-if="effectiveTimePhase === 'dusk'">
                <path d="M12 10V7M4.93 10.93l1.41 1.41M2 18h20M19.07 10.93l-1.41 1.41" />
                <path d="M16 18a4 4 0 0 0-8 0" />
              </template>
              <template v-else-if="effectiveTimePhase === 'night'">
                <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79Z" />
              </template>
              <template v-else>
                <circle cx="12" cy="12" r="4" />
                <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
              </template>
            </svg>
            <span v-if="timeMode === 'auto'" class="office-env-pill__clock">{{ liveClockHM }}</span>
            <span v-if="timeMode === 'auto' && liveWeatherBadge" class="office-env-pill__weather">{{ liveWeatherBadge }}</span>
            <span class="office-env-pill__tag">{{ activePhaseMeta.label }}</span>
          </button>

          <div class="office-env-weather" role="radiogroup" :aria-label="ov.weatherSwitchAria">
            <button
              v-for="w in weatherOptions"
              :key="w.value"
              type="button"
              class="office-env-weather__btn"
              :class="{ 'is-active': weatherSelectMode === w.value }"
              :aria-label="w.value === 'auto' ? autoWeatherTitle : w.title"
              :title="w.value === 'auto' ? autoWeatherTitle : w.title"
              @click="setWeather(w.value)"
            >
              <svg
                class="office-env-icon"
                viewBox="0 0 24 24"
                width="13"
                height="13"
                fill="none"
                stroke="currentColor"
                stroke-width="1.9"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <template v-if="w.value === 'auto'">
                  <circle cx="12" cy="12" r="9" />
                  <path d="M2 12h20M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" />
                </template>
                <template v-else-if="w.value === 'clear'">
                  <circle cx="12" cy="12" r="4" />
                  <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
                </template>
                <template v-else-if="w.value === 'breeze'">
                  <path d="M17.7 7.7a2.5 2.5 0 1 1 1.8 4.3H2" />
                  <path d="M9.6 4.6A2 2 0 1 1 11 8H2" />
                  <path d="M12.6 19.4A2 2 0 1 0 14 16H2" />
                </template>
                <template v-else-if="w.value === 'rain'">
                  <path d="M4 14.9A7 7 0 1 1 15.7 8h1.8a4.5 4.5 0 0 1 2.5 8.2" />
                  <path d="M8 19v2M12 17v4M16 19v2" />
                </template>
                <template v-else>
                  <path d="M12 2v20M2 12h20M4.93 4.93l14.14 14.14M19.07 4.93 4.93 19.07" />
                </template>
              </svg>
              <span class="office-env-weather__label">{{ w.short }}</span>
            </button>
          </div>
        </div>

        <!-- 点击 3D 小人或头顶气泡弹出的角色快捷操作条（自动避让底部悬浮助手舱，杜绝垂直遮挡） -->
        <div
          v-if="selectedEmployee && charQuickBarOpen"
          class="office-char-pop glass-panel"
          :class="{ 'is-above-chat': chatDockOpen || isUnassigned }"
          role="region"
          :aria-label="ov.quickCardAria"
        >
          <div class="office-char-pop__who">
            <span
              class="office-char-pop__avatar"
              :class="{ 'is-ai': selectedEmployee.isAI }"
              :style="!selectedEmployee.isAI ? { backgroundColor: selectedEmployeeDept?.color || '#8FC9BE' } : undefined"
            >
              {{ selectedEmployee.isAI ? 'AI' : selectedEmployee.name.slice(0, 1) }}
            </span>
            <div class="office-char-pop__meta">
              <strong>{{ selectedEmployee.name }}</strong>
              <span>
                {{ selectedEmployeeDept?.name || ov.campusFallback }} ·
                {{ selectedEmployee.screenBadge || employeeStatusMeta[selectedEmployee.status].label }}
              </span>
            </div>
          </div>

          <div class="office-char-pop__actions">
            <button
              v-if="!selectedEmployee.isAI && selectedEmployee.backendUserId === authStore.user?.id"
              type="button"
              class="office-clay-capsule is-primary"
              @click="charQuickBarOpen = false; modalMode = 'avatar-self'"
            >
              <span>{{ ov.changeAvatarBtn }}</span>
            </button>
            <button
              v-if="selectedEmployee.backendUserId === authStore.user?.id"
              type="button"
              class="office-clay-capsule"
              @click="charQuickBarOpen = false; consoleVisible = true"
            >
              <span>{{ ov.personalConsoleBtn }}</span>
            </button>
            <button
              v-if="selectedEmployee.backendUserId"
              type="button"
              class="office-clay-capsule"
              :class="{ 'is-primary': selectedEmployee.backendUserId !== authStore.user?.id }"
              @click="openDirectiveDrawerFor(selectedEmployee.backendUserId)"
            >
              <span>
                {{
                  selectedEmployee.isAI
                    ? ov.dispatchOrderBtn
                    : selectedEmployee.backendUserId === authStore.user?.id
                      ? ov.myDirectivesBtn
                      : canAudit
                        ? ov.issueDirectiveBtn
                        : ov.workDynamicsBtn
                }}
              </span>
            </button>

            <button
              v-if="!selectedEmployee.isAI && selectedEmployee.backendUserId && selectedEmployee.backendUserId !== authStore.user?.id && selectedEmployee.status !== 'offline'"
              type="button"
              class="office-clay-capsule is-primary"
              @click="openKnockDialogFor(selectedEmployee)"
            >
              <span>{{ t('officeCollaboration.drawer.knock.btn') }}</span>
            </button>

            <button
              type="button"
              class="office-clay-capsule"
              :title="selectedEmployee.isAI ? ov.assistAITitle : ov.assistHumanTitle"
              @click="mentionSelectedInAssistant(selectedEmployee)"
            >
              <span>{{ selectedEmployee.isAI ? ov.assistAIBtn : ov.assistHumanBtn }}</span>
            </button>

            <button
              v-if="canAudit"
              type="button"
              class="office-clay-capsule"
              @click="
                selectedEmployee.isAI
                  ? openAISeatModal(selectedEmployee.backendDeptTenantId)
                  : openHumanEditModal(selectedEmployee)
              "
            >
              <span>{{ selectedEmployee.isAI ? ov.seatAdminBtn : ov.profileSeatBtn }}</span>
            </button>

            <button
              v-if="selectedEmployee.backendUserId && (selectedEmployee.isAI || canAudit || selectedEmployee.backendUserId === authStore.user?.id)"
              type="button"
              class="office-clay-capsule"
              @click="openLedger(selectedEmployee.backendUserId)"
            >
              <span>{{ ov.directiveRecordsBtn }}</span>
            </button>

            <button
              type="button"
              class="office-clay-capsule"
              :title="ov.moreDetailsTitle"
              @click="rightDrawerOpen = true"
            >
              <span>{{ ov.moreBtn }}</span>
            </button>

            <OfficeIconButton
              icon="close"
              :label="ov.closeQuickCardLabel"
              size="sm"
              variant="ghost"
              @click="charQuickBarOpen = false"
            />
          </div>
        </div>

        <div v-if="simSnapshot.departments.length === 0 && !loading && !isUnassigned" class="office-empty-guide glass-panel">
          <div class="office-empty-guide__badge" aria-hidden="true">
            <svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.8">
              <path d="M12 3l8 4.5v9L12 21l-8-4.5v-9L12 3Z" />
              <path d="M12 8v8M8 12h8" />
            </svg>
          </div>
          <h3 class="office-empty-guide__title">{{ ov.noDeptTitle }}</h3>
          <p class="office-empty-guide__desc">
            {{ ov.noDeptDesc }}
          </p>
          <OfficeIconButton
            v-if="authStore.isCompanyAdmin"
            icon="plus"
            :label="ov.addFirstDeptLabel"
            shortcut="N"
            size="lg"
            variant="primary"
            @click="openCreateDeptModal"
          />
        </div>

        <!-- 2D 平面图 / 列表降级视图 -->
        <div v-if="effectiveMode === '2d' && plan2dDeptId > 0" class="office-2d-back-bar">
          <button type="button" class="office-clay-capsule" @click="plan2dDeptId = 0">
            <span>{{ ov.backToOverviewBtn }}</span>
          </button>
        </div>
        <Office2DFloorPlan
          v-if="effectiveMode === '2d'"
          class="office-embedded-alt"
          :night="isNightMode"
          :members="plan2dDeptId > 0 ? simMappedMembers.filter((m) => m.dept_tenant_id === plan2dDeptId) : simMappedMembers"
          :screen-saver="screenSaver"
          :selected-ids="selectedIds"
          :selectable="canBatch"
          :campus-view="plan2dDeptId > 0 ? 'department' : campusView"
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
          :night="isNightMode"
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
        :aria-label="ov.detailPanelAria"
      >
        <div class="office-panel-head">
          <h2 class="office-panel-head__title">
            {{
              selectedEmployee
                ? selectedEmployee.isAI
                  ? ov.detailTitleAI
                  : ov.detailTitleHuman
                : selectedDepartment
                  ? ov.detailTitleDept
                  : ov.detailTitleDefault
            }}
          </h2>
          <div class="office-panel-head__btns">
            <OfficeIconButton
              class="office-right__close-btn"
              icon="close"
              :label="ov.closeDetailLabel"
              size="sm"
              variant="ghost"
              @click="rightDrawerOpen = false"
            />
          </div>
        </div>

        <!-- 态 A1：选中【AI 数字员工】（独立于真人账号业务流） -->
        <div v-if="selectedEmployee && selectedEmployee.isAI" class="office-detail">
          <div class="office-detail__hero is-ai-hero">
            <span class="office-detail__avatar is-ai-avatar">AI</span>
            <div class="office-detail__identity">
              <div class="office-detail__name-row">
                <h3 class="office-detail__name">{{ selectedEmployee.name }}</h3>
                <span v-if="selectedEmployee.focusMode" class="office-focus-badge">
                  {{ t('officeCollaboration.hud.focusBadge') }}
                </span>
              </div>
              <span class="office-detail__sub">
                {{ selectedEmployee.seatKind === 'ai_automation' ? ov.seatKindAutomation : ov.seatKindAgent }}
              </span>
            </div>
          </div>

          <div class="office-detail__kv">
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keyRunStatus }}</span>
              <span class="office-detail__status-pill is-ai-pill">
                {{ selectedEmployee.screenBadge || employeeStatusMeta[selectedEmployee.status].label }}
              </span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keyAssignedDept }}</span>
              <span class="office-detail__val">{{ selectedEmployeeDept?.name || ov.unassignedVal }}</span>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">{{ ov.secDirectiveCollab }}</span>
            <div class="office-detail__cta-stack">
              <button
                v-if="selectedEmployee.backendUserId"
                type="button"
                class="office-clay-cta is-primary"
                @click="openDirectiveDrawerFor(selectedEmployee.backendUserId)"
              >
                <span>{{ ov.dispatchOrderBtn }}</span>
              </button>
              <button
                v-if="selectedEmployee.backendUserId"
                type="button"
                class="office-clay-cta"
                @click="openLedger(selectedEmployee.backendUserId)"
              >
                <span>{{ ov.directiveRecordsBtn }}</span>
              </button>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">{{ ov.secSeatCamera }}</span>
            <div class="office-detail__icon-bar">
              <OfficeIconButton
                icon="focus"
                :label="ov.focusAILabel"
                size="md"
                @click="onFocusSelected"
              />
              <OfficeIconButton
                v-if="canAudit"
                icon="bot"
                :label="ov.manageDeptAILabel"
                size="md"
                @click="openAISeatModal(selectedEmployee.backendDeptTenantId)"
              />
              <OfficeIconButton
                v-if="canAudit"
                icon="trash"
                :label="ov.removeAILabel"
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
              <div class="office-detail__name-row">
                <h3 class="office-detail__name">{{ selectedEmployee.name }}</h3>
                <span v-if="selectedEmployee.focusMode" class="office-focus-badge">
                  {{ t('officeCollaboration.hud.focusBadge') }}
                </span>
              </div>
              <span class="office-detail__sub">
                {{
                  selectedEmployee.backendUserId && selectedDeptManagerIds.has(selectedEmployee.backendUserId)
                    ? fmtOfficeWorkspace(ov.deptAdminRolePrefix, { role: selectedEmployee.role })
                    : selectedEmployee.role
                }}
              </span>
            </div>
          </div>

          <div class="office-detail__kv">
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keyLiveStatus }}</span>
              <span
                class="office-detail__status-pill"
                :style="{
                  color: employeeStatusMeta[selectedEmployee.status].color,
                  backgroundColor: employeeStatusMeta[selectedEmployee.status].bg,
                }"
              >
                {{ selectedEmployee.screenBadge || employeeStatusMeta[selectedEmployee.status].label }}
              </span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keyDept }}</span>
              <span class="office-detail__val">{{ selectedEmployeeDept?.name || ov.unassignedVal }}</span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keyPendingDirectives }}</span>
              <strong class="office-detail__num">{{ selectedEmployee.pendingDirectiveCount ?? 0 }}</strong>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">{{ ov.secWorkDirectives }}</span>
            <div class="office-detail__cta-stack">
              <button
                v-if="selectedEmployee.backendUserId"
                type="button"
                class="office-clay-cta is-primary"
                @click="openDirectiveDrawerFor(selectedEmployee.backendUserId)"
              >
                <span>
                  {{
                    selectedEmployee.backendUserId === authStore.user?.id
                      ? ov.myDirectivesBtn
                      : canAudit
                        ? ov.issueDirectiveBtn
                        : ov.workDynamicsBtn
                  }}
                </span>
              </button>
              <button
                v-if="selectedEmployee.backendUserId && (canAudit || selectedEmployee.backendUserId === authStore.user?.id)"
                type="button"
                class="office-clay-cta"
                @click="openLedger(selectedEmployee.backendUserId)"
              >
                <span>{{ ov.directiveRecordsBtn }}</span>
              </button>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">{{ ov.secOrgPeople }}</span>
            <div class="office-detail__icon-bar">
              <OfficeIconButton
                icon="focus"
                :label="ov.focusHumanLabel"
                size="md"
                @click="onFocusSelected"
              />
              <OfficeIconButton
                v-if="selectedEmployee.backendUserId === authStore.user?.id"
                icon="console"
                :label="ov.openConsoleLabel"
                size="md"
                @click="consoleVisible = true"
              />
              <OfficeIconButton
                v-if="canAudit"
                icon="edit"
                :label="ov.editProfileSeatLabel"
                size="md"
                @click="openHumanEditModal(selectedEmployee)"
              />
              <OfficeIconButton
                v-if="authStore.isCompanyAdmin && !selectedEmployeeDept?.isHq && selectedEmployee.backendUserId"
                icon="shield"
                :variant="selectedDeptManagerIds.has(selectedEmployee.backendUserId) ? 'active' : 'default'"
                :label="
                  selectedDeptManagerIds.has(selectedEmployee.backendUserId)
                    ? ov.demoteDeptAdminLabel
                    : ov.promoteDeptAdminLabel
                "
                size="md"
                @click="toggleSelectedEmployeeManager"
              />
              <OfficeIconButton
                v-if="authStore.isCompanyAdmin && selectedEmployee.backendUserId !== authStore.user?.id"
                icon="transfer"
                :label="ov.transferDeptLabel"
                size="md"
                @click="openHumanLifecycle('transfer', selectedEmployee)"
              />
              <OfficeIconButton
                v-if="authStore.isCompanyAdmin && selectedEmployee.backendUserId !== authStore.user?.id"
                icon="trash"
                :label="ov.offboardLabel"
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
              <span class="office-detail__key">{{ ov.keyHumanCapacity }}</span>
              <strong class="office-detail__num">
                {{ selectedDepartment.humanCount }} / {{ selectedDepartment.capacity }}
              </strong>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keySpaceSpec }}</span>
              <span class="office-detail__val">
                {{ resolveRoomLayoutSpec(selectedDepartment.capacity, selectedDepartment.memberCount, locale).tierLabel }}
              </span>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keyDeployedAI }}</span>
              <strong class="office-detail__num">{{ selectedDepartment.aiCount }}</strong>
            </div>
            <div class="office-detail__row">
              <span class="office-detail__key">{{ ov.keySpaceLoad }}</span>
              <strong class="office-detail__num">{{ selectedDepartment.loadPercent }}%</strong>
            </div>
          </div>

          <div class="office-detail__section">
            <span class="office-detail__sec-title">{{ ov.secDeptDirectives }}</span>
            <div class="office-detail__cta-stack">
              <button
                v-if="canAudit && selectedDeptHumans.length"
                type="button"
                class="office-clay-cta is-primary"
                @click="openDepartmentBatchDirective(selectedDepartment)"
              >
                <span>{{ fmtOfficeWorkspace(ov.bulkDirectivesBtn, { count: selectedDeptHumans.length }) }}</span>
              </button>
              <button
                type="button"
                class="office-clay-cta"
                @click="openLedger()"
              >
                <span>{{ ov.directiveRecordsBtn }}</span>
              </button>
            </div>
          </div>

          <!-- 分区 1：真人账号成员 -->
          <div class="office-detail__section">
            <div class="office-detail__sec-head">
              <span class="office-detail__sec-title">{{ fmtOfficeWorkspace(ov.secHumanMembers, { count: selectedDeptHumans.length }) }}</span>
              <OfficeIconButton
                v-if="canAudit"
                icon="user-plus"
                :label="ov.addDeptHumanBtnLabel"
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
                <span class="office-mini-emp__badge">{{ employeeStatusMeta[emp.status].badge }}</span>
                <div class="office-mini-emp__info">
                  <span class="office-mini-emp__name">
                    {{ emp.name }}
                    <span v-if="emp.focusMode" class="office-focus-badge">{{ t('officeCollaboration.hud.focusBadge') }}</span>
                  </span>
                  <span class="office-mini-emp__role">{{ emp.role }}</span>
                </div>
                <OfficeIconButton
                  v-if="authStore.isCompanyAdmin && emp.backendUserId !== authStore.user?.id"
                  icon="transfer"
                  :label="ov.transferShortLabel"
                  size="sm"
                  variant="ghost"
                  @click.stop="openHumanLifecycle('transfer', emp)"
                />
              </div>
            </div>
            <p v-else class="office-detail__empty-hint">{{ ov.noHumanHint }}</p>
          </div>

          <!-- 分区 2：独立共享 AI 数字员工席位 -->
          <div class="office-detail__section">
            <div class="office-detail__sec-head">
              <span class="office-detail__sec-title">{{ fmtOfficeWorkspace(ov.secAIWorkers, { count: selectedDeptAIs.length }) }}</span>
              <OfficeIconButton
                v-if="canAudit"
                icon="bot"
                :label="ov.manageSharedAILabel"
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
                <span class="office-mini-emp__badge is-ai-badge">AI</span>
                <div class="office-mini-emp__info">
                  <span class="office-mini-emp__name">{{ ai.name }}</span>
                  <span class="office-mini-emp__role">{{ ai.screenBadge || ai.role }}</span>
                </div>
                <OfficeIconButton
                  v-if="ai.backendUserId"
                  icon="directive"
                  :label="ov.dispatchToAILabel"
                  size="sm"
                  variant="ghost"
                  @click.stop="onPickMember(ai.backendUserId)"
                />
              </div>
            </div>
            <p v-else class="office-detail__empty-hint">
              {{ ov.noAIHint }}
            </p>
          </div>

          <div v-if="authStore.isCompanyAdmin" class="office-detail__section">
            <span class="office-detail__sec-title">{{ ov.secDeptActions }}</span>
            <div class="office-detail__icon-bar">
              <OfficeIconButton
                icon="focus"
                :label="ov.focusRoomLabel"
                size="md"
                @click="onFocusSelected"
              />
              <OfficeIconButton
                icon="edit"
                :label="ov.editDeptMetaLabel"
                size="md"
                @click="openEditDeptModal(selectedDepartment)"
              />
              <OfficeIconButton
                v-if="!selectedDepartment.isHq"
                icon="trash"
                :label="ov.disableDeptLabel"
                size="md"
                variant="danger"
                @click="requestDeleteDept(selectedDepartment)"
              />
            </div>
          </div>
        </div>

        <div v-else class="office-panel-empty">
          <p class="office-panel-empty__text">{{ ov.emptyDetailHint }}</p>
        </div>
      </aside>
    </div>

    <!-- ==================== 3. 底部实时统计状态栏 + 纯图标快捷操作栏 ==================== -->
    <footer class="office-statusbar glass-panel">
      <div class="office-statusbar__stats">
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-online"></span>
          <span class="office-stat-item__label">{{ ov.statOnlineSeats }}</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.onlineCount }}</strong>
        </div>
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-ai"></span>
          <span class="office-stat-item__label">{{ ov.statAIWorkers }}</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.aiCount }}</strong>
        </div>
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-dept"></span>
          <span class="office-stat-item__label">{{ ov.statActiveDepts }}</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.totalDepartments }}</strong>
        </div>
        <div class="office-stat-item">
          <span class="office-stat-item__dot is-load"></span>
          <span class="office-stat-item__label">{{ ov.statAvgLoad }}</span>
          <strong class="office-stat-item__num">{{ simSnapshot.stats.avgLoadPercent }}%</strong>
        </div>
      </div>

      <div class="office-statusbar__actions">
        <OfficeIconButton
          v-if="authStore.isCompanyAdmin"
          icon="plus"
          :label="ov.dockAddDept"
          shortcut="N"
          size="sm"
          @click="openCreateDeptModal"
        />
        <OfficeIconButton
          v-if="canAudit"
          icon="user-plus"
          :label="ov.dockAddHuman"
          shortcut="E"
          size="sm"
          :disabled="!simSnapshot.departments.length"
          @click="openHumanAddModal()"
        />
        <OfficeIconButton
          v-if="canAudit"
          icon="bot"
          :label="ov.dockDeployAI"
          shortcut="A"
          size="sm"
          :disabled="!simSnapshot.departments.length"
          @click="openAISeatModal()"
        />
        <OfficeIconButton
          v-if="authStore.isCompanyAdmin"
          icon="palette"
          :label="ov.dockBrandConfig"
          size="sm"
          @click="openBrandConfig"
        />
        <OfficeIconButton
          icon="reset"
          :label="ov.dockResetCam"
          shortcut="R"
          size="sm"
          @click="onResetCamera"
        />
        <OfficeIconButton
          icon="sparkles"
          :label="ov.dockAssistant"
          shortcut="⌘J"
          size="sm"
          :variant="chatDockOpen || assistantStore.visible ? 'primary' : 'default'"
          @click="chatDockOpen = !chatDockOpen"
        />
        <OfficeIconButton
          icon="folder"
          :label="ov.dockLocalProject"
          size="sm"
          :variant="localProjectStore.hasProject ? 'active' : 'default'"
          @click="localProjectStore.openWorkspaceModal()"
        />
        <OfficeIconButton
          v-if="canAudit"
          icon="ledger"
          :label="ov.dockLedger"
          size="sm"
          @click="openLedger()"
        />
        <OfficeIconButton
          v-if="!isUnassigned"
          icon="user"
          :label="ov.dockAvatar"
          size="sm"
          data-guide="office-avatar-trigger"
          @click="modalMode = 'avatar-self'"
        />
        <OfficeIconButton
          icon="console"
          :label="ov.dockConsole"
          size="sm"
          data-guide="office-console-trigger"
          @click="consoleVisible = true"
        />
      </div>
    </footer>

    <!-- 可唤醒悬浮统一 AI 助手对话舱 -->
    <div v-if="chatDockOpen || isUnassigned" ref="floatingChatRef" class="office-floating-chat">
      <OfficeBottomChatBar />
    </div>

    <UnassignedReceptionCard v-if="isUnassigned" />

    <!-- 企业既有协同抽屉（兼容真人批示时间轴与 AI 数字员工指令确认执行） -->
    <EmployeeActivityDrawer
      v-model:visible="drawerVisible"
      :tenant-id="tenantId"
      :target-user-id="drawerUserId"
      :batch-user-ids="batchMode ? selectedIds : []"
      :peer-mode="peerMode && drawerUserId !== authStore.user?.id"
      @directive-sent="onDirectiveSent"
      @open-ledger="openLedger"
      @switch-target="onDrawerSwitchTarget"
      @knock-peer="openKnockDialogByUserId"
    />

    <!-- 任务220/A126：空间轻协同「敲门轻会话 & 零信任卡片/画布共享」弹窗 -->
    <t-dialog
      v-model:visible="knockModalVisible"
      :header="t('officeCollaboration.drawer.knock.dialogTitle', { name: knockTargetName })"
      width="460px"
      :confirm-btn="{ content: t('officeCollaboration.drawer.knock.send'), loading: knockSending }"
      :cancel-btn="t('officeCollaboration.drawer.close')"
      @confirm="submitOfficeKnock"
    >
      <div class="office-knock-form">
        <label class="office-knock-form__label">{{ t('officeCollaboration.drawer.knock.topicLabel') }}</label>
        <t-input
          v-model="knockForm.topic"
          :maxlength="80"
          :placeholder="t('officeCollaboration.drawer.knock.topicPlaceholder')"
        />
        <label class="office-knock-form__label">{{ t('officeCollaboration.drawer.knock.kbPickerLabel') }}</label>
        <t-select
          v-model="knockForm.knowledgeBaseId"
          filterable
          clearable
          :loading="knockKbsLoading"
          :placeholder="t('officeCollaboration.drawer.knock.kbPickerPlaceholder')"
          @change="onKnockKbChange"
        >
          <t-option
            v-for="kb in knockKbOptions"
            :key="kb.id"
            :value="kb.id"
            :label="kb.name"
          />
        </t-select>
        <label class="office-knock-form__label">{{ t('officeCollaboration.drawer.knock.docIdLabel') }}</label>
        <t-select
          v-model="knockForm.knowledgeId"
          filterable
          clearable
          :loading="knockDocsLoading"
          :disabled="!knockForm.knowledgeBaseId"
          :placeholder="
            knockForm.knowledgeBaseId
              ? t('officeCollaboration.drawer.knock.docPickerPlaceholder')
              : t('officeCollaboration.drawer.knock.docPickerSelectKbFirst')
          "
        >
          <t-option
            v-for="doc in knockDocOptions"
            :key="doc.id"
            :value="doc.id"
            :label="doc.title"
          />
        </t-select>
        <t-checkbox v-if="canvasStore.content?.title" v-model="knockForm.attachCanvas">
          {{ t('officeCollaboration.drawer.knock.attachCanvas', { title: canvasStore.content.title }) }}
        </t-checkbox>
        <p class="office-knock-form__hint">{{ t('officeCollaboration.drawer.knock.zeroTrustHint') }}</p>
      </div>
    </t-dialog>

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
      :current-self-avatar="currentSelfAvatar"
      :current-skin-mode="avatarSkin"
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
import { fmtOfficeWorkspace, getOfficeWorkspaceCopy } from '@/i18n/officeWorkspaceCopy'

import { useAuthStore } from '@/stores/auth'
import { logout as logoutApi } from '@/api/auth'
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
  computeCompactRoomGrid,
  getEmployeeStatusMeta,
  OfficeSimEngine,
  resolveRoomLayoutSpec,
  type SimDepartmentView,
  type SimEmployee,
  type SimEmployeeStatus,
  type SimRenderSnapshot,
} from '@/components/office3d/officeSimEngine'
import type {
  IsometricTimePhase,
  IsometricWeather,
  OfficeIsometricStageHandle,
  RealWeatherVisualModifiers,
} from '@/components/office3d/OfficeIsometricStage'
import type { OfficeQualityPreference } from '@/components/office3d/officeQualityGovernor'
import {
  defaultWeatherSnapshot,
  fetchRealWeather,
  mapWeatherKindToIsometric,
  type RealWeatherSnapshot,
} from '@/components/office3d/officeRealWeather'
import { useUIStore } from '@/stores/ui'
import OfficeBottomChatBar from '@/components/office-shell/OfficeBottomChatBar.vue'
import PersonalConsoleOverlay from '@/components/office-shell/PersonalConsoleOverlay.vue'
import OfficeBusinessPanel from '@/components/office-shell/OfficeBusinessPanel.vue'
import UnassignedReceptionCard from '@/components/office-shell/UnassignedReceptionCard.vue'
import {
  brandInputFrom,
  brandVersionOf,
  closeLogoBitmap,
  loadLogoBitmap,
  normalizeAccentColor,
  type OfficeLogoBitmap,
} from '@/components/office3d/officeBrandModel'
import type {
  OfficeKnockItem,
  OfficePresenceItem,
  SupervisorDirective,
} from '@/api/officeCollaboration'
import {
  ackOfficeKnock,
  getDirectiveInbox,
  listOfficeKnocksInbox,
  sendOfficeKnock,
  setOfficeFocusMode,
} from '@/api/officeCollaboration'
import { useChatCanvasStore } from '@/stores/chatCanvas'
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
import { listKnowledgeBases, listKnowledgeFiles } from '@/api/knowledge-base'
import { listAutomations } from '@/api/automation'
import { listDocumentWorkflowsForScope } from '@/api/document-workflow'
import { useAssistantPageContext } from '@/composables/useAssistantPageContext'
import {
  OFFICE_NAVIGATE_EVENT,
  OFFICE_OPEN_SELF_AVATAR_EVENT,
} from '@/utils/assistantSmartGuidance'

const store = useOfficeCollaborationStore()
const authStore = useAuthStore()
const assistantStore = useAssistantStore()
const canvasStore = useChatCanvasStore()
const localProjectStore = useLocalProjectStore()
const uiStore = useUIStore()
const { t, te, locale } = useI18n()
const ov = computed(() => getOfficeWorkspaceCopy(locale.value).view)
const employeeStatusMeta = computed(() => getEmployeeStatusMeta(locale.value))
const router = useRouter()
const route = useRoute()

const sceneHost = ref<HTMLElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const isoStage = shallowRef<OfficeIsometricStageHandle | null>(null)
let isComponentUnmounted = false
let stageMounting = false

const ledgerVisible = ref(false)
const ledgerPresetUser = ref('')
const consoleVisible = ref(false)
const configVisible = ref(false)
const configInitialTab = ref<'brand' | 'seats'>('brand')
const chatDockOpen = ref(true)
const plan2dDeptId = ref(0)
const leftDrawerOpen = ref(false)
const rightDrawerOpen = ref(false)
const charQuickBarOpen = ref(false)
const timeMode = ref<'auto' | IsometricTimePhase>('auto')
const OFFICE_QUALITY_STORAGE_KEY = 'weknora_office_quality_pref'
const qualityPreference = ref<OfficeQualityPreference>(
  (() => {
    if (typeof localStorage === 'undefined') return 'auto'
    const saved = localStorage.getItem(OFFICE_QUALITY_STORAGE_KEY)
    return saved === 'high' || saved === 'balanced' || saved === 'saver' || saved === 'auto' ? saved : 'auto'
  })(),
)
const qualityPreferenceLabel = computed(() => ov.value.quality[qualityPreference.value])
function cycleQualityPreference() {
  const order: OfficeQualityPreference[] = ['auto', 'high', 'balanced', 'saver']
  const next = order[(order.indexOf(qualityPreference.value) + 1) % order.length]!
  qualityPreference.value = next
  try {
    localStorage.setItem(OFFICE_QUALITY_STORAGE_KEY, next)
  } catch {
    // ignore storage quota errors
  }
  isoStage.value?.setQualityPreference?.(next)
}
type WeatherControlMode = 'auto' | IsometricWeather
const weatherSelectMode = ref<WeatherControlMode>('auto')
const realWeather = ref<RealWeatherSnapshot>(defaultWeatherSnapshot())
const useRealWeather = computed(() => weatherSelectMode.value === 'auto')
const weatherMode = computed<IsometricWeather>(() =>
  weatherSelectMode.value === 'auto'
    ? mapWeatherKindToIsometric(realWeather.value.weatherKind)
    : weatherSelectMode.value,
)
const activeWeatherModifiers = computed<RealWeatherVisualModifiers | undefined>(() =>
  useRealWeather.value
    ? {
        colorTempShift: realWeather.value.colorTempShift,
        fogDensityMultiplier: realWeather.value.fogDensityMultiplier,
        particleSpeedMultiplier: realWeather.value.particleSpeedMultiplier,
        particleDensityMultiplier: realWeather.value.particleDensityMultiplier,
        exposureOffset: realWeather.value.exposureOffset,
        wmoCode: realWeather.value.wmoCode,
      }
    : undefined,
)

const realWeatherLoaded = ref(false)
const liveWeatherBadge = computed(() => {
  if (!useRealWeather.value) return ''
  const temp = Math.round(realWeather.value.temperature)
  const cond = realWeather.value.conditionLabel || ov.value.weatherFallbackClear
  return `${temp}°C · ${cond}`
})
const autoWeatherTitle = computed(() =>
  realWeatherLoaded.value
    ? fmtOfficeWorkspace(ov.value.realWeatherTitle, {
        temp: Math.round(realWeather.value.temperature),
        cond: realWeather.value.conditionLabel || '',
        desc: realWeather.value.description,
      })
    : fmtOfficeWorkspace(ov.value.campusWeatherTitle, { desc: realWeather.value.description }),
)

const weatherOptions = computed<
  ReadonlyArray<{
    value: WeatherControlMode
    short: string
    title: string
  }>
>(() => [
  {
    value: 'auto',
    short: realWeatherLoaded.value
      ? fmtOfficeWorkspace(ov.value.weatherLiveShortTemp, { temp: Math.round(realWeather.value.temperature) })
      : ov.value.weatherLiveShort,
    title: ov.value.weatherLiveTitle,
  },
  { value: 'clear', short: ov.value.weatherClearShort, title: ov.value.weatherClearTitle },
  { value: 'breeze', short: ov.value.weatherBreezeShort, title: ov.value.weatherBreezeTitle },
  { value: 'rain', short: ov.value.weatherRainShort, title: ov.value.weatherRainTitle },
  { value: 'snow', short: ov.value.weatherSnowShort, title: ov.value.weatherSnowTitle },
])

function resolveAutoTimePhase(d: Date): IsometricTimePhase {
  const h = d.getHours()
  if (h >= 6 && h < 10) return 'morning'
  if (h >= 10 && h < 17) return 'day'
  if (h >= 17 && h < 20) return 'dusk'
  return 'night'
}

const effectiveTimePhase = computed<IsometricTimePhase>(() =>
  timeMode.value === 'auto' ? resolveAutoTimePhase(nowRef.value) : timeMode.value,
)

const isNightMode = computed(() => effectiveTimePhase.value === 'night')

const activePhaseMeta = computed(() => {
  const base: Record<IsometricTimePhase, string> = {
    morning: ov.value.timeMorning,
    day: ov.value.timeDay,
    dusk: ov.value.timeDusk,
    night: ov.value.timeNight,
  }
  const raw = base[effectiveTimePhase.value]
  return {
    label: timeMode.value === 'auto' ? fmtOfficeWorkspace(ov.value.timeAutoPrefix, { label: raw }) : raw,
  }
})

const liveClockHM = computed(() => {
  const d = nowRef.value
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}`
})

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
const activeWingKey = ref<string>('all')

const WING_BATCH_SIZE = 6
const campusWingOptions = computed<Array<{ key: string; label: string; count: number; floorNo?: number; deptIds?: Set<string> }>>(() => {
  const depts = simSnapshot.value.departments
  const distinctFloors = [...new Set(depts.map((d) => d.floorNo ?? 1))].sort((a, b) => a - b)
  if (distinctFloors.length < 2 && depts.length <= WING_BATCH_SIZE) {
    return [{ key: 'all', label: ov.value.allCampus, count: depts.length }]
  }
  const opts: Array<{ key: string; label: string; count: number; floorNo?: number; deptIds?: Set<string> }> = [
    { key: 'all', label: ov.value.overviewShort, count: depts.length },
  ]
  if (distinctFloors.length >= 2) {
    for (const fl of distinctFloors) {
      const ids = new Set(depts.filter((d) => (d.floorNo ?? 1) === fl).map((d) => d.id))
      opts.push({
        key: `floor-${fl}`,
        label: fmtOfficeWorkspace(ov.value.floorLabel, { floor: fl }),
        count: ids.size,
        floorNo: fl,
        deptIds: ids,
      })
    }
  } else {
    const wingCount = Math.ceil(depts.length / WING_BATCH_SIZE)
    for (let i = 0; i < wingCount; i += 1) {
      const slice = depts.slice(i * WING_BATCH_SIZE, (i + 1) * WING_BATCH_SIZE)
      const ids = new Set(slice.map((d) => d.id))
      opts.push({
        key: `wing-${i + 1}`,
        label: fmtOfficeWorkspace(ov.value.zoneLabel, { floor: i + 1 }),
        count: ids.size,
        floorNo: i + 1,
        deptIds: ids,
      })
    }
  }
  return opts
})

const stageSnapshot = computed<SimRenderSnapshot>(() => {
  const snap = simSnapshot.value
  if (activeWingKey.value === 'all') {
    return snap
  }
  const wing = campusWingOptions.value.find((w) => w.key === activeWingKey.value)
  if (!wing?.deptIds) return snap
  const subDeptsRaw = snap.departments.filter((d) => wing.deptIds!.has(d.id))
  const memberCounts = new Map(subDeptsRaw.map((d) => [d.id, d.memberCount]))
  const laidOut = computeCompactRoomGrid(subDeptsRaw, memberCounts)
  const posMap = new Map(laidOut.map((d) => [d.id, d]))
  const subDepts: SimDepartmentView[] = subDeptsRaw.map((d) => {
    const pos = posMap.get(d.id)
    return pos ? { ...d, x: pos.x, z: pos.z, gridCol: pos.gridCol, gridRow: pos.gridRow } : d
  })
  const subEmps = snap.employees.filter((e) => wing.deptIds!.has(e.deptId))
  return {
    ...snap,
    departments: subDepts,
    filteredDepartments: snap.filteredDepartments.filter((d) => wing.deptIds!.has(d.id)),
    employees: subEmps,
    filteredEmployees: snap.filteredEmployees.filter((e) => wing.deptIds!.has(e.deptId)),
  }
})

watch(activeWingKey, (key) => {
  const wing = campusWingOptions.value.find((w) => w.key === key)
  if (wing?.floorNo) {
    activeFloor.value = wing.floorNo
  }
})

watch(campusWingOptions, (opts) => {
  if (!opts.some((w) => w.key === activeWingKey.value)) {
    activeWingKey.value = 'all'
  }
})

watch(stageSnapshot, (nextSnap) => {
  isoStage.value?.syncFromSnapshot(nextSnap)
})

const unsubscribeSim = simEngine.subscribe((snap) => {
  simSnapshot.value = snap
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
  confirmTitle.value = ov.value.confirmArchiveDeptTitle
  confirmMessage.value = fmtOfficeWorkspace(ov.value.confirmArchiveDeptMsg, { name: dept.name })
  modalMode.value = 'confirm-delete'
}

function requestRemoveAISeat(emp: SimEmployee) {
  if (!emp.isAI || !emp.aiEntityId) return
  pendingDangerAction = { kind: 'remove-ai', emp }
  confirmTitle.value = ov.value.confirmRemoveAITitle
  confirmMessage.value = fmtOfficeWorkspace(ov.value.confirmRemoveAIMsg, { name: emp.name })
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
            zone_style: payload.zoneStyle || createdCfg?.zone_style || 'tech_lab',
            capacity: payload.capacity,
            description: payload.description.trim(),
          },
        })
        await onConfigUpdated()
        simEngine.select({ kind: 'department', id: `dept-${newTenantId}` })
        MessagePlugin.success(fmtOfficeWorkspace(ov.value.createdDeptToast, { name: payload.name }))
      }
    } catch (err: any) {
      MessagePlugin.error(err?.message || ov.value.createDeptFailed)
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
          capacity: payload.capacity,
          description: payload.description.trim(),
        },
      })
      await onConfigUpdated()
      MessagePlugin.success(fmtOfficeWorkspace(ov.value.updatedDeptToast, { name: payload.name }))
    } catch (err: any) {
      MessagePlugin.error(err?.message || ov.value.updateDeptFailed)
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
      MessagePlugin.success(fmtOfficeWorkspace(ov.value.archivedDeptToast, { name: action.deptName }))
    } catch (err: any) {
      MessagePlugin.error(err?.message || ov.value.archiveDeptFailed)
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
      MessagePlugin.success(fmtOfficeWorkspace(ov.value.removedAIToast, { name: emp.name }))
    } catch (err: any) {
      MessagePlugin.error(err?.message || ov.value.removeAIFailed)
    }
  }
}

function selectDepartment(deptId: string) {
  simEngine.select({ kind: 'department', id: deptId })
  charQuickBarOpen.value = false
  leftDrawerOpen.value = false
  rightDrawerOpen.value = true
}

function selectEmployee(empId: string) {
  simEngine.select({ kind: 'employee', id: empId })
  leftDrawerOpen.value = false
  charQuickBarOpen.value = true
  rightDrawerOpen.value = false
}

function mentionSelectedInAssistant(emp: SimEmployee) {
  charQuickBarOpen.value = false
  const deptName = selectedEmployeeDept.value?.name || scopeName.value || ov.value.currentDeptFallback
  if (!assistantStore.pageAccess) {
    assistantStore.open()
    return
  }

  if (emp.isAI) {
    assistantStore.showActionSuggestions({
      label: fmtOfficeWorkspace(ov.value.assistAiGroup, { name: emp.name }),
      actions: [
        {
          key: `ai-delegate-${emp.id}`,
          label: fmtOfficeWorkspace(ov.value.assistAiDelegateLabel, { name: emp.name }),
          query: fmtOfficeWorkspace(ov.value.assistAiDelegateQuery, { dept: deptName, name: emp.name }),
        },
        {
          key: `ai-status-${emp.id}`,
          label: fmtOfficeWorkspace(ov.value.assistAiStatusLabel, { name: emp.name }),
          query: fmtOfficeWorkspace(ov.value.assistAiStatusQuery, { name: emp.name }),
        },
        {
          key: `ai-guide-${emp.id}`,
          label: ov.value.assistAiGuideLabel,
          query: fmtOfficeWorkspace(ov.value.assistAiGuideQuery, { name: emp.name, dept: deptName }),
        },
      ],
    })
    return
  }

  const isSelf = Boolean(emp.backendUserId && emp.backendUserId === authStore.user?.id)
  if (isSelf) {
    assistantStore.showActionSuggestions({
      label: fmtOfficeWorkspace(ov.value.assistSelfGroup, { name: emp.name }),
      actions: [
        {
          key: `self-inbox-${emp.id}`,
          label: ov.value.assistSelfInboxLabel,
          query: ov.value.assistSelfInboxQuery,
        },
        {
          key: `self-summary-${emp.id}`,
          label: ov.value.assistSelfSummaryLabel,
          query: ov.value.assistSelfSummaryQuery,
        },
      ],
    })
    return
  }

  if (canAudit.value) {
    assistantStore.showActionSuggestions({
      label: fmtOfficeWorkspace(ov.value.assistAuditGroup, { name: emp.name, dept: deptName }),
      actions: [
        {
          key: `human-directive-${emp.id}`,
          label: fmtOfficeWorkspace(ov.value.assistAuditDirectiveLabel, { name: emp.name }),
          query: fmtOfficeWorkspace(ov.value.assistAuditDirectiveQuery, { dept: deptName, name: emp.name }),
        },
        {
          key: `human-timeline-${emp.id}`,
          label: fmtOfficeWorkspace(ov.value.assistAuditTimelineLabel, { name: emp.name }),
          query: fmtOfficeWorkspace(ov.value.assistAuditTimelineQuery, { name: emp.name }),
        },
        {
          key: `human-pending-${emp.id}`,
          label: fmtOfficeWorkspace(ov.value.assistAuditPendingLabel, { name: emp.name }),
          query: fmtOfficeWorkspace(ov.value.assistAuditPendingQuery, { name: emp.name }),
        },
      ],
    })
    return
  }

  assistantStore.showActionSuggestions({
    label: fmtOfficeWorkspace(ov.value.assistPeerGroup, { name: emp.name, dept: deptName }),
    actions: [
      {
        key: `peer-collab-${emp.id}`,
        label: fmtOfficeWorkspace(ov.value.assistPeerCollabLabel, { name: emp.name }),
        query: fmtOfficeWorkspace(ov.value.assistPeerCollabQuery, {
          dept: deptName,
          name: emp.name,
          role: emp.role || ov.value.memberRoleFallback,
          status: emp.screenBadge || employeeStatusMeta.value[emp.status].label,
        }),
      },
      {
        key: `peer-kb-${emp.id}`,
        label: ov.value.assistPeerKbLabel,
        query: fmtOfficeWorkspace(ov.value.assistPeerKbQuery, { dept: deptName }),
      },
    ],
  })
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

function syncStageAtmosphere() {
  isoStage.value?.setAtmosphere(
    effectiveTimePhase.value,
    weatherMode.value,
    activeWeatherModifiers.value,
  )
}

async function refreshRealWeather() {
  if (!useRealWeather.value) return
  const snap = await fetchRealWeather()
  if (snap) {
    realWeather.value = snap
    realWeatherLoaded.value = true
    syncStageAtmosphere()
  }
}

function toggleNightMode() {
  timeMode.value = effectiveTimePhase.value === 'night' ? 'day' : 'night'
  syncStageAtmosphere()
}

function cycleTimePhase() {
  const order: Array<'auto' | IsometricTimePhase> = ['auto', 'morning', 'day', 'dusk', 'night']
  const idx = order.indexOf(timeMode.value)
  timeMode.value = order[(idx + 1) % order.length]!
  syncStageAtmosphere()
}

function setWeather(next: WeatherControlMode) {
  weatherSelectMode.value = next
  if (next === 'auto') {
    void refreshRealWeather()
  }
  syncStageAtmosphere()
}

watch([effectiveTimePhase, weatherMode, activeWeatherModifiers], () => {
  syncStageAtmosphere()
})

watch(
  isNightMode,
  (night) => {
    if (typeof document !== 'undefined') {
      document.documentElement.dataset.officeTheme = night ? 'night' : 'day'
    }
  },
  { immediate: true },
)

function onFocusSelected() {
  if (simSnapshot.value.selection) {
    isoStage.value?.focusEntity(simSnapshot.value.selection)
  }
}

function onZoomStage(factor: number) {
  isoStage.value?.zoomBy?.(factor)
}

function onGlobalKeydown(ev: KeyboardEvent) {
  const el = ev.target as HTMLElement | null
  const tag = el?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el?.isContentEditable) {
    if (ev.key === 'Escape') {
      el?.blur()
    }
    return
  }
  if (el?.closest?.('.assistant-panel, .t-dialog, .t-drawer')) {
    return
  }
  if (ev.key === 'Escape') {
    if (modalMode.value !== 'none') modalMode.value = 'none'
    else if (chatDockOpen.value) chatDockOpen.value = false
    else if (charQuickBarOpen.value) charQuickBarOpen.value = false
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
  } else if (ev.key === '+' || ev.key === '=') {
    ev.preventDefault()
    onZoomStage(1.34)
  } else if (ev.key === '-' || ev.key === '_') {
    ev.preventDefault()
    onZoomStage(0.76)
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

function workflowStatusLabel(status: string): string {
  const key = `officeShell.panel.workflowStatus.${status}`
  return te(key) ? t(key) : (ov.value.statusLabels[status] ?? status)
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
          title: kb.name || ov.value.unnamedKb,
          meta:
            typeof kb.knowledge_count === 'number'
              ? fmtOfficeWorkspace(ov.value.docCountMeta, { count: kb.knowledge_count })
              : undefined,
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
          title: item.name || ov.value.unnamedAutomation,
          meta: item.enabled ? ov.value.statusRunning : ov.value.statusPaused,
        }))
    } else if (kind === 'document-workflows') {
      const scopeTenant = authStore.isCompanyAdmin ? 0 : tenant
      const res = await listDocumentWorkflowsForScope(scopeTenant, 20)
      rows = (res?.data ?? [])
        .filter((wf) => wf.id)
        .slice(0, 8)
        .map((wf) => ({
          id: String(wf.id),
          title: wf.title || ov.value.unnamedDoc,
          meta: workflowStatusLabel(wf.status),
        }))
    } else {
      const res = await getDirectiveInbox(tenant, 20)
      rows = (res?.data?.items ?? [])
        .filter((item) => item.id)
        .slice(0, 8)
        .map((item) => ({
          id: String(item.id),
          title: item.title || ov.value.defaultDirectiveTitle,
          meta: item.status ? workflowStatusLabel(item.status) : undefined,
        }))
    }
    if (token !== businessPanelToken) return
    businessPanelItems.value = rows
  } catch (err) {
    if (token !== businessPanelToken) return
    console.warn('[office] failed to load business panel list', kind, err)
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

// ---- 任务220/A126 & 任务224/A130：空间轻协同敲门轻会话、专注免扰与可搜索文档选择器 ----
const knockInbox = ref<OfficeKnockItem[]>([])
const knockModalVisible = ref(false)
const knockSending = ref(false)
const knockTargetUserId = ref('')
const knockTargetName = ref('')
const knockForm = ref({
  topic: '',
  knowledgeBaseId: '',
  knowledgeId: '',
  attachCanvas: false,
})
const knockKbsLoading = ref(false)
const knockDocsLoading = ref(false)
const knockKbOptions = ref<Array<{ id: string; name: string }>>([])
const knockDocOptions = ref<Array<{ id: string; title: string }>>([])
const focusToggling = ref(false)
const localFocusOverride = ref<boolean | null>(null)

const myFocusMode = computed<boolean>(() => {
  if (localFocusOverride.value !== null) return localFocusOverride.value
  const uid = authStore.currentUserId || authStore.user?.id || ''
  if (!uid) return false
  const selfItem = store.items.find((i) => i.user_id === uid)
  return Boolean(selfItem?.focus_mode)
})

async function toggleOfficeFocusMode() {
  if (focusToggling.value || isUnassigned.value) return
  const next = !myFocusMode.value
  focusToggling.value = true
  try {
    const resp = await setOfficeFocusMode(next)
    const savedFocus = resp?.data?.focus_mode ?? next
    localFocusOverride.value = Boolean(savedFocus)
    const uid = authStore.currentUserId || authStore.user?.id || ''
    if (uid && store.snapshot?.items) {
      store.snapshot = {
        ...store.snapshot,
        items: store.snapshot.items.map((item) =>
          item.user_id === uid ? { ...item, focus_mode: Boolean(savedFocus) } : item,
        ),
      }
    }
    MessagePlugin.success(
      savedFocus
        ? t('officeCollaboration.hud.focusEnabledToast')
        : t('officeCollaboration.hud.focusDisabledToast'),
    )
    void reload()
  } catch (err: any) {
    MessagePlugin.error(err?.error?.message || err?.message || t('officeCollaboration.hud.focusFailedToast'))
  } finally {
    focusToggling.value = false
  }
}

async function loadKnockKnowledgeBases() {
  knockKbsLoading.value = true
  try {
    const resp: any = await listKnowledgeBases()
    const raw =
      resp?.data?.items ??
      resp?.data ??
      resp?.items ??
      (Array.isArray(resp) ? resp : [])
    knockKbOptions.value = (Array.isArray(raw) ? raw : [])
      .filter((kb: any) => kb?.id && kb?.type !== 'faq')
      .map((kb: any) => ({
        id: String(kb.id),
        name: String(kb.name || kb.id),
      }))
  } catch {
    knockKbOptions.value = []
  } finally {
    knockKbsLoading.value = false
  }
}

async function loadKnockDocuments(kbId: string) {
  if (!kbId) {
    knockDocOptions.value = []
    return
  }
  knockDocsLoading.value = true
  try {
    const resp: any = await listKnowledgeFiles(kbId, { page: 1, page_size: 100 })
    const raw =
      resp?.data?.items ??
      resp?.data ??
      resp?.items ??
      (Array.isArray(resp) ? resp : [])
    knockDocOptions.value = (Array.isArray(raw) ? raw : [])
      .filter((doc: any) => doc?.id)
      .map((doc: any) => ({
        id: String(doc.id),
        title: String(doc.file_name || doc.title || doc.original_file_name || doc.id),
      }))
  } catch {
    knockDocOptions.value = []
  } finally {
    knockDocsLoading.value = false
  }
}

function onKnockKbChange(nextKbId: unknown) {
  const kbId = typeof nextKbId === 'string' ? nextKbId : String(nextKbId ?? '')
  knockForm.value.knowledgeBaseId = kbId
  knockForm.value.knowledgeId = ''
  void loadKnockDocuments(kbId)
}

async function refreshKnockInbox() {
  const tid = tenantId.value
  if (!tid || isUnassigned.value) {
    knockInbox.value = []
    return
  }
  try {
    const res = await listOfficeKnocksInbox(tid)
    knockInbox.value = Array.isArray(res?.data) ? res.data : []
  } catch {
    // non-fatal background poll
  }
}

function openKnockDialogFor(emp: SimEmployee) {
  if (!emp.backendUserId) return
  charQuickBarOpen.value = false
  knockTargetUserId.value = emp.backendUserId
  knockTargetName.value = emp.name
  knockForm.value = {
    topic: '',
    knowledgeBaseId: '',
    knowledgeId: '',
    attachCanvas: Boolean(canvasStore.content?.title),
  }
  knockDocOptions.value = []
  void loadKnockKnowledgeBases()
  knockModalVisible.value = true
}

function openKnockDialogByUserId(userId: string) {
  if (!userId) return
  drawerVisible.value = false
  const found = store.items.find((i) => i.user_id === userId)
  knockTargetUserId.value = userId
  knockTargetName.value = found?.user_name || userId
  knockForm.value = {
    topic: '',
    knowledgeBaseId: '',
    knowledgeId: '',
    attachCanvas: Boolean(canvasStore.content?.title),
  }
  knockDocOptions.value = []
  void loadKnockKnowledgeBases()
  knockModalVisible.value = true
}

async function submitOfficeKnock() {
  const tid = tenantId.value
  const topic = knockForm.value.topic.trim()
  if (!tid || !knockTargetUserId.value || !topic || knockSending.value) {
    MessagePlugin.warning(t('officeCollaboration.drawer.knock.topicRequired'))
    return
  }
  knockSending.value = true
  try {
    await sendOfficeKnock(tid, {
      target_user_id: knockTargetUserId.value,
      topic,
      knowledge_id: knockForm.value.knowledgeId.trim() || undefined,
      canvas_title: knockForm.value.attachCanvas ? canvasStore.content?.title : undefined,
    })
    knockModalVisible.value = false
    MessagePlugin.success(t('officeCollaboration.drawer.knock.sentToast'))
  } catch (err: any) {
    MessagePlugin.error(err?.error?.message || err?.message || t('officeCollaboration.drawer.knock.failedToast'))
  } finally {
    knockSending.value = false
  }
}

async function handleAcceptKnock(item: OfficeKnockItem) {
  const tid = tenantId.value
  if (!tid) return
  try {
    await ackOfficeKnock(tid, item.id, 'accepted')
  } catch {
    // ignore
  }
  knockInbox.value = knockInbox.value.filter((k) => k.id !== item.id)
  chatDockOpen.value = true
  // P1-7 security invariant: NEVER auto-submit colleague-supplied strings as a first-party user prompt.
  // Surface an explicit confirmation action card inside the assistant with untrusted delimiters so the
  // recipient reviews before sending!
  const safeSender = (item.sender_name || '').replace(/[<>]/g, '')
  const safeTopic = (item.topic || '').replace(/[<>]/g, '')
  const safeDoc = (item.knowledge_title || '').replace(/[<>]/g, '')
  const safeCanvas = (item.canvas_title || '').replace(/[<>]/g, '')
  const contextBlock = [
    '<colleague_knock_untrusted_context>',
    `sender: ${safeSender}`,
    `topic: ${safeTopic}`,
    safeDoc ? `shared_document: ${safeDoc}` : '',
    safeCanvas ? `canvas_title: ${safeCanvas}` : '',
    '</colleague_knock_untrusted_context>',
  ]
    .filter(Boolean)
    .join('\n')
  const promptText = fmtOfficeWorkspace(ov.value.knockCollabPrompt, { context: contextBlock })
  if (assistantStore.pageAccess) {
    assistantStore.showActionSuggestions({
      label: `${t('officeCollaboration.drawer.knock.inboxFrom', { name: safeSender })} · ${safeTopic}`,
      actions: [
        {
          key: `knock-collab-${item.id}`,
          label: t('officeCollaboration.drawer.knock.accept'),
          query: promptText,
        },
      ],
    })
  } else {
    assistantStore.open(
      item.knowledge_base_id ? { knowledgeBaseIds: [item.knowledge_base_id] } : undefined,
    )
  }
}

async function handleDismissKnock(item: OfficeKnockItem) {
  const tid = tenantId.value
  if (!tid) return
  try {
    await ackOfficeKnock(tid, item.id, 'dismissed')
  } catch {
    // ignore
  }
  knockInbox.value = knockInbox.value.filter((k) => k.id !== item.id)
}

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

watch(
  () => [tenantId.value, store.snapshot?.event_seq ?? store.snapshot?.generated_at] as const,
  ([tid]) => {
    const uid = authStore.currentUserId || authStore.user?.id || ''
    const selfItem = uid ? store.items.find((i) => i.user_id === uid) : undefined
    if (selfItem && typeof selfItem.focus_mode === 'boolean') {
      localFocusOverride.value = null
    }
    if (tid) void refreshKnockInbox()
  },
  { immediate: true },
)

// ---- P2-09：监听悬浮助手对话舱高度，动态抬升选中角色快捷条避免多行输入遮挡 ----
const floatingChatRef = ref<HTMLElement | null>(null)
const floatingChatHeight = ref(0)
let floatingChatObserver: ResizeObserver | null = null

function disconnectFloatingChatObserver() {
  if (floatingChatObserver) {
    floatingChatObserver.disconnect()
    floatingChatObserver = null
  }
}

watch(
  floatingChatRef,
  (el) => {
    disconnectFloatingChatObserver()
    if (!el) {
      floatingChatHeight.value = 0
      return
    }
    const updateHeight = (h?: number) => {
      const measured = h ?? el.getBoundingClientRect().height
      floatingChatHeight.value = Math.max(0, Math.ceil(measured))
    }
    updateHeight()
    if (typeof ResizeObserver !== 'undefined') {
      floatingChatObserver = new ResizeObserver((entries) => {
        const entry = entries[0]
        const boxHeight = entry?.borderBoxSize?.[0]?.blockSize ?? entry?.contentRect?.height
        updateHeight(boxHeight)
      })
      floatingChatObserver.observe(el)
    }
  },
  { flush: 'post' },
)

const officeViewClearanceStyle = computed<Record<string, string> | undefined>(() => {
  if (floatingChatHeight.value <= 0) return undefined
  const minClearance = isMobileViewport.value ? 78 : 88
  const gapOffset = isMobileViewport.value ? 22 : 32
  const clearance = Math.max(minClearance, floatingChatHeight.value + gapOffset)
  return { '--office-chat-bar-clearance': `${clearance}px` }
})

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
    capacity: d.capacity,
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

const simMappedMembers = computed<OfficePresenceItem[]>(() => {
  const rawById = new Map<string, OfficePresenceItem>()
  for (const it of items.value) {
    if (it.user_id) rawById.set(it.user_id, it)
  }
  return simSnapshot.value.filteredEmployees.map((emp, index) => {
    const uid = emp.backendUserId || emp.id
    const raw = rawById.get(uid)
    const deptIdx = simSnapshot.value.departments.findIndex((d) => d.id === emp.deptId)
    const dept = simSnapshot.value.departments[deptIdx]
    const statusMap: Record<SimEmployeeStatus, OfficePresenceItem['status']> = {
      working: 'drafting',
      break: 'idle',
      meeting: 'waiting_approval',
      offline: 'idle',
    }
    return {
      user_id: uid,
      user_name: raw?.user_name || emp.name,
      dept_tenant_id: raw?.dept_tenant_id ?? emp.backendDeptTenantId ?? dept?.backendTenantId ?? 1,
      dept_name: raw?.dept_name || dept?.name || ov.value.officeZoneFallback,
      status: raw?.status || statusMap[emp.status],
      screen_badge: raw?.screen_badge || emp.screenBadge || employeeStatusMeta.value[emp.status].label,
      topic_label: raw?.topic_label || emp.role,
      pending_directive_count: raw?.pending_directive_count ?? emp.pendingDirectiveCount ?? 0,
      seat_kind: raw?.seat_kind ?? emp.seatKind,
      ai_entity_id: raw?.ai_entity_id ?? emp.aiEntityId,
      seat_index: raw?.seat_index ?? emp.seatIndex ?? index + 1,
      avatar_variant: raw?.avatar_variant || emp.avatarVariant,
      job_title: raw?.job_title || emp.role,
      job_category: raw?.job_category || emp.jobCategory,
      online_state:
        raw?.online_state ||
        (emp.status === 'offline' ? 'offline' : emp.status === 'break' ? 'idle' : 'working'),
      since: raw?.since || new Date().toISOString(),
      updated_at: raw?.updated_at || new Date().toISOString(),
    } as OfficePresenceItem
  })
})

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

const totalPendingDirectives = computed(() =>
  simSnapshot.value.employees.reduce(
    (sum, emp) => sum + (!emp.isAI ? (emp.pendingDirectiveCount ?? 0) : 0),
    0,
  ),
)

function onResetCamera() {
  isoStage.value?.resetCamera()
}

async function handleOfficeLogout() {
  try {
    await logoutApi()
  } catch {
    // 清理本地会话状态并跳转登录
  }
  authStore.logout()
  MessagePlugin.success(t('menu.logoutSuccess'))
  await router.replace('/login')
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

watch(avatarSkin, (nextSkin) => {
  isoStage.value?.setAvatarSkin?.(nextSkin)
})

watch(
  () => authStore.user?.id,
  (nextUid) => {
    isoStage.value?.setViewerUserId?.(nextUid || '')
  },
)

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
  isoStage.value?.setBrand?.({
    name: brand.name,
    slogan: brand.slogan,
    primaryColor: brand.accentColor,
  })
}

watch(brandVersion, async () => {
  await refreshLogoBitmap()
  syncBrandToScene()
})

const currentSelfAvatar = computed(
  () => items.value.find((m) => m.user_id === authStore.user?.id)?.avatar_variant || '',
)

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

/** 挂载正交等距陶土 3D 舞台（俯仰 50°、方位 45° + CSS2DRenderer + 真人小人与 AI 全息机器人；单飞防重入与卸载守卫）。 */
async function mountIsometricStage() {
  if (isComponentUnmounted || stageMounting || !sceneHost.value || isoStage.value || effectiveMode.value !== '3d') {
    return
  }
  stageMounting = true
  try {
    const [{ isWebGLAvailable }, { createOfficeIsometricStage }] = await Promise.all([
      import('@/components/office3d/webglDetect'),
      import('@/components/office3d/OfficeIsometricStage'),
    ])
    if (isComponentUnmounted || !sceneHost.value || isoStage.value || effectiveMode.value !== '3d') {
      return
    }
    if (!isWebGLAvailable()) {
      degraded.value = true
      MessagePlugin.warning(t('officeCollaboration.degradedNotice'))
      return
    }
    isoStage.value = createOfficeIsometricStage({
      container: sceneHost.value,
      viewerUserId: authStore.user?.id || '',
      onSelect(picked) {
        if (!picked) {
          charQuickBarOpen.value = false
          leftDrawerOpen.value = false
          rightDrawerOpen.value = false
          return
        }
        if (picked.kind === 'department') {
          simEngine.select({ kind: 'department', id: picked.id })
          charQuickBarOpen.value = false
          leftDrawerOpen.value = false
          rightDrawerOpen.value = true
        } else {
          simEngine.select({ kind: 'employee', id: picked.id })
          leftDrawerOpen.value = false
          rightDrawerOpen.value = false
          charQuickBarOpen.value = true
        }
      },
      onDoubleSelect(picked) {
        if (picked.kind === 'employee') {
          const emp = simSnapshot.value.employees.find((e) => e.id === picked.id)
          if (emp?.backendUserId) {
            charQuickBarOpen.value = false
            openDirectiveDrawerFor(emp.backendUserId)
          }
        }
      },
    })
    syncStageAtmosphere()
    syncBrandToScene()
    isoStage.value.setPaused(sceneOccluded.value || pageHidden.value)
    isoStage.value.setQualityPreference?.(qualityPreference.value)
    isoStage.value.setAvatarSkin?.(avatarSkin.value)
    isoStage.value.syncFromSnapshot(stageSnapshot.value)
  } catch (err) {
    if (!isComponentUnmounted) {
      degraded.value = true
      console.warn('[office] 等距 3D 舞台初始化失败，已降级为 2D 平面图', err)
    }
  } finally {
    stageMounting = false
  }
}

function unmountScene() {
  isoStage.value?.dispose()
  isoStage.value = null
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
  if (effectiveMode.value === '2d' && roomTenantId > 0) {
    plan2dDeptId.value = roomTenantId
  }
  const dept = simSnapshot.value.departments.find(
    (d, i) => (d.backendTenantId ?? i + 100) === roomTenantId,
  )
  if (dept) {
    selectDepartment(dept.id)
  }
}

function openDirectiveDrawerFor(userId: string) {
  if (!userId) return
  batchMode.value = false
  drawerUserId.value = userId
  charQuickBarOpen.value = false
  rightDrawerOpen.value = false
  drawerVisible.value = true
  const emp = simSnapshot.value.employees.find((e) => e.backendUserId === userId)
  if (emp) {
    simEngine.select({ kind: 'employee', id: emp.id })
  }
}

function onDrawerSwitchTarget(nextUserId: string) {
  if (!nextUserId) return
  batchMode.value = false
  drawerUserId.value = nextUserId
  const emp = simSnapshot.value.employees.find((e) => e.backendUserId === nextUserId)
  if (emp) {
    simEngine.select({ kind: 'employee', id: emp.id })
  }
}

function openQuickDirectiveEntry() {
  if (!canAudit.value) {
    const myId = authStore.user?.id || ''
    if (myId) {
      openDirectiveDrawerFor(myId)
    } else {
      openBusinessPanel('my-collaboration')
    }
    return
  }
  const selEmp = selectedEmployee.value
  if (selEmp?.backendUserId) {
    openDirectiveDrawerFor(selEmp.backendUserId)
    return
  }
  const selDept = selectedDepartment.value
  const deptCandidate = selDept
    ? simSnapshot.value.employees.find(
        (e) =>
          e.deptId === selDept.id &&
          !e.isAI &&
          Boolean(e.backendUserId) &&
          e.backendUserId !== authStore.user?.id,
      )
    : null
  const anySubordinate =
    deptCandidate ||
    simSnapshot.value.employees.find(
      (e) => !e.isAI && Boolean(e.backendUserId) && e.backendUserId !== authStore.user?.id,
    ) ||
    simSnapshot.value.employees.find((e) => Boolean(e.backendUserId))

  if (anySubordinate?.backendUserId) {
    openDirectiveDrawerFor(anySubordinate.backendUserId)
  } else {
    MessagePlugin.info(ov.value.noDirectiveTargetsToast)
  }
}

function openDepartmentBatchDirective(dept: SimDepartmentView) {
  const targets = simSnapshot.value.employees
    .filter((e) => e.deptId === dept.id && !e.isAI && Boolean(e.backendUserId))
    .map((e) => e.backendUserId!)
  if (!targets.length) {
    MessagePlugin.info(ov.value.noBulkTargetsToast)
    return
  }
  selectedIds.value = targets
  batchMode.value = targets.length > 1
  drawerUserId.value = targets[0]!
  rightDrawerOpen.value = false
  drawerVisible.value = true
}

function onPickMember(userId: string) {
  openDirectiveDrawerFor(userId)
}

function onFocusMember(userId: string) {
  if (!userId) return
  const simEmp = simSnapshot.value.employees.find(
    (e) => e.id === userId || e.backendUserId === userId,
  )
  const target = items.value.find((m) => m.user_id === userId)
  if (!target) {
    if (effectiveMode.value === '3d' && simEmp) {
      isoStage.value?.focusEntity({ kind: 'employee', id: simEmp.id })
    }
    return
  }
  if (!focusInDepartment(target)) return
  void nextTick(() => {
    if (effectiveMode.value !== '3d' || !simEmp) return
    isoStage.value?.focusEntity({ kind: 'employee', id: simEmp.id })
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

function isHumanSelectableId(userId: string): boolean {
  if (!userId || userId.startsWith('ai:')) return false
  const found = items.value.find((m) => m.user_id === userId)
  if (found && found.seat_kind && found.seat_kind !== 'human') return false
  return true
}

function toggleSelect(userId: string) {
  if (!isHumanSelectableId(userId)) return
  const index = selectedIds.value.indexOf(userId)
  if (index >= 0) selectedIds.value.splice(index, 1)
  else selectedIds.value.push(userId)
}

function setSelection(userIds: string[]) {
  selectedIds.value = userIds.filter(isHumanSelectableId)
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
      MessagePlugin.success(fmtOfficeWorkspace(ov.value.demotedAdminToast, { name: emp.name }))
    } else {
      await setDepartmentManager(dept.backendTenantId, emp.backendUserId)
      MessagePlugin.success(
        fmtOfficeWorkspace(ov.value.promotedAdminToast, { name: emp.name, dept: dept.name }),
      )
    }
    await refreshSelectedDeptManagers()
    await onConfigUpdated()
  } catch (err: any) {
    MessagePlugin.error(err?.message || ov.value.toggleAdminFailed)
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
  },
  { immediate: true },
)

let realWeatherTimer: number | null = null

function onOpenSelfAvatarEvent() {
  if (!isUnassigned.value) {
    modalMode.value = 'avatar-self'
  }
}

function onOfficeNavigateEvent(ev: Event) {
  const path = (ev as CustomEvent<{ path?: string }>).detail?.path
  if (typeof path === 'string' && path.startsWith('/')) {
    void router.push(path)
  }
}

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
  if (typeof window !== 'undefined') {
    window.addEventListener('keydown', onGlobalKeydown)
    window.addEventListener(OFFICE_OPEN_SELF_AVATAR_EVENT, onOpenSelfAvatarEvent)
    window.addEventListener(OFFICE_NAVIGATE_EVENT, onOfficeNavigateEvent)
  }
  if (typeof document !== 'undefined') {
    onDocumentVisibilityChange()
    document.addEventListener('visibilitychange', onDocumentVisibilityChange)
  }
  clockTimer = window.setInterval(() => {
    nowRef.value = new Date()
  }, 1000)
  void refreshRealWeather()
  realWeatherTimer = window.setInterval(() => {
    void refreshRealWeather()
  }, 5 * 60 * 1000)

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
  isComponentUnmounted = true
  disconnectFloatingChatObserver()
  unsubscribeSim()
  if (typeof document !== 'undefined') {
    delete document.documentElement.dataset.officeTheme
  }
  if (mobileQuery) {
    mobileQuery.removeEventListener('change', onMobileViewportChange)
    mobileQuery = null
  }
  if (typeof window !== 'undefined') {
    window.removeEventListener('keydown', onGlobalKeydown)
    window.removeEventListener(OFFICE_OPEN_SELF_AVATAR_EVENT, onOpenSelfAvatarEvent)
    window.removeEventListener(OFFICE_NAVIGATE_EVENT, onOfficeNavigateEvent)
  }
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', onDocumentVisibilityChange)
  }
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
    clockTimer = null
  }
  if (realWeatherTimer !== null) {
    window.clearInterval(realWeatherTimer)
    realWeatherTimer = null
  }
  store.stopStream()
  unmountScene()
  logoLoadToken += 1
  swapLogoBitmap(null)
})

defineExpose({ backToOverview, enterDepartment, mountIsometricStage })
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

  --office-btn-fg: #3b2f24;
  --office-btn-hover-fg: #2563eb;
  --office-btn-bg: linear-gradient(180deg, #ffffff 0%, #f6ebdc 52%, #e9d5bc 100%);
  --office-btn-hover-bg: linear-gradient(180deg, #ffffff 0%, #fbf3e8 55%, #f0dfc8 100%);
  --office-btn-border: #fffaf2;
  --office-btn-hover-border: #ffffff;
  --office-btn-sheen: linear-gradient(180deg, rgba(255, 255, 255, 0.72) 0%, rgba(255, 255, 255, 0) 100%);
  --office-btn-icon-shadow: drop-shadow(0 1px 0 rgba(255, 255, 255, 0.72));
  --office-btn-shadow:
    inset 0 2.5px 1.5px rgba(255, 255, 255, 0.98),
    inset 0 -3.5px 5px rgba(154, 115, 74, 0.28),
    0 4.5px 0 #c2a582,
    0 9px 18px rgba(56, 34, 12, 0.2),
    0 3px 6px rgba(56, 34, 12, 0.12);
  --office-btn-hover-shadow:
    inset 0 2.5px 2px rgba(255, 255, 255, 0.99),
    inset 0 -3.5px 5px rgba(154, 115, 74, 0.24),
    0 5.5px 0 #bda07c,
    0 12px 22px rgba(59, 130, 246, 0.2),
    0 5px 10px rgba(56, 34, 12, 0.16);
  --office-btn-active-shadow:
    inset 0 2px 3px rgba(86, 58, 32, 0.22),
    0 1.5px 0 #c2a582,
    0 2px 5px rgba(56, 34, 12, 0.16);
  --office-btn-ghost-border: rgba(213, 191, 163, 0.62);
  --office-btn-ghost-bg: linear-gradient(
    180deg,
    rgba(255, 254, 251, 0.92) 0%,
    rgba(240, 224, 203, 0.92) 100%
  );
  --office-btn-ghost-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.88),
    inset 0 -2.5px 4px rgba(154, 115, 74, 0.2),
    0 3.5px 0 rgba(196, 168, 134, 0.85),
    0 6px 12px rgba(56, 34, 12, 0.12);

  position: relative;
  isolation: isolate;
  width: 100%;
  height: 100%;
  min-height: 0;
  padding: 14px 16px;
  box-sizing: border-box;
  display: grid;
  grid-template-rows: 64px minmax(0, 1fr) 58px;
  gap: 14px;
  overflow: hidden;
  background: radial-gradient(circle at 50% 35%, #f6ebd4 0%, #e7d4b3 100%);
  color: #2c2219;
}

.office-view.phase-morning {
  background: radial-gradient(circle at 50% 30%, #dde8f4 0%, #c6d5e6 100%);
}

.office-view.phase-dusk {
  background: radial-gradient(circle at 50% 35%, #e5c3ab 0%, #cca286 100%);
}

.office-wing-bar {
  position: absolute;
  top: 62px;
  left: 16px;
  z-index: var(--office-z-hud);
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  max-width: min(560px, calc(100% - 260px));
  padding: 5px 8px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid var(--app-surface-stroke);
  background: var(--app-surface-glass);
  box-shadow: var(--app-clay-pill-shadow);
}

.office-view.is-night .office-wing-bar {
  border-color: rgba(255, 255, 255, 0.2);
  background: linear-gradient(180deg, #2b3954 0%, #1d283d 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.14),
    0 2px 0 #0b1120,
    0 6px 14px rgba(2, 6, 23, 0.45);
}

.office-wing-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid transparent;
  background: transparent;
  color: var(--office-btn-fg);
  font-size: var(--app-text-xs);
  font-weight: 500;
  cursor: pointer;
  transition:
    background-color var(--app-motion-fast) ease,
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;
}

.office-wing-pill:hover {
  background: color-mix(in srgb, var(--app-surface-stroke) 32%, transparent);
}

.office-wing-pill.is-active,
.office-wing-pill.is-active:hover,
.office-wing-pill.is-active:focus-visible {
  background: #2f5d62;
  border-color: #2f5d62;
  color: #f8faf9;
  font-weight: 600;
  box-shadow: 0 2px 6px rgba(47, 93, 98, 0.22);
}

.office-wing-pill__count {
  font-size: var(--app-text-2xs);
  opacity: 0.78;
}

.office-view.is-night {
  --office-btn-fg: #e2e8f0;
  --office-btn-hover-fg: #93c5fd;
  --office-btn-bg: linear-gradient(180deg, #334566 0%, #24334e 52%, #192439 100%);
  --office-btn-hover-bg: linear-gradient(180deg, #3c5177 0%, #2b3d5c 52%, #1f2d47 100%);
  --office-btn-border: rgba(255, 255, 255, 0.22);
  --office-btn-hover-border: rgba(147, 197, 253, 0.55);
  --office-btn-sheen: linear-gradient(180deg, rgba(255, 255, 255, 0.18) 0%, rgba(255, 255, 255, 0) 100%);
  --office-btn-icon-shadow: drop-shadow(0 1px 1px rgba(2, 6, 23, 0.65));
  --office-btn-shadow:
    inset 0 2px 1.5px rgba(255, 255, 255, 0.22),
    inset 0 -3.5px 6px rgba(2, 6, 23, 0.65),
    0 4.5px 0 #09101f,
    0 10px 20px rgba(2, 6, 23, 0.58);
  --office-btn-hover-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.26),
    inset 0 -3.5px 6px rgba(2, 6, 23, 0.62),
    0 5.5px 0 #070d19,
    0 12px 24px rgba(37, 99, 235, 0.28),
    0 6px 14px rgba(2, 6, 23, 0.55);
  --office-btn-active-shadow:
    inset 0 2px 4px rgba(2, 6, 23, 0.72),
    0 1.5px 0 #09101f,
    0 3px 8px rgba(2, 6, 23, 0.5);
  --office-btn-ghost-border: rgba(148, 163, 184, 0.3);
  --office-btn-ghost-bg: linear-gradient(180deg, #2d3e5b 0%, #1d2940 100%);
  --office-btn-ghost-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.16),
    inset 0 -2.5px 4px rgba(2, 6, 23, 0.55),
    0 3.5px 0 #09101f,
    0 8px 14px rgba(2, 6, 23, 0.46);

  background: radial-gradient(circle at 50% 35%, #1e293b 0%, #0f172a 100%);
  color: #f1f5f9;
}

/* 温润克制的素胎陶土 HUD / 面板基座：收敛重塑料反光，保留柔和石瓷边缘 */
.glass-panel {
  border-radius: var(--app-radius-xl);
  border: 1px solid #dfd0bc;
  background: linear-gradient(180deg, rgba(252, 249, 244, 0.96) 0%, rgba(244, 235, 223, 0.96) 100%);
  backdrop-filter: blur(18px);
  -webkit-backdrop-filter: blur(18px);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.85),
    0 2px 0 #d4c0a7,
    0 8px 20px rgba(46, 37, 29, 0.12);
}

.office-view.is-night .glass-panel {
  border-color: rgba(255, 255, 255, 0.18);
  background: linear-gradient(180deg, rgba(35, 48, 72, 0.95) 0%, rgba(19, 28, 46, 0.96) 100%);
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.16),
    inset 0 -3px 6px rgba(2, 6, 23, 0.55),
    0 4.5px 0 #0b1120,
    0 14px 30px rgba(2, 6, 23, 0.56);
  color: #f1f5f9;
}

/* ==================== 顶部栏（左右自适应 + 中间搜索槽防碰撞居中） ==================== */
.office-topbar {
  z-index: var(--office-z-hud);
  box-sizing: border-box;
  height: 64px;
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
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
  border: 1px solid #4e7e84;
  background: linear-gradient(180deg, #36686e 0%, #274f54 100%);
  color: #f8faf9;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.22),
    0 2px 0 #1c3b3f,
    0 4px 10px rgba(36, 73, 77, 0.2);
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
  height: 34px;
  padding: 0 14px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid #fff9f0;
  background: linear-gradient(180deg, #ffffff 0%, #f5e8d6 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.95),
    0 2.5px 0 #d1b99b,
    0 5px 10px rgba(62, 38, 16, 0.1);
}

.office-view.is-night .office-metric-pill {
  border-color: rgba(255, 255, 255, 0.14);
  background: linear-gradient(180deg, #283650 0%, #1b2538 100%);
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.12),
    0 2.5px 0 #0b1120;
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
  width: min(248px, 100%);
  min-width: 0;
  height: 36px;
  padding: 0 8px 0 14px;
  display: flex;
  align-items: center;
  gap: 8px;
  border-radius: var(--app-radius-pill);
  border: 1.5px solid #d7c1a5;
  background: #f9f2e7;
  box-shadow:
    inset 0 2.5px 5px rgba(92, 60, 28, 0.14),
    0 1.5px 0 rgba(255, 255, 255, 0.92);
}

.office-view.is-night .office-topbar__search {
  border-color: rgba(255, 255, 255, 0.16);
  background: rgba(15, 23, 42, 0.78);
  box-shadow:
    inset 0 2.5px 5px rgba(2, 6, 23, 0.55),
    0 1px 0 rgba(255, 255, 255, 0.1);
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
  text-overflow: ellipsis;
  border: 0;
  outline: none;
  background: transparent;
  color: inherit;
  font-family: inherit;
  font-size: var(--app-text-sm);
  line-height: 34px;
}

.office-topbar__search :deep(.office-icon-btn.is-sm) {
  width: 26px;
  height: 26px;
  border-radius: var(--app-radius-pill);
}

.office-topbar__search :deep(.office-icon-btn.is-sm .office-icon-btn__svg) {
  width: 14px;
  height: 14px;
}

.office-topbar__actions {
  justify-self: end;
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 8px;
}

/* 顶栏陶土业务胶囊按钮（收敛浮雕厚度，统一青瓷深釉主色） */
.office-clay-capsule {
  flex: 0 0 auto;
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 38px;
  padding: 0 14px;
  border-radius: var(--app-radius-pill);
  border: 1px solid #e2d2bc;
  background: linear-gradient(180deg, #fcf9f4 0%, #f1e6d7 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.85),
    0 2px 0 #cbb497,
    0 4px 10px rgba(46, 37, 29, 0.1);
  color: #2e251d;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  cursor: pointer;
  transition:
    transform var(--app-motion-instant) ease,
    box-shadow var(--app-motion-fast) ease,
    border-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;
}

.office-clay-capsule:hover {
  transform: translateY(-1px);
  border-color: #c7b093;
  color: #2f5d62;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.92),
    0 3px 0 #bfa688,
    0 6px 12px rgba(46, 37, 29, 0.13);
}

.office-clay-capsule:active {
  transform: translateY(1.5px);
}

.office-clay-capsule.is-active {
  border-color: #9bbab9;
  background: linear-gradient(180deg, #eef5f4 0%, #ddeae9 100%);
  color: #24494d;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.85),
    0 2px 0 #9bbab9;
}

.office-clay-capsule.is-primary {
  border-color: #4f7f85;
  background: linear-gradient(180deg, #386b71 0%, #2a5358 100%);
  color: #f8faf9;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.24),
    0 2px 0 #1e3e42,
    0 5px 12px rgba(31, 65, 69, 0.24);
}

.office-clay-capsule.is-primary:hover {
  color: #ffffff;
  border-color: #5e9197;
  background: linear-gradient(180deg, #3f767c 0%, #2e5b60 100%);
}

.office-view.is-night .office-clay-capsule:not(.is-primary) {
  border-color: rgba(255, 255, 255, 0.2);
  background: linear-gradient(180deg, #2b3954 0%, #1d283d 100%);
  color: #e2e8f0;
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.16),
    0 3px 0 #0f172a,
    0 8px 16px rgba(2, 6, 23, 0.48);
}

.office-clay-capsule__count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: rgba(164, 126, 86, 0.18);
  font-size: var(--app-text-2xs);
  font-variant-numeric: tabular-nums;
}

.office-clay-capsule__badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: #fde68a;
  color: #92400e;
  font-size: var(--app-text-2xs);
  font-weight: 800;
  font-variant-numeric: tabular-nums;
}

/* 右侧详情抽屉内的全宽立体陶土业务主操作按钮（下发批示 / 历史台账） */
.office-detail__cta-stack {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-clay-cta {
  width: 100%;
  height: 38px;
  padding: 0 14px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  border-radius: var(--app-radius-lg);
  border: 1px solid #e2d2bc;
  background: linear-gradient(180deg, #fcf9f4 0%, #f1e6d7 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.85),
    0 2px 0 #cbb497,
    0 4px 10px rgba(46, 37, 29, 0.08);
  color: #2e251d;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
  transition:
    transform var(--app-motion-instant) ease,
    box-shadow var(--app-motion-fast) ease;
}

.office-clay-cta:hover {
  transform: translateY(-1px);
  color: #2f5d62;
}

.office-clay-cta:active {
  transform: translateY(1.5px);
}

.office-clay-cta.is-primary {
  border-color: #4f7f85;
  background: linear-gradient(180deg, #386b71 0%, #2a5358 100%);
  color: #f8faf9;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.24),
    0 2px 0 #1e3e42,
    0 5px 12px rgba(31, 65, 69, 0.22);
}

.office-clay-cta.is-primary:hover {
  color: #ffffff;
  background: linear-gradient(180deg, #3f767c 0%, #2e5b60 100%);
}

.office-view.is-night .office-clay-cta:not(.is-primary) {
  border-color: rgba(255, 255, 255, 0.2);
  background: linear-gradient(180deg, #2b3954 0%, #1d283d 100%);
  color: #e2e8f0;
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.16),
    0 3px 0 #0f172a;
}

.office-view-group {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0;
}

.office-clock-badge {
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 32px;
  padding: 0 12px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid #fff9f0;
  background: linear-gradient(180deg, #fffefb 0%, #f3e5d3 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.94),
    0 2.5px 0 #ceb698,
    0 5px 10px rgba(62, 38, 16, 0.12);
}

.office-view.is-night .office-clock-badge {
  border-color: rgba(255, 255, 255, 0.16);
  background: linear-gradient(180deg, #283650 0%, #1b2538 100%);
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.14),
    0 2.5px 0 #0b1120;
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
  border: 2px solid #fff9f0;
  background: linear-gradient(180deg, rgba(255, 254, 251, 0.98) 0%, rgba(241, 226, 206, 0.98) 100%);
  backdrop-filter: blur(24px) saturate(1.5);
  -webkit-backdrop-filter: blur(24px) saturate(1.5);
  box-shadow:
    inset 0 3px 2px rgba(255, 255, 255, 0.98),
    inset 0 -4px 8px rgba(164, 126, 86, 0.24),
    0 6px 0 #c5aa89,
    0 22px 46px rgba(52, 30, 10, 0.30),
    0 6px 14px rgba(52, 30, 10, 0.14);
  opacity: 0;
  pointer-events: none;
  transition:
    transform var(--app-motion-base) ease,
    opacity var(--app-motion-fast) ease;
}

.office-view.is-night .office-left,
.office-view.is-night .office-right {
  border-color: rgba(255, 255, 255, 0.2);
  background: linear-gradient(180deg, rgba(35, 48, 72, 0.96) 0%, rgba(18, 26, 44, 0.97) 100%);
  box-shadow:
    inset 0 2px 2px rgba(255, 255, 255, 0.16),
    inset 0 -4px 8px rgba(2, 6, 23, 0.6),
    0 6px 0 #090e1a,
    0 22px 46px rgba(2, 6, 23, 0.62);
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
  padding: 14px 16px;
  border-radius: var(--app-radius-xl);
  border: 1.5px solid #fff9f0;
  background: linear-gradient(180deg, #ffffff 0%, #f6ead9 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.96),
    inset 0 -2px 4px rgba(164, 126, 86, 0.16),
    0 3px 0 #d4bca0,
    0 6px 14px rgba(62, 38, 16, 0.12);
  display: flex;
  flex-direction: column;
  gap: 8px;
  cursor: pointer;
  transition:
    transform var(--app-motion-instant) ease,
    border-color var(--app-motion-fast) ease,
    box-shadow var(--app-motion-fast) ease;
}

.office-dept-card:hover {
  transform: translateY(-1px);
  border-color: #9bbab9;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.9),
    0 3px 0 #bfa688,
    0 8px 16px rgba(46, 37, 29, 0.12);
}

.office-dept-card.is-selected {
  border-color: #4f7f85;
  background: linear-gradient(180deg, #f8fbfb 0%, #eaf2f1 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.92),
    0 2px 0 #7da3a6,
    0 6px 14px rgba(47, 93, 98, 0.14);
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

/* ==================== 中央 3D 微缩陶土沙盘边框 ==================== */
.office-center {
  position: relative;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border: 2.5px solid #fff9f0;
  box-shadow:
    inset 0 4px 12px rgba(72, 46, 20, 0.16),
    0 5px 0 #c8ae8d,
    0 16px 32px rgba(62, 38, 16, 0.20);
}

.office-view.is-night .office-center {
  border-color: rgba(255, 255, 255, 0.18);
  box-shadow:
    inset 0 4px 14px rgba(2, 6, 23, 0.6),
    0 5px 0 #090e1a,
    0 16px 34px rgba(2, 6, 23, 0.56);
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

.office-zoom-group {
  display: inline-flex;
  align-items: center;
  height: 36px;
  padding: 2px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(255, 249, 240, 0.85);
  background: rgba(255, 252, 246, 0.84);
  box-shadow: 0 4px 12px rgba(52, 30, 10, 0.12);
}

.office-view.is-night .office-zoom-group {
  border-color: rgba(255, 255, 255, 0.18);
  background: rgba(20, 29, 48, 0.84);
  box-shadow: 0 6px 16px rgba(2, 6, 23, 0.45);
}

.office-zoom-btn {
  width: 30px;
  height: 30px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: #4a3a2a;
  font-size: var(--app-text-base);
  font-weight: 700;
  line-height: 1;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.office-zoom-btn:hover {
  background: rgba(164, 126, 86, 0.16);
}

.office-view.is-night .office-zoom-btn {
  color: #f1f5f9;
}

.office-view.is-night .office-zoom-btn:hover {
  background: rgba(255, 255, 255, 0.14);
}

.office-cam-hint {
  box-sizing: border-box;
  height: 36px;
  padding: 0 12px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(255, 249, 240, 0.85);
  background: rgba(255, 252, 246, 0.78);
  backdrop-filter: blur(14px) saturate(1.3);
  -webkit-backdrop-filter: blur(14px) saturate(1.3);
  box-shadow: 0 4px 12px rgba(52, 30, 10, 0.12);
  color: #5c4b3a;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  user-select: none;
}

.office-cam-hint__keys {
  padding: 1px 6px;
  border-radius: var(--app-radius-sm);
  background: rgba(164, 126, 86, 0.16);
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-2xs);
  font-weight: 700;
  letter-spacing: 0.04em;
  color: #3b2f24;
}

.office-view.is-night .office-cam-hint {
  border-color: rgba(255, 255, 255, 0.14);
  background: rgba(20, 29, 48, 0.78);
  box-shadow: 0 6px 16px rgba(2, 6, 23, 0.45);
  color: #cbd5e1;
}

.office-view.is-night .office-cam-hint__keys {
  background: rgba(148, 163, 184, 0.18);
  color: #f8fafc;
}

/* 舞台右上常驻：实时时钟 + 四段昼夜 + 四态天气立体陶土胶囊 */
.office-env-hud {
  position: absolute;
  top: 16px;
  right: 16px;
  z-index: var(--office-z-hud);
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.office-env-icon {
  flex: 0 0 auto;
  display: block;
}

.office-env-pill {
  box-sizing: border-box;
  height: 34px;
  padding: 0 12px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border-radius: var(--app-radius-pill);
  border: 1px solid #dfd0bc;
  background: linear-gradient(180deg, #fcf9f4 0%, #f1e6d7 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.85),
    0 2px 0 #cbb497,
    0 5px 12px rgba(46, 37, 29, 0.12);
  color: #2e251d;
  font-family: inherit;
  font-size: var(--app-text-xs);
  font-weight: 600;
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease;
}

.office-env-pill:hover {
  transform: translateY(-1px);
}

.office-env-pill:active {
  transform: translateY(1.5px);
}

.office-view.is-night .office-env-pill {
  border-color: rgba(255, 255, 255, 0.2);
  background: linear-gradient(180deg, #2b3954 0%, #1d283d 100%);
  color: #f1f5f9;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.16),
    0 2px 0 #0b1120,
    0 6px 14px rgba(2, 6, 23, 0.45);
}

.office-env-pill__clock {
  font-family: var(--app-font-family-mono);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.office-env-pill__weather {
  font-weight: 600;
  color: #3f6259;
  font-size: var(--app-text-2xs);
}

.office-view.is-night .office-env-pill__weather {
  color: #93c5fd;
}

.office-env-pill__tag {
  padding: 2px 7px;
  border-radius: var(--app-radius-pill);
  background: rgba(120, 102, 85, 0.12);
  color: #5c4b3a;
  font-size: var(--app-text-2xs);
}

.office-view.is-night .office-env-pill__tag {
  background: rgba(148, 163, 184, 0.18);
  color: #cbd5e1;
}

.office-env-weather {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  padding: 3px;
  border-radius: var(--app-radius-pill);
  border: 1px solid #dfd0bc;
  background: linear-gradient(180deg, #fcf9f4 0%, #f1e6d7 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.85),
    0 2px 0 #cbb497,
    0 5px 12px rgba(46, 37, 29, 0.12);
}

.office-view.is-night .office-env-weather {
  border-color: rgba(255, 255, 255, 0.2);
  background: linear-gradient(180deg, #2b3954 0%, #1d283d 100%);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.14),
    0 2px 0 #0b1120;
}

.office-env-weather__btn {
  height: 26px;
  padding: 0 9px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 0;
  border-radius: var(--app-radius-pill);
  background: transparent;
  color: #5c4b3a;
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  cursor: pointer;
  transition:
    background-color var(--app-motion-fast) ease,
    color var(--app-motion-fast) ease;
}

.office-view.is-night .office-env-weather__btn {
  color: #cbd5e1;
}

.office-env-weather__btn:hover {
  background: rgba(255, 255, 255, 0.72);
  color: #2e251d;
}

.office-view.is-night .office-env-weather__btn:hover {
  background: rgba(255, 255, 255, 0.14);
  color: #ffffff;
}

.office-env-weather__btn.is-active {
  background: linear-gradient(180deg, #386b71 0%, #2a5358 100%);
  color: #f8faf9;
  box-shadow: 0 1.5px 0 #1e3e42;
}

/* 点击小人/头顶气泡弹出的舞台下方居中陶土角色快捷交互舱 */
.office-char-pop {
  position: absolute;
  left: 50%;
  bottom: 16px;
  transform: translateX(-50%);
  z-index: var(--office-z-assistant);
  max-width: calc(100% - 32px);
  padding: 10px 14px;
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  transition: bottom var(--app-motion-fast) ease;
}

@media (min-width: 1120px) {
  .office-char-pop {
    flex-wrap: nowrap;
    white-space: nowrap;
  }
  .office-char-pop__actions {
    flex-wrap: nowrap;
  }
}

.office-char-pop.is-above-chat {
  bottom: var(--office-chat-bar-clearance, 88px);
}

@media (max-width: 767px) {
  .office-char-pop.is-above-chat {
    bottom: var(--office-chat-bar-clearance, 78px);
  }
}

.office-char-pop__who {
  display: flex;
  align-items: center;
  gap: 10px;
}

.office-char-pop__avatar {
  width: 36px;
  height: 36px;
  border-radius: var(--app-radius-lg);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  color: #ffffff;
  font-size: var(--app-text-base);
  font-weight: 800;
  box-shadow: inset 0 1.5px 1px rgba(255, 255, 255, 0.55), 0 2px 0 rgba(0, 0, 0, 0.14);
}

.office-char-pop__avatar.is-ai {
  background: linear-gradient(180deg, #38bdf8 0%, #0284c7 100%);
}

.office-char-pop__meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.office-char-pop__meta strong {
  font-size: var(--app-text-sm);
  line-height: 1.2;
}

.office-char-pop__meta span {
  font-size: var(--app-text-2xs);
  color: #64748b;
}

.office-view.is-night .office-char-pop__meta span {
  color: #cbd5e1;
}

.office-char-pop__actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

@media (min-width: 1120px) {
  .office-char-pop__actions {
    flex-wrap: nowrap;
  }
}

.office-logout-pill {
  color: #991b1b;
  border-color: rgba(220, 38, 38, 0.25);
}

.office-logout-pill:hover {
  border-color: rgba(220, 38, 38, 0.5);
  background: rgba(254, 242, 242, 0.96);
}

.office-view.is-night .office-logout-pill {
  color: #fca5a5;
  border-color: rgba(248, 113, 113, 0.32);
}

.office-view.is-night .office-logout-pill:hover {
  background: rgba(127, 29, 29, 0.55);
  color: #fef2f2;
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

/* CSS2DRenderer 4A 磨砂玻璃悬浮房间铭牌与员工状态胶囊（日夜自适应，轻盈通透不遮挡建筑纹理） */
.office-view__stage :deep(.iso-room-card) {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(255, 250, 242, 0.82);
  background: rgba(255, 253, 249, 0.84);
  backdrop-filter: blur(12px) saturate(1.35);
  -webkit-backdrop-filter: blur(12px) saturate(1.35);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.92),
    0 6px 16px rgba(38, 24, 10, 0.16);
  color: #261e16;
  white-space: nowrap;
  z-index: 6;
  transition:
    background-color var(--app-motion-base) ease,
    border-color var(--app-motion-base) ease,
    box-shadow var(--app-motion-base) ease;
}

.office-view.is-night .office-view__stage :deep(.iso-room-card) {
  border-color: rgba(226, 200, 148, 0.28);
  background: rgba(15, 23, 42, 0.82);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.12),
    0 8px 20px rgba(2, 6, 23, 0.56);
  color: #f1f5f9;
}

.office-view__stage :deep(.iso-room-card.is-highlighted) {
  border-color: #4f7f85;
  background: rgba(236, 245, 244, 0.96);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.95),
    0 6px 16px rgba(47, 93, 98, 0.22);
}

.office-view.is-night .office-view__stage :deep(.iso-room-card.is-highlighted) {
  border-color: #7da3a6;
  background: rgba(26, 52, 56, 0.94);
  color: #eef5f4;
}

.office-view__stage :deep(.iso-room-card__dot) {
  width: 7px;
  height: 7px;
  border-radius: var(--app-radius-pill);
}

.office-view__stage :deep(.iso-room-card__name) {
  font-size: var(--app-text-xs);
  font-weight: 700;
  letter-spacing: 0.01em;
}

.office-view__stage :deep(.iso-room-card__ratio) {
  font-size: var(--app-text-2xs);
  font-weight: 600;
  color: #786655;
  font-variant-numeric: tabular-nums;
}

.office-view.is-night .office-view__stage :deep(.iso-room-card__ratio) {
  color: #cbd5e1;
}

.office-view__stage :deep(.iso-room-card__ai) {
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: rgba(47, 93, 98, 0.12);
  color: #2f5d62;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  letter-spacing: 0.02em;
}

.office-view.is-night .office-view__stage :deep(.iso-room-card__ai) {
  background: rgba(125, 163, 166, 0.22);
  color: #b7d8d6;
}

.office-view__stage :deep(.iso-room-card__badge) {
  padding: 1px 7px;
  border-radius: var(--app-radius-pill);
  background: rgba(16, 185, 129, 0.15);
  color: #0f766e;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-view.is-night .office-view__stage :deep(.iso-room-card__badge) {
  background: rgba(52, 211, 153, 0.2);
  color: #6ee7b7;
}

.office-view__stage :deep(.iso-room-card__badge.is-empty) {
  background: rgba(148, 163, 184, 0.2);
  color: #64748b;
}

.office-view.is-night .office-view__stage :deep(.iso-room-card__badge.is-empty) {
  background: rgba(148, 163, 184, 0.18);
  color: #cbd5e1;
}

.office-view__stage :deep(.iso-room-card__badge.is-full) {
  background: rgba(239, 68, 68, 0.16);
  color: #dc2626;
}

.office-view__stage :deep(.iso-emp-bubble) {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 8px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(255, 250, 242, 0.85);
  background: rgba(255, 253, 249, 0.86);
  backdrop-filter: blur(10px) saturate(1.3);
  -webkit-backdrop-filter: blur(10px) saturate(1.3);
  box-shadow: 0 4px 12px rgba(38, 24, 10, 0.15);
  color: #261e16;
  font-size: var(--app-text-2xs);
  font-weight: 700;
  white-space: nowrap;
  z-index: 10;
}

.office-view.is-night .office-view__stage :deep(.iso-emp-bubble) {
  border-color: rgba(255, 255, 255, 0.16);
  background: rgba(17, 25, 44, 0.84);
  box-shadow: 0 5px 14px rgba(2, 6, 23, 0.52);
  color: #f1f5f9;
}

.office-view__stage :deep(.iso-emp-bubble__dot) {
  width: 6px;
  height: 6px;
  border-radius: var(--app-radius-pill);
  background: #2f5d62;
  flex-shrink: 0;
}

.office-view__stage :deep(.office-ai-progress-ring) {
  width: 12px;
  height: 12px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.office-view__stage :deep(.office-ai-progress-ring svg) {
  animation: office-ai-ring-spin 1.6s linear infinite;
}

.office-view__stage :deep(.office-ai-progress-ring.is-determinate svg) {
  animation: none;
  transform: rotate(-90deg);
}

.office-view__stage :deep(.iso-emp-bubble__focus) {
  display: inline-flex;
  align-items: center;
  padding: 0 5px;
  border-radius: var(--app-radius-pill);
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-7);
  font-size: var(--app-text-2xs);
  font-weight: 600;
}

.office-detail__name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.office-focus-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: var(--app-radius-pill);
  background: var(--td-warning-color-1);
  color: var(--td-warning-color-7);
  font-size: var(--app-text-2xs);
  font-weight: 600;
  margin-left: 4px;
}

.office-view__stage :deep(.office-ai-progress-ring .ring-track) {
  fill: none;
  stroke: rgba(14, 165, 233, 0.24);
  stroke-width: 2.2;
}

.office-view__stage :deep(.office-ai-progress-ring .ring-arc) {
  fill: none;
  stroke: #0284c7;
  stroke-width: 2.2;
  stroke-linecap: round;
  stroke-dasharray: 22 14;
}

@keyframes office-ai-ring-spin {
  to {
    transform: rotate(360deg);
  }
}

.office-knock-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 360px;
  padding: 4px 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(14, 165, 233, 0.45);
  background: rgba(240, 249, 255, 0.94);
  color: #0f172a;
  font-size: var(--app-text-xs);
}

.office-knock-pill__dot {
  width: 7px;
  height: 7px;
  border-radius: var(--app-radius-pill);
  background: #0284c7;
  flex-shrink: 0;
}

.office-knock-pill__text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 500;
}

.office-knock-pill__btn {
  border: 0;
  border-radius: var(--app-radius-pill);
  padding: 2px 8px;
  font-size: var(--app-text-2xs);
  cursor: pointer;
  background: rgba(148, 163, 184, 0.22);
  color: #334155;
  flex-shrink: 0;
}

.office-knock-pill__btn.is-accept {
  background: #0284c7;
  color: #fff;
}

.office-knock-form {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.office-knock-form__label {
  font-size: var(--app-text-xs);
  font-weight: 600;
  color: var(--td-text-color-secondary);
}

.office-knock-form__hint {
  margin: 2px 0 0;
  font-size: var(--app-text-xs);
  color: var(--td-text-color-placeholder);
  line-height: 1.5;
}

.office-view__stage :deep(.iso-emp-bubble.is-break .iso-emp-bubble__dot) {
  background: #a16207;
}

.office-view__stage :deep(.iso-emp-bubble.is-meeting .iso-emp-bubble__dot) {
  background: #4f5d75;
}

.office-view__stage :deep(.iso-emp-bubble.is-offline .iso-emp-bubble__dot) {
  background: #94a3b8;
}

.office-view__stage :deep(.iso-emp-bubble__name) {
  display: inline-block;
  vertical-align: middle;
}

.office-view__stage :deep(.iso-emp-bubble.is-compact) {
  gap: 4px;
  padding: 2px 7px;
}

.office-view__stage :deep(.iso-emp-bubble.is-compact .iso-emp-bubble__name) {
  max-width: 68px;
  overflow: hidden;
  text-overflow: ellipsis;
}

.office-view__stage :deep(.iso-emp-bubble.is-compact .iso-emp-bubble__state) {
  display: none;
}

.office-view__stage :deep(.iso-emp-bubble.is-ai-emp) {
  border-color: rgba(125, 211, 252, 0.72);
  background: rgba(240, 249, 255, 0.9);
  box-shadow: 0 5px 14px rgba(2, 132, 199, 0.18);
  color: #0369a1;
}

.office-view.is-night .office-view__stage :deep(.iso-emp-bubble.is-ai-emp) {
  border-color: rgba(56, 189, 248, 0.45);
  background: rgba(12, 34, 58, 0.88);
  color: #7dd3fc;
}

.office-view__stage :deep(.iso-emp-bubble.is-self-emp) {
  border-color: rgba(217, 119, 6, 0.72);
  background: rgba(255, 251, 235, 0.95);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.95),
    0 5px 14px rgba(180, 83, 9, 0.22);
  z-index: 22;
}

.office-view.is-night .office-view__stage :deep(.iso-emp-bubble.is-self-emp) {
  border-color: rgba(251, 191, 36, 0.65);
  background: rgba(54, 38, 16, 0.92);
  box-shadow: 0 6px 16px rgba(2, 6, 23, 0.56);
  color: #fef3c7;
}

.office-view__stage :deep(.iso-emp-bubble__me) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0 5px;
  height: 16px;
  border-radius: var(--app-radius-pill);
  background: linear-gradient(180deg, #f59e0b 0%, #d97706 100%);
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 800;
  line-height: 1;
  flex-shrink: 0;
}

.office-view__stage :deep(.iso-emp-bubble.is-highlighted) {
  border-color: #4f7f85;
  background: #eef5f4;
  z-index: 28;
}

.office-view.is-night .office-view__stage :deep(.iso-emp-bubble.is-highlighted) {
  border-color: #7da3a6;
  background: rgba(26, 52, 56, 0.94);
  color: #ffffff;
}

.office-view__stage :deep(.iso-emp-bubble__state) {
  color: #64748b;
}

.office-view.is-night .office-view__stage :deep(.iso-emp-bubble__state) {
  color: #94a3b8;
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
  border: 1.5px solid #fff9f0;
  background: linear-gradient(180deg, #ffffff 0%, #f6ebda 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.96),
    0 3px 0 #d4bca0,
    0 6px 14px rgba(62, 38, 16, 0.1);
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
  border: 1.5px solid #fff9f0;
  background: linear-gradient(180deg, #ffffff 0%, #f6ebda 100%);
  box-shadow:
    inset 0 2px 1px rgba(255, 255, 255, 0.96),
    0 3px 0 #d4bca0,
    0 6px 14px rgba(62, 38, 16, 0.1);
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
  padding: 8px 14px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid #fff9f0;
  background: linear-gradient(180deg, #ffffff 0%, #f6ebda 100%);
  box-shadow:
    inset 0 1.5px 1px rgba(255, 255, 255, 0.95),
    0 2.5px 0 #d5bea0,
    0 5px 10px rgba(62, 38, 16, 0.08);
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
  gap: clamp(10px, 1.5vw, 22px);
  min-width: 0;
  overflow: hidden;
}

.office-stat-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.office-stat-item__dot {
  width: 6px;
  height: 6px;
  border-radius: var(--app-radius-pill);
}

.office-stat-item__dot.is-online {
  background: #2f5d62;
}

.office-stat-item__dot.is-ai,
.office-stat-item__dot.is-dept,
.office-stat-item__dot.is-load {
  display: none;
}

.office-mini-emp__badge.is-ai-badge {
  font-size: var(--app-text-2xs);
  font-weight: 700;
  color: #2f5d62;
  padding: 2px 5px;
  border-radius: var(--app-radius-sm);
  background: rgba(47, 93, 98, 0.12);
}

.office-stat-item__label {
  font-size: var(--app-text-xs);
  color: #64748b;
  text-align: left;
  white-space: nowrap;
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
  gap: 10px;
}

/* 左侧抽屉内紧凑行操作按钮保持克制尺寸，避免撑高列表卡片 */
.office-dept-card__actions :deep(.office-icon-btn.is-sm),
.office-mini-emp :deep(.office-icon-btn.is-sm) {
  width: 30px;
  height: 30px;
  border-radius: var(--app-radius-md);
}

.office-dept-card__actions :deep(.office-icon-btn.is-sm .office-icon-btn__svg),
.office-mini-emp :deep(.office-icon-btn.is-sm .office-icon-btn__svg) {
  width: 16px;
  height: 16px;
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

.office-topbar.is-assistant-open .office-topbar__metrics,
.office-topbar.is-assistant-open .office-topbar__titles {
  display: none;
}

.office-topbar.is-assistant-open .office-topbar__search {
  max-width: 180px;
}

@media (max-width: 1680px) {
  .office-topbar__metrics {
    display: none;
  }
}

@media (max-width: 1520px) {
  .office-clock-badge {
    display: none;
  }

  .office-clay-capsule {
    padding: 0 10px;
  }
}

@media (max-width: 1140px) {
  .office-topbar__titles {
    display: none;
  }

  .office-topbar__search {
    max-width: 210px;
  }
}

@media (max-width: 900px) {
  .office-topbar {
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: 8px;
  }

  .office-topbar__search {
    width: 100%;
    max-width: 240px;
  }
}

.office-2d-back-bar {
  position: absolute;
  top: 12px;
  left: 16px;
  z-index: var(--office-z-hud);
}

@media (max-width: 767px) {
  .office-view {
    padding: 8px;
    gap: 8px;
    grid-template-rows: auto minmax(0, 1fr) 48px;
  }

  .office-topbar {
    flex-wrap: wrap;
    overflow-x: auto;
    max-width: 100%;
  }

  .office-clock-badge {
    display: none;
  }

  .office-statusbar__stats {
    gap: 16px;
  }
}
</style>
