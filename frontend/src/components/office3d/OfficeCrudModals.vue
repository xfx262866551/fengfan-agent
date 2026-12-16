<template>
  <Teleport to="body">
    <div
      v-if="mode !== 'none'"
      class="office-modal-backdrop"
      @click.self="onBackdropClick"
    >
      <!-- ==================== 1. 新增 / 编辑真实部门空间弹窗 ==================== -->
      <div
        v-if="mode === 'dept-create' || mode === 'dept-edit'"
        class="office-modal-card is-wide"
        role="dialog"
        aria-modal="true"
        :aria-label="mode === 'dept-create' ? mc.ariaDeptCreate : mc.ariaDeptEdit"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">
            {{ mode === 'dept-create' ? mc.titleDeptCreate : mc.titleDeptEdit }}
          </h3>
          <OfficeIconButton icon="close" :label="mc.closeModal" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>

        <div class="office-modal__body">
          <label class="office-field">
            <span class="office-field__label">{{ mc.deptNameLabel }}</span>
            <input
              v-model="deptForm.name"
              type="text"
              class="office-field__input"
              maxlength="40"
              :placeholder="mc.deptNamePlaceholder"
              @keydown.enter.prevent="submitDept"
            />
          </label>

          <div class="office-field">
            <span class="office-field__label">{{ mc.colorLabel }}</span>
            <div class="office-swatch-row">
              <button
                v-for="hex in MACARON_DEPT_COLORS"
                :key="hex"
                type="button"
                class="office-swatch-dot"
                :class="{ 'is-selected': deptForm.color.toUpperCase() === hex.toUpperCase() }"
                :style="{ backgroundColor: hex }"
                :aria-label="fmtOfficeWorkspace(mc.pickColorAria, { hex })"
                @click="deptForm.color = hex"
              ></button>
            </div>
          </div>

          <div class="office-field-grid">
            <label class="office-field">
              <span class="office-field__label">{{ mc.capacityLabel }}</span>
              <input
                v-model.number="deptForm.capacity"
                type="number"
                min="1"
                max="99"
                class="office-field__input is-num"
              />
              <div class="office-cap-presets">
                <button
                  v-for="capOpt in [6, 8, 12, 24, 36, 48]"
                  :key="capOpt"
                  type="button"
                  class="office-cap-pill"
                  :class="{ 'is-active': deptForm.capacity === capOpt }"
                  @click="deptForm.capacity = capOpt"
                >
                  {{ fmtOfficeWorkspace(mc.seatUnit, { count: capOpt }) }}
                </button>
              </div>
            </label>

            <label class="office-field">
              <span class="office-field__label">{{ mc.floorLabel }}</span>
              <select v-model.number="deptForm.floorNo" class="office-field__select">
                <option v-if="mode === 'dept-create'" :value="0">{{ mc.floorAuto }}</option>
                <option v-for="fl in selectableFloorOptions" :key="fl" :value="fl">{{ fmtOfficeWorkspace(mc.floorOption, { floor: fl }) }}</option>
              </select>
            </label>
          </div>

          <p v-if="deptEditOverCapHint" class="office-field__capacity-note">
            {{ deptEditOverCapHint }}
          </p>

          <div class="office-field">
            <span class="office-field__label">{{ mc.archStyleLabel }}</span>
            <div class="office-style-grid" role="radiogroup" :aria-label="mc.archStyleAria">
              <button
                v-for="st in ZONE_STYLE_LIST"
                :key="st.value"
                type="button"
                class="office-style-card"
                :class="{ 'is-selected': deptForm.zoneStyle === st.value }"
                @click="deptForm.zoneStyle = st.value"
              >
                <div class="office-style-card__top">
                  <div class="office-style-card__swatches" aria-hidden="true">
                    <i :style="{ backgroundColor: st.previewFloorHex }" :title="mc.previewFloorTitle" />
                    <i :style="{ backgroundColor: st.previewWallHex }" :title="mc.previewWallTitle" />
                    <i :style="{ backgroundColor: st.previewAccentHex }" :title="mc.previewAccentTitle" />
                  </div>
                  <em class="office-style-card__badge" :style="styleBadgeStyle(st.previewFloorHex)">
                    {{ st.archBadge }}
                  </em>
                </div>
                <strong>{{ st.label }}</strong>
                <span>{{ st.subtitle }}</span>
              </button>
            </div>
          </div>

          <label class="office-field">
            <span class="office-field__label">{{ mc.descLabel }}</span>
            <input
              v-model="deptForm.description"
              type="text"
              class="office-field__input"
              maxlength="80"
              :placeholder="mc.descPlaceholder"
              @keydown.enter.prevent="submitDept"
            />
          </label>

          <div v-if="mode === 'dept-create' && companyAdmin && archivedDepts.length" class="office-sublist-box">
            <div class="office-field__row">
              <span class="office-field__label">{{ mc.archivedDeptsLabel }}</span>
              <span class="office-field__status-preview">{{ fmtOfficeWorkspace(mc.roomCount, { count: archivedDepts.length }) }}</span>
            </div>
            <div class="office-sublist">
              <div v-for="ad in archivedDepts" :key="ad.id" class="office-sublist__row">
                <div class="office-sublist__info">
                  <strong>{{ ad.name }}</strong>
                  <span>{{ fmtOfficeWorkspace(mc.archivedDeptMeta, { count: ad.member_count }) }}</span>
                </div>
                <OfficeIconButton
                  icon="restore"
                  :label="fmtOfficeWorkspace(mc.restoreDeptLabel, { name: ad.name })"
                  size="sm"
                  variant="primary"
                  :disabled="restoringDeptId === ad.id"
                  @click="restoreArchivedDept(ad)"
                />
              </div>
            </div>
          </div>
        </div>

        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" :label="mc.cancel" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            :label="mode === 'dept-create' ? mc.confirmCreateDept : mc.saveDeptChanges"
            shortcut="Enter"
            variant="primary"
            :disabled="submitting || !deptForm.name.trim()"
            @click="submitDept"
          />
        </footer>
      </div>

      <!-- ==================== 2. 添加真实员工账号入驻部门（邀请已有账号 / 新建系统账号） ==================== -->
      <div
        v-else-if="mode === 'human-add'"
        class="office-modal-card"
        role="dialog"
        aria-modal="true"
        :aria-label="mc.ariaAddHuman"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">
            {{ createdCredentials ? mc.titleHumanCreated : mc.titleHumanAdd }}
          </h3>
          <OfficeIconButton
            icon="close"
            :label="mc.closeModal"
            shortcut="Esc"
            size="sm"
            variant="ghost"
            :disabled="submitting"
            @click="closeHumanModal"
          />
        </header>

        <!-- 新建系统账号自动生成一次性初始密码凭证回显 -->
        <template v-if="createdCredentials">
          <div class="office-cred-box">
            <p class="office-modal__desc">
              {{ mc.credentialsNotice }}
            </p>
            <div class="office-cred-row">
              <span>{{ mc.credName }}</span>
              <strong>{{ createdCredentials.username }}</strong>
            </div>
            <div class="office-cred-row">
              <span>{{ mc.credEmail }}</span>
              <strong>{{ createdCredentials.email }}</strong>
            </div>
            <div v-if="createdCredentials.password" class="office-cred-row">
              <span>{{ mc.credPassword }}</span>
              <code class="office-cred-code">{{ createdCredentials.password }}</code>
            </div>
          </div>
          <footer class="office-modal__foot">
            <OfficeIconButton
              v-if="createdCredentials.password"
              icon="copy"
              :label="mc.copyCredentialsLabel"
              @click="copyCredentials"
            />
            <OfficeIconButton
              icon="check"
              :label="mc.savedAndCloseLabel"
              variant="primary"
              @click="closeHumanModal"
            />
          </footer>
        </template>

        <template v-else>
          <div class="office-modal__body">
            <!-- 待审批无部门员工入部申请闭环队列（公司管理员专属） -->
            <div v-if="companyAdmin && pendingJoinRequests.length" class="office-sublist-box is-join">
              <div class="office-field__row">
                <span class="office-field__label">{{ mc.pendingJoinLabel }}</span>
                <span class="office-field__status-preview">{{ fmtOfficeWorkspace(mc.pendingJoinCount, { count: pendingJoinRequests.length }) }}</span>
              </div>
              <div class="office-sublist">
                <div v-for="jr in pendingJoinRequests" :key="jr.id" class="office-sublist__row">
                  <div class="office-sublist__info">
                    <strong>{{ jr.username && jr.email ? `${jr.username}（${jr.email}）` : (jr.username || jr.email || jr.user_id) }} → {{ deptNameById(jr.dept_tenant_id) }}</strong>
                    <span>{{ jr.reason || mc.defaultJoinReason }}</span>
                  </div>
                  <div class="office-status-icons">
                    <OfficeIconButton
                      icon="check"
                      :label="mc.approveJoinLabel"
                      size="sm"
                      variant="primary"
                      :disabled="reviewingRequestId === jr.id"
                      @click="handleJoinReview(jr, 'approve')"
                    />
                    <OfficeIconButton
                      icon="close"
                      :label="mc.rejectJoinLabel"
                      size="sm"
                      variant="danger"
                      :disabled="reviewingRequestId === jr.id"
                      @click="handleJoinReview(jr, 'reject')"
                    />
                  </div>
                </div>
              </div>
            </div>

            <div v-if="canCreateSystemUser" class="office-mode-bar">
              <span class="office-field__label">{{ fmtOfficeWorkspace(mc.addModeLabel, { mode: humanAddMode === 'create' ? mc.addModeCreate : mc.addModeInvite }) }}</span>
              <div class="office-status-icons">
                <OfficeIconButton
                  icon="user-plus"
                  :label="mc.switchCreateModeLabel"
                  size="sm"
                  :variant="humanAddMode === 'create' ? 'primary' : 'default'"
                  @click="humanAddMode = 'create'"
                />
                <OfficeIconButton
                  icon="directive"
                  :label="mc.switchInviteModeLabel"
                  size="sm"
                  :variant="humanAddMode === 'invite' ? 'primary' : 'default'"
                  @click="humanAddMode = 'invite'"
                />
              </div>
            </div>

            <label class="office-field">
              <span class="office-field__label">{{ mc.targetDeptLabel }}</span>
              <select
                v-model.number="humanForm.deptTenantId"
                class="office-field__select"
                :disabled="!companyAdmin && selectableHumanDepts.length <= 1"
              >
                <option
                  v-for="d in selectableHumanDepts"
                  :key="d.backendTenantId"
                  :value="d.backendTenantId"
                >
                  {{ fmtOfficeWorkspace(mc.deptCapacityOption, { name: d.name, humans: d.humanCount, cap: d.capacity }) }}
                </option>
              </select>
            </label>

            <p v-if="humanAddTargetOverCapHint" class="office-field__capacity-note">
              {{ humanAddTargetOverCapHint }}
            </p>

            <label v-if="humanAddMode === 'create' && canCreateSystemUser" class="office-field">
              <span class="office-field__label">{{ mc.realNameLabel }}</span>
              <input
                v-model="humanForm.username"
                type="text"
                class="office-field__input"
                maxlength="32"
                :placeholder="mc.realNamePlaceholder"
              />
            </label>

            <label class="office-field">
              <span class="office-field__label">{{ mc.emailLabel }}</span>
              <input
                v-model="humanForm.email"
                type="email"
                class="office-field__input"
                maxlength="80"
                :placeholder="mc.emailPlaceholder"
              />
            </label>

            <label v-if="humanAddMode === 'create' && canCreateSystemUser" class="office-field">
              <span class="office-field__label">{{ mc.passwordLabel }}</span>
              <input
                v-model="humanForm.password"
                type="password"
                autocomplete="new-password"
                class="office-field__input"
                :placeholder="mc.passwordPlaceholder"
              />
            </label>

            <div class="office-field-grid">
              <label class="office-field">
                <span class="office-field__label">{{ mc.roleLabel }}</span>
                <select v-model="humanForm.role" class="office-field__select">
                  <option value="contributor">{{ mc.roleContributor }}</option>
                  <option value="viewer">{{ mc.roleViewer }}</option>
                  <option v-if="companyAdmin" value="admin">{{ mc.roleAdmin }}</option>
                </select>
              </label>

              <label class="office-field">
                <span class="office-field__label">{{ mc.jobTitleLabel }}</span>
                <input
                  v-model="humanForm.jobTitle"
                  type="text"
                  class="office-field__input"
                  maxlength="40"
                  :placeholder="mc.jobTitlePlaceholder"
                />
              </label>
            </div>
          </div>

          <footer class="office-modal__foot">
            <OfficeIconButton icon="close" :label="mc.cancel" shortcut="Esc" :disabled="submitting" @click="closeHumanModal" />
            <OfficeIconButton
              icon="check"
              :label="humanAddMode === 'create' ? mc.confirmCreateHuman : mc.confirmInviteHuman"
              shortcut="Enter"
              variant="primary"
              :disabled="submitting || !canSubmitHumanAdd"
              @click="submitHumanAdd"
            />
          </footer>
        </template>
      </div>

      <!-- ==================== 3. 修改真实员工岗位与工位档案弹窗 ==================== -->
      <div
        v-else-if="mode === 'human-edit' && editingEmp"
        class="office-modal-card"
        role="dialog"
        aria-modal="true"
        :aria-label="mc.ariaEditHuman"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">{{ fmtOfficeWorkspace(mc.titleEditHuman, { name: editingEmp.name }) }}</h3>
          <OfficeIconButton icon="close" :label="mc.closeModal" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>

        <div class="office-modal__body">
          <div v-if="companyAdmin && canToggleEditingEmpManager" class="office-mode-bar">
            <span class="office-field__label">
              {{ fmtOfficeWorkspace(mc.orgPermissionLabel, { role: isEditingEmpManager ? mc.orgPermissionAdmin : mc.orgPermissionMember }) }}
            </span>
            <OfficeIconButton
              icon="shield"
              size="sm"
              :variant="isEditingEmpManager ? 'active' : 'primary'"
              :disabled="togglingManager"
              :label="isEditingEmpManager ? mc.demoteManagerLabel : mc.promoteManagerLabel"
              @click="toggleEditingEmpManager"
            />
          </div>

          <label class="office-field">
            <span class="office-field__label">{{ mc.jobTitleLabel }}</span>
            <input
              v-model="profileForm.jobTitle"
              type="text"
              class="office-field__input"
              maxlength="64"
              :placeholder="mc.jobTitleEditPlaceholder"
              @keydown.enter.prevent="submitHumanProfile"
            />
          </label>

          <label class="office-field">
            <span class="office-field__label">{{ mc.jobCategoryLabel }}</span>
            <select v-model="profileForm.jobCategory" class="office-field__select">
              <option v-for="opt in jobCategoryList" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
          </label>

          <label class="office-field">
            <span class="office-field__label">{{ mc.seatIndexLabel }}</span>
            <input
              v-model.number="profileForm.seatIndex"
              type="number"
              min="0"
              max="240"
              class="office-field__input is-num"
            />
          </label>

          <p class="office-modal__hint">
            {{ mc.avatarSelfOnlyNote }}
          </p>
        </div>

        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" :label="mc.cancel" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            :label="mc.saveProfileLabel"
            shortcut="Enter"
            variant="primary"
            :disabled="submitting"
            @click="submitHumanProfile"
          />
        </footer>
      </div>

      <!-- ==================== 4. 独立 AI 数字员工派驻管理弹窗（严禁与真人账号混流） ==================== -->
      <div
        v-else-if="mode === 'ai-seats'"
        class="office-modal-card is-wide"
        role="dialog"
        aria-modal="true"
        :aria-label="mc.ariaManageAI"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">{{ mc.titleManageAI }}</h3>
          <div class="office-status-icons">
            <OfficeIconButton
              icon="sparkles"
              :label="mc.goAgentCenterLabel"
              size="sm"
              @click="emit('go-agents')"
            />
            <OfficeIconButton icon="close" :label="mc.closeModal" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
          </div>
        </header>

        <div class="office-modal__body">
          <p class="office-modal__hint">
            {{ mc.aiScopeNoticePrefix }}<strong>{{ mc.aiScopeNoticeStrong }}</strong>{{ fmtOfficeWorkspace(mc.aiScopeNoticeSuffix, { limit: OFFICE_AI_SEAT_LIMIT }) }}
          </p>

          <label v-if="companyAdmin" class="office-field">
            <span class="office-field__label">{{ mc.selectAIDeptLabel }}</span>
            <select
              v-model.number="aiDeptTenantId"
              class="office-field__select"
              @change="loadAISeatsForSelectedDept"
            >
              <option
                v-for="d in realDepartments"
                :key="d.backendTenantId"
                :value="d.backendTenantId"
              >
                {{ fmtOfficeWorkspace(mc.aiDeptOption, { name: d.name, count: d.aiCount }) }}
              </option>
            </select>
          </label>

          <!-- 快速在当前部门创建真实组织共享智能体并自动勾选派驻 -->
          <div class="office-ai-quick-create">
            <span class="office-field__label">{{ mc.quickAgentLabel }}</span>
            <div class="office-ai-quick-row">
              <input
                v-model="quickAgent.name"
                type="text"
                class="office-field__input"
                maxlength="40"
                :placeholder="mc.quickAgentNamePlaceholder"
              />
              <input
                v-model="quickAgent.description"
                type="text"
                class="office-field__input"
                maxlength="80"
                :placeholder="mc.quickAgentDescPlaceholder"
                @keydown.enter.prevent="createAndDeploySharedAgent"
              />
              <OfficeIconButton
                icon="plus"
                :label="mc.quickAgentCreateLabel"
                variant="primary"
                :disabled="creatingSharedAgent || !quickAgent.name.trim() || !aiDeptTenantId"
                @click="createAndDeploySharedAgent"
              />
            </div>
          </div>

          <div class="office-ai-sec">
            <div class="office-field__row">
              <span class="office-field__label">{{ mc.sharedAgentsLabel }}</span>
              <span class="office-field__status-preview">
                {{ fmtOfficeWorkspace(mc.aiSelectedCount, { selected: selectedAgentIds.length + selectedAutomationIds.length, limit: OFFICE_AI_SEAT_LIMIT }) }}
              </span>
            </div>
            <div v-if="loadingAI" class="office-ai-empty">{{ mc.loadingAILabel }}</div>
            <div v-else-if="eligibleAI.agents.length" class="office-ai-list">
              <label
                v-for="ag in eligibleAI.agents"
                :key="ag.id"
                class="office-ai-option"
              >
                <input
                  v-model="selectedAgentIds"
                  type="checkbox"
                  :value="ag.id"
                  :disabled="!selectedAgentIds.includes(ag.id) && totalPickedAI >= OFFICE_AI_SEAT_LIMIT"
                />
                <span class="office-ai-option__badge">AI</span>
                <div class="office-ai-option__info">
                  <strong>{{ ag.name }}</strong>
                  <span>{{ mc.sharedAgentSub }}</span>
                </div>
              </label>
            </div>
            <div v-else class="office-ai-empty">
              {{ mc.noSharedAgents }}
            </div>
          </div>

          <div class="office-ai-sec">
            <span class="office-field__label">{{ mc.automationWorkersLabel }}</span>
            <div v-if="!loadingAI && eligibleAI.automations.length" class="office-ai-list">
              <label
                v-for="au in eligibleAI.automations"
                :key="au.id"
                class="office-ai-option"
              >
                <input
                  v-model="selectedAutomationIds"
                  type="checkbox"
                  :value="au.id"
                  :disabled="!selectedAutomationIds.includes(au.id) && totalPickedAI >= OFFICE_AI_SEAT_LIMIT"
                />
                <span class="office-ai-option__badge">{{ mc.autoBadge }}</span>
                <div class="office-ai-option__info">
                  <strong>{{ au.name }}</strong>
                  <span>{{ mc.automationSub }}</span>
                </div>
              </label>
            </div>
            <div v-else-if="!loadingAI" class="office-ai-empty">
              {{ mc.noAutomations }}
            </div>
          </div>
        </div>

        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" :label="mc.cancel" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            :label="mc.saveAILabel"
            shortcut="Enter"
            variant="primary"
            :disabled="submitting || loadingAI || !aiDeptTenantId"
            @click="submitAISeats"
          />
        </footer>
      </div>

      <!-- ==================== 5. 危险操作红色二次确认弹窗 ==================== -->
      <div
        v-else-if="mode === 'confirm-delete'"
        class="office-modal-card is-confirm"
        role="alertdialog"
        aria-modal="true"
        :aria-label="mc.ariaConfirm"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title is-danger">{{ confirmTitle }}</h3>
          <OfficeIconButton icon="close" :label="mc.cancelCloseLabel" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>
        <p class="office-modal__desc">{{ confirmMessage }}</p>
        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" :label="mc.cancelKeepLabel" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="trash"
            :label="mc.confirmRemoveLabel"
            variant="danger"
            :disabled="submitting"
            @click="emit('confirm-delete')"
          />
        </footer>
      </div>

      <!-- ==================== 6. 本人自助更换 3D 员工手办 / 萌宠形象弹窗 ==================== -->
      <div
        v-else-if="mode === 'avatar-self'"
        class="office-modal-card is-avatar-picker"
        role="dialog"
        aria-modal="true"
        :aria-label="mc.ariaAvatar"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">{{ mc.titleAvatar }}</h3>
          <OfficeIconButton icon="close" :label="mc.closeModal" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>
        <div class="office-modal__body">
          <p class="office-modal__hint">
            {{ mc.avatarIntroPrefix }}<strong>{{ mc.avatarIntroHumanStrong }}</strong>{{ mc.avatarIntroMid }}<strong>{{ mc.avatarIntroPetStrong }}</strong>{{ mc.avatarIntroSuffix }}
          </p>
          <div class="office-avatar-layout">
            <div class="office-avatar-layout__catalog">
              <div class="office-cap-presets">
                <button
                  type="button"
                  class="office-cap-pill"
                  :class="{ 'is-active': avatarFilter === 'all' }"
                  @click="avatarFilter = 'all'"
                >
                  {{ mc.filterAll }}
                </button>
                <button
                  type="button"
                  class="office-cap-pill"
                  :class="{ 'is-active': avatarFilter === 'human' }"
                  @click="avatarFilter = 'human'"
                >
                  {{ mc.filterHuman }}
                </button>
                <button
                  type="button"
                  class="office-cap-pill"
                  :class="{ 'is-active': avatarFilter === 'pet' }"
                  @click="avatarFilter = 'pet'"
                >
                  {{ mc.filterPet }}
                </button>
                <button
                  type="button"
                  class="office-cap-pill"
                  :class="{ 'is-active': selfAvatarVariant === '' }"
                  @click="selfAvatarVariant = ''"
                  @mouseenter="scheduleHoverPreview('')"
                  @mouseleave="clearHoverPreview"
                  @focus="scheduleHoverPreview('')"
                  @blur="clearHoverPreview"
                >
                  {{ mc.followGlobalAssign }}
                </button>
              </div>
              <div
                class="office-avatar-grid is-tall"
                @mouseleave="clearHoverPreview"
              >
                <button
                  v-for="av in filteredAvatarOptions"
                  :key="av.id"
                  type="button"
                  class="office-avatar-card"
                  :class="{
                    'is-selected': selfAvatarVariant === av.id,
                    'is-previewing': hoveredAvatarVariant === av.id,
                  }"
                  @click="selfAvatarVariant = av.id"
                  @mouseenter="scheduleHoverPreview(av.id)"
                  @focus="scheduleHoverPreview(av.id)"
                  @blur="onAvatarCardBlur"
                >
                  <span
                    v-if="!failedAvatarThumbs[av.id]"
                    class="office-avatar-card__thumb"
                    :style="{ '--avatar-accent': av.accent }"
                  >
                    <img
                      :src="resolveOfficeAvatarThumbUrl(av)"
                      :alt="av.label"
                      loading="lazy"
                      decoding="async"
                      @error="markAvatarThumbFailed(av.id)"
                    />
                  </span>
                  <span
                    v-else
                    class="office-avatar-card__dot"
                    :style="{ backgroundColor: av.accent }"
                  >
                    {{ av.badge }}
                  </span>
                  <div class="office-avatar-card__info">
                    <strong>{{ av.label }}</strong>
                    <span>{{ av.subtitle }}</span>
                  </div>
                </button>
              </div>
            </div>
            <div class="office-avatar-layout__stage">
              <OfficeAvatarPreviewStage
                :option="avatarPreviewTarget.option"
                :is-system-default="avatarPreviewTarget.isSystemDefault"
                :preview-source="avatarPreviewTarget.source"
                :copy="mc.avatarPreview"
              />
            </div>
          </div>
        </div>
        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" :label="mc.cancel" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            :label="mc.saveAvatarLabel"
            shortcut="Enter"
            variant="primary"
            :disabled="submitting"
            @click="submitSelfAvatar"
          />
        </footer>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import { fmtOfficeWorkspace, getOfficeWorkspaceCopy } from '@/i18n/officeWorkspaceCopy'

import type { TenantRole } from '@/api/tenant/members'
import {
  addDepartmentMember,
  listDepartmentManagers,
  listDepartments,
  listPendingJoinRequests,
  reviewJoinRequest,
  setDepartmentManager,
  setDepartmentStatus,
  unsetDepartmentManager,
  type Department,
  type DepartmentJoinRequest,
} from '@/api/organization/departments'
import {
  getOfficeAISeats,
  OFFICE_AI_SEAT_LIMIT,
  updateMyOfficeAvatar,
  updateOfficeAISeats,
  updateOfficeMemberProfile,
  type OfficeAISeatConfig,
  type OfficeJobCategory,
} from '@/api/officeConfig'
import {
  OFFICE_AVATAR_CATALOG,
  resolveAvatarPreviewTarget,
  resolveCampusZoneStyle,
  resolveOfficeAvatarThumbUrl,
  getOfficeAvatarCatalog,
  getCampusZoneStyleOptions,
  type OfficeAvatarSkinMode,
} from './officeCampusModel'
import { aiSeatSelection, eligibleSeatEntities } from './officeConfigForm'
import OfficeAvatarPreviewStage from './OfficeAvatarPreviewStage.vue'
import OfficeIconButton from './OfficeIconButton.vue'
import {
  MACARON_DEPT_COLORS,
  resolveRoomLayoutSpec,
  type SimDepartmentView,
  type SimEmployee,
} from './officeSimEngine'

export type OfficeModalMode =
  | 'none'
  | 'dept-create'
  | 'dept-edit'
  | 'human-add'
  | 'human-edit'
  | 'ai-seats'
  | 'confirm-delete'
  | 'avatar-self'

const { locale } = useI18n()
const mc = computed(() => getOfficeWorkspaceCopy(locale.value).crud)

const jobCategoryList = computed<ReadonlyArray<{ value: OfficeJobCategory; label: string }>>(() => {
  const jc = mc.value.jobCategories
  return [
    { value: 'engineering', label: jc.engineering },
    { value: 'product', label: jc.product },
    { value: 'design', label: jc.design },
    { value: 'ops', label: jc.ops },
    { value: 'sales', label: jc.sales },
    { value: 'finance_hr', label: jc.finance_hr },
    { value: 'executive', label: jc.executive },
    { value: 'general', label: jc.general },
  ]
})

const ZONE_STYLE_LIST = computed(() => getCampusZoneStyleOptions(locale.value))

function styleBadgeStyle(hex: string): Record<string, string> {
  const clean = hex.replace('#', '').trim()
  const num = Number.parseInt(clean.length === 6 ? clean : '334155', 16)
  const r = (num >> 16) & 0xff
  const g = (num >> 8) & 0xff
  const b = num & 0xff
  const luma = 0.299 * r + 0.587 * g + 0.114 * b
  const isLight = luma >= 150
  return {
    backgroundColor: hex,
    color: isLight ? '#1e293b' : '#ffffff',
    borderColor: isLight ? 'rgba(15, 23, 42, 0.18)' : 'transparent',
  }
}

const props = defineProps<{
  mode: OfficeModalMode
  tenantId: number
  companyAdmin: boolean
  canManage?: boolean
  canCreateSystemUser: boolean
  departments: SimDepartmentView[]
  editingDept?: SimDepartmentView | null
  editingEmp?: SimEmployee | null
  currentSelfAvatar?: string
  currentSkinMode?: OfficeAvatarSkinMode
  presetDeptTenantId?: number
  confirmTitle?: string
  confirmMessage?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (
    e: 'submit-dept',
    payload: {
      name: string
      color: string
      capacity: number
      description: string
      floorNo: number
      zoneStyle: string
    },
  ): void
  (e: 'refresh-backend'): void
  (e: 'confirm-delete'): void
  (e: 'go-agents'): void
  (e: 'open-config'): void
}>()

const submitting = ref(false)

const realDepartments = computed(() =>
  props.departments.filter((d) => typeof d.backendTenantId === 'number' && d.backendTenantId > 0),
)

/** 楼层下拉仅开放连续可建楼层（1F ~ 当前其他部门最高连续层 + 1F），防止跳层直建 3F/4F */
const selectableFloorOptions = computed<number[]>(() => {
  const editingId = props.mode === 'dept-edit' ? props.editingDept?.id : undefined
  const otherFloors = props.departments
    .filter((d) => d.id !== editingId)
    .map((d) => (d.floorNo && d.floorNo >= 1 ? Math.floor(d.floorNo) : 1))
  const distinct = [...new Set(otherFloors)].sort((a, b) => a - b)
  const maxContiguous = Math.max(1, distinct.length)
  const cap = Math.min(20, maxContiguous + 1)
  return Array.from({ length: cap }, (_, i) => i + 1)
})

const selectableHumanDepts = computed(() => {
  if (props.companyAdmin) return realDepartments.value
  const scoped = realDepartments.value.filter((d) => d.backendTenantId === props.tenantId)
  return scoped.length ? scoped : realDepartments.value
})

// 1. 部门表单 + 已封存部门恢复列表
const deptForm = reactive({
  name: '',
  color: MACARON_DEPT_COLORS[0] as string,
  capacity: 8,
  floorNo: 0,
  zoneStyle: 'modern_glass',
  description: '',
})
const allBackendDepts = ref<Department[]>([])
const archivedDepts = computed(() =>
  allBackendDepts.value.filter((d) => d.status === 'disabled'),
)
const restoringDeptId = ref<number | null>(null)

// 待审批入驻申请（公司管理员可见）
const pendingJoinRequests = ref<DepartmentJoinRequest[]>([])
const reviewingRequestId = ref('')

// 编辑员工时的部门管理员状态切换
const isEditingEmpManager = ref(false)
const togglingManager = ref(false)
const canToggleEditingEmpManager = computed(() => {
  const emp = props.editingEmp
  if (!emp?.backendUserId || !emp.backendDeptTenantId) return false
  const dept = props.departments.find((d) => d.backendTenantId === emp.backendDeptTenantId)
  return Boolean(dept && !dept.isHq)
})

// 2. 真实员工账号入驻表单
const humanAddMode = ref<'create' | 'invite'>('create')
const humanForm = reactive<{
  deptTenantId: number
  username: string
  email: string
  password: string
  role: TenantRole
  jobTitle: string
}>({
  deptTenantId: 0,
  username: '',
  email: '',
  password: '',
  role: 'contributor',
  jobTitle: '',
})
const createdCredentials = ref<{ username: string; email: string; password?: string } | null>(null)

const canSubmitHumanAdd = computed(() => {
  if (!humanForm.deptTenantId) return false
  const emailOk = /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(humanForm.email.trim())
  if (!emailOk) return false
  if (humanAddMode.value === 'create' && props.canCreateSystemUser) {
    return humanForm.username.trim().length > 0
  }
  return true
})

const deptEditOverCapHint = computed(() => {
  if (props.mode !== 'dept-edit' || !props.editingDept) return ''
  const nextCap = Math.max(1, Math.round(Number(deptForm.capacity) || 0))
  if (nextCap >= props.editingDept.memberCount && nextCap >= props.editingDept.humanCount) return ''
  const keptDesks = resolveRoomLayoutSpec(nextCap, props.editingDept.memberCount).deskCount
  const aiSuffix = props.editingDept.aiCount > 0 ? fmtOfficeWorkspace(mc.value.capacityOverAISuffix, { ai: props.editingDept.aiCount }) : ''
  return fmtOfficeWorkspace(mc.value.capacityOverWarn, { humans: props.editingDept.humanCount, aiSuffix, desks: keptDesks })
})

const humanAddTargetOverCapHint = computed(() => {
  if (props.mode !== 'human-add') return ''
  const targetDept = selectableHumanDepts.value.find((d) => d.backendTenantId === humanForm.deptTenantId)
  if (!targetDept) return ''
  if (targetDept.memberCount < targetDept.capacity && targetDept.humanCount < targetDept.capacity) {
    return ''
  }
  return fmtOfficeWorkspace(mc.value.capacityFullWarn, { humans: targetDept.humanCount, cap: targetDept.capacity })
})

// 3. 真实员工岗位档案表单（个人 3D 形象仅限本人通过 avatar-self 弹窗修改）
const profileForm = reactive<{
  jobTitle: string
  jobCategory: OfficeJobCategory
  seatIndex: number
}>({
  jobTitle: '',
  jobCategory: 'general',
  seatIndex: 0,
})

const selfAvatarVariant = ref('')
const avatarFilter = ref<'all' | 'human' | 'pet'>('all')
const hoveredAvatarVariant = ref<string | null>(null)
const failedAvatarThumbs = reactive<Record<string, boolean>>({})
const AVATAR_HOVER_DEBOUNCE_MS = 120
let avatarHoverTimer: ReturnType<typeof setTimeout> | null = null

const filteredAvatarOptions = computed(() => {
  const catalog = getOfficeAvatarCatalog(locale.value)
  return avatarFilter.value === 'all'
    ? catalog
    : catalog.filter((item) => item.kind === avatarFilter.value)
})

const avatarPreviewTarget = computed(() =>
  resolveAvatarPreviewTarget({
    hoveredVariant: hoveredAvatarVariant.value,
    selectedVariant: selfAvatarVariant.value,
    skinMode: props.currentSkinMode ?? 'human',
    locale: locale.value,
  }),
)

function clearAvatarHoverTimer() {
  if (avatarHoverTimer !== null) {
    clearTimeout(avatarHoverTimer)
    avatarHoverTimer = null
  }
}

function scheduleHoverPreview(variant: string) {
  clearAvatarHoverTimer()
  avatarHoverTimer = setTimeout(() => {
    hoveredAvatarVariant.value = variant
    avatarHoverTimer = null
  }, AVATAR_HOVER_DEBOUNCE_MS)
}

function clearHoverPreview() {
  clearAvatarHoverTimer()
  hoveredAvatarVariant.value = null
}

function onAvatarCardBlur(e: FocusEvent) {
  const next = e.relatedTarget as HTMLElement | null
  if (next && next.closest('.office-avatar-grid')) return
  clearHoverPreview()
}

function markAvatarThumbFailed(id: string) {
  failedAvatarThumbs[id] = true
}

onBeforeUnmount(() => {
  clearAvatarHoverTimer()
})

// 4. AI 数字员工派驻状态
const aiDeptTenantId = ref(0)
const loadingAI = ref(false)
const creatingSharedAgent = ref(false)
const quickAgent = reactive({
  name: '',
  description: '',
})
const rawAISeats = ref<OfficeAISeatConfig>({ agents: [], automations: [] })
const selectedAgentIds = ref<string[]>([])
const selectedAutomationIds = ref<string[]>([])

const eligibleAI = computed(() => eligibleSeatEntities(rawAISeats.value))
const totalPickedAI = computed(
  () => aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value).total,
)

function defaultBackendDeptId(): number {
  const pool = props.mode === 'human-add' ? selectableHumanDepts.value : realDepartments.value
  if (props.presetDeptTenantId && pool.some((d) => d.backendTenantId === props.presetDeptTenantId)) {
    return props.presetDeptTenantId
  }
  return pool[0]?.backendTenantId ?? props.tenantId
}

function deptNameById(deptTenantId: number): string {
  const fromSim = props.departments.find((d) => d.backendTenantId === deptTenantId)
  if (fromSim) return fromSim.name
  const fromAll = allBackendDepts.value.find((d) => d.id === deptTenantId)
  return fromAll?.name || fmtOfficeWorkspace(mc.value.deptFallback, { id: deptTenantId })
}

async function loadArchivedDepartments() {
  if (!props.companyAdmin) {
    allBackendDepts.value = []
    return
  }
  try {
    const res = await listDepartments()
    allBackendDepts.value = Array.isArray(res?.departments) ? res.departments : []
  } catch {
    allBackendDepts.value = []
  }
}

async function restoreArchivedDept(dept: Department) {
  if (!dept?.id || restoringDeptId.value !== null) return
  restoringDeptId.value = dept.id
  try {
    await setDepartmentStatus(dept.id, 'active')
    MessagePlugin.success(fmtOfficeWorkspace(mc.value.restoredDeptToast, { name: dept.name }))
    await loadArchivedDepartments()
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.restoreDeptFailed)
  } finally {
    restoringDeptId.value = null
  }
}

async function loadJoinRequestsForAdmin() {
  if (!props.companyAdmin) {
    pendingJoinRequests.value = []
    return
  }
  try {
    const [reqRes, deptRes] = await Promise.all([
      listPendingJoinRequests(),
      listDepartments().catch(() => ({ departments: [] })),
    ])
    pendingJoinRequests.value = Array.isArray(reqRes?.requests) ? reqRes.requests : []
    if (Array.isArray(deptRes?.departments)) {
      allBackendDepts.value = deptRes.departments
    }
  } catch {
    pendingJoinRequests.value = []
  }
}

async function handleJoinReview(jr: DepartmentJoinRequest, action: 'approve' | 'reject') {
  if (!jr?.id || reviewingRequestId.value) return
  reviewingRequestId.value = jr.id
  try {
    await reviewJoinRequest(jr.id, action)
    pendingJoinRequests.value = pendingJoinRequests.value.filter((item) => item.id !== jr.id)
    MessagePlugin.success(
      action === 'approve'
        ? fmtOfficeWorkspace(mc.value.approvedJoinToast, { name: jr.username || jr.email || jr.user_id })
        : mc.value.rejectedJoinToast,
    )
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.reviewJoinFailed)
  } finally {
    reviewingRequestId.value = ''
  }
}

async function loadEditingEmpManagerFlag() {
  isEditingEmpManager.value = false
  const emp = props.editingEmp
  if (!props.companyAdmin || !emp?.backendUserId || !emp.backendDeptTenantId || !canToggleEditingEmpManager.value) {
    return
  }
  try {
    const res = await listDepartmentManagers(emp.backendDeptTenantId)
    const managers = Array.isArray(res?.managers) ? res.managers : []
    isEditingEmpManager.value = managers.some((m: any) => m.user_id === emp.backendUserId)
  } catch {
    isEditingEmpManager.value = false
  }
}

async function toggleEditingEmpManager() {
  const emp = props.editingEmp
  if (!emp?.backendUserId || !emp.backendDeptTenantId || togglingManager.value) return
  togglingManager.value = true
  try {
    if (isEditingEmpManager.value) {
      await unsetDepartmentManager(emp.backendDeptTenantId, emp.backendUserId)
      isEditingEmpManager.value = false
      MessagePlugin.success(fmtOfficeWorkspace(mc.value.demotedManagerToast, { name: emp.name }))
    } else {
      await setDepartmentManager(emp.backendDeptTenantId, emp.backendUserId)
      isEditingEmpManager.value = true
      MessagePlugin.success(fmtOfficeWorkspace(mc.value.promotedManagerToast, { name: emp.name }))
    }
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.toggleManagerFailed)
  } finally {
    togglingManager.value = false
  }
}

watch(
  () => props.mode,
  (m) => {
    submitting.value = false
    createdCredentials.value = null
    if (m !== 'avatar-self') {
      clearHoverPreview()
    }
    if (m === 'dept-create') {
      deptForm.name = ''
      deptForm.color =
        MACARON_DEPT_COLORS[props.departments.length % MACARON_DEPT_COLORS.length]!
      deptForm.capacity = 8
      deptForm.floorNo = 0
      deptForm.zoneStyle =
        ZONE_STYLE_LIST.value[props.departments.length % ZONE_STYLE_LIST.value.length]?.value || 'tech_lab'
      deptForm.description = ''
      void loadArchivedDepartments()
    } else if (m === 'dept-edit' && props.editingDept) {
      deptForm.name = props.editingDept.name
      deptForm.color = props.editingDept.color
      deptForm.capacity = props.editingDept.capacity
      const maxAllowed = selectableFloorOptions.value[selectableFloorOptions.value.length - 1] ?? 1
      deptForm.floorNo = Math.min(maxAllowed, Math.max(1, props.editingDept.floorNo || 1))
      deptForm.zoneStyle = resolveCampusZoneStyle({
        zone_style: props.editingDept.zoneStyle,
        is_hq: props.editingDept.isHq,
        name: props.editingDept.name,
      })
      deptForm.description = props.editingDept.description
    } else if (m === 'human-add') {
      humanAddMode.value = props.canCreateSystemUser ? 'create' : 'invite'
      humanForm.deptTenantId = defaultBackendDeptId()
      humanForm.username = ''
      humanForm.email = ''
      humanForm.password = ''
      humanForm.role = 'contributor'
      humanForm.jobTitle = ''
      void loadJoinRequestsForAdmin()
    } else if (m === 'human-edit' && props.editingEmp) {
      profileForm.jobTitle =
        props.editingEmp.role === '部门成员' || props.editingEmp.role === mc.value.defaultMemberRole
          ? ''
          : props.editingEmp.role
      profileForm.jobCategory = (props.editingEmp.jobCategory as OfficeJobCategory) || 'general'
      profileForm.seatIndex = props.editingEmp.seatIndex ?? 0
      void loadEditingEmpManagerFlag()
    } else if (m === 'avatar-self') {
      selfAvatarVariant.value = props.currentSelfAvatar || ''
      avatarFilter.value = 'all'
      clearHoverPreview()
    } else if (m === 'ai-seats') {
      aiDeptTenantId.value = defaultBackendDeptId()
      quickAgent.name = ''
      quickAgent.description = ''
      void loadAISeatsForSelectedDept()
    }
  },
  { immediate: true },
)

function onBackdropClick() {
  if (submitting.value || createdCredentials.value) return
  emit('close')
}

function closeHumanModal() {
  createdCredentials.value = null
  emit('close')
}

function submitDept() {
  const name = deptForm.name.trim()
  if (!name) return
  emit('submit-dept', {
    name,
    color: deptForm.color,
    capacity: Math.max(1, Math.min(99, Number(deptForm.capacity) || 8)),
    description: deptForm.description.trim(),
    floorNo: Math.max(0, Math.min(20, Math.round(Number(deptForm.floorNo) || 0))),
    zoneStyle: deptForm.zoneStyle || 'modern_glass',
  })
}

async function submitHumanAdd() {
  if (!canSubmitHumanAdd.value || submitting.value) return
  submitting.value = true
  try {
    const email = humanForm.email.trim()
    const targetDeptId = humanForm.deptTenantId
    const isCreate = humanAddMode.value === 'create' && props.canCreateSystemUser
    const effectiveRole: 'contributor' | 'viewer' | 'admin' =
      props.companyAdmin && humanForm.role === 'admin'
        ? 'admin'
        : humanForm.role === 'viewer'
          ? 'viewer'
          : 'contributor'

    const res = await addDepartmentMember(targetDeptId, {
      email,
      role: effectiveRole,
      create_account: isCreate,
      username: isCreate ? humanForm.username.trim() : undefined,
      password: isCreate && humanForm.password.trim() ? humanForm.password.trim() : undefined,
      job_title: humanForm.jobTitle.trim() || undefined,
      job_category: 'general',
    })
    const resultData = res?.data || (res as any)
    const generatedPassword = resultData?.generated_password

    emit('refresh-backend')

    if (generatedPassword) {
      createdCredentials.value = {
        username: resultData?.username || humanForm.username.trim(),
        email,
        password: generatedPassword,
      }
      MessagePlugin.success(mc.value.createdHumanToast)
    } else {
      MessagePlugin.success(mc.value.invitedHumanToast)
      emit('close')
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.addMemberFailed)
  } finally {
    submitting.value = false
  }
}

async function copyCredentials() {
  if (!createdCredentials.value) return
  const text = [
    fmtOfficeWorkspace(mc.value.credCopyName, { val: createdCredentials.value.username }),
    fmtOfficeWorkspace(mc.value.credCopyEmail, { val: createdCredentials.value.email }),
    createdCredentials.value.password
      ? fmtOfficeWorkspace(mc.value.credCopyPassword, { val: createdCredentials.value.password })
      : '',
  ]
    .filter(Boolean)
    .join('\n')
  try {
    await navigator.clipboard.writeText(text)
    MessagePlugin.success(mc.value.copiedCredsToast)
  } catch {
    MessagePlugin.warning(mc.value.manualCopyCredsWarn)
  }
}

async function submitHumanProfile() {
  const emp = props.editingEmp
  if (!emp?.backendUserId || submitting.value) return
  submitting.value = true
  try {
    await updateOfficeMemberProfile(props.tenantId, emp.backendUserId, {
      job_title: profileForm.jobTitle.trim(),
      job_category: profileForm.jobCategory,
      seat_index: Math.max(0, Math.min(240, Math.round(Number(profileForm.seatIndex) || 0))),
      target_tenant_id: emp.backendDeptTenantId || undefined,
    })
    MessagePlugin.success(mc.value.savedProfileToast)
    emit('refresh-backend')
    emit('close')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.saveProfileFailed)
  } finally {
    submitting.value = false
  }
}

async function submitSelfAvatar() {
  if (submitting.value) return
  submitting.value = true
  try {
    await updateMyOfficeAvatar(selfAvatarVariant.value)
    MessagePlugin.success(mc.value.updatedAvatarToast)
    emit('refresh-backend')
    emit('close')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.updateAvatarFailed)
  } finally {
    submitting.value = false
  }
}

async function loadAISeatsForSelectedDept() {
  if (!aiDeptTenantId.value || !props.tenantId) return
  loadingAI.value = true
  try {
    const resp = await getOfficeAISeats(
      props.tenantId,
      props.companyAdmin ? aiDeptTenantId.value : undefined,
    )
    const data = resp?.data || (resp as unknown as OfficeAISeatConfig)
    rawAISeats.value = data || { agents: [], automations: [] }
    selectedAgentIds.value = eligibleAI.value.agents
      .filter((a) => a.office_seat_enabled)
      .map((a) => a.id)
    selectedAutomationIds.value = eligibleAI.value.automations
      .filter((au) => au.office_seat_enabled)
      .map((au) => au.id)
  } catch (err: any) {
    rawAISeats.value = { agents: [], automations: [] }
    MessagePlugin.error(err?.message || mc.value.loadAISeatsFailed)
  } finally {
    loadingAI.value = false
  }
}

async function createAndDeploySharedAgent() {
  const name = quickAgent.name.trim()
  if (!name || !aiDeptTenantId.value || creatingSharedAgent.value) return
  creatingSharedAgent.value = true
  try {
    const sel = aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value)
    const resp = await updateOfficeAISeats(
      props.tenantId,
      props.companyAdmin ? aiDeptTenantId.value : undefined,
      {
        agent_ids: sel.agent_ids,
        automation_ids: sel.automation_ids,
        create_agent: {
          name,
          description: quickAgent.description.trim() || fmtOfficeWorkspace(mc.value.defaultSharedAgentDesc, { name }),
        },
      },
    )
    const data = resp?.data || (resp as unknown as OfficeAISeatConfig)
    rawAISeats.value = data || { agents: [], automations: [] }
    selectedAgentIds.value = eligibleAI.value.agents
      .filter((a) => a.office_seat_enabled)
      .map((a) => a.id)
    selectedAutomationIds.value = eligibleAI.value.automations
      .filter((au) => au.office_seat_enabled)
      .map((au) => au.id)
    quickAgent.name = ''
    quickAgent.description = ''
    MessagePlugin.success(fmtOfficeWorkspace(mc.value.createdSharedAgentToast, { name }))
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.createSharedAgentFailed)
  } finally {
    creatingSharedAgent.value = false
  }
}

async function submitAISeats() {
  if (!aiDeptTenantId.value || submitting.value) return
  submitting.value = true
  try {
    const sel = aiSeatSelection(selectedAgentIds.value, selectedAutomationIds.value)
    await updateOfficeAISeats(
      props.tenantId,
      props.companyAdmin ? aiDeptTenantId.value : undefined,
      {
        agent_ids: sel.agent_ids,
        automation_ids: sel.automation_ids,
      },
    )
    MessagePlugin.success(mc.value.savedAISeatsToast)
    emit('refresh-backend')
    emit('close')
  } catch (err: any) {
    MessagePlugin.error(err?.message || mc.value.saveAISeatsFailed)
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.office-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  background: rgba(15, 23, 42, 0.36);
  backdrop-filter: blur(6px);
  -webkit-backdrop-filter: blur(6px);
}

.office-modal-card {
  width: 100%;
  max-width: 440px;
  max-height: calc(100vh - 48px);
  padding: 24px;
  border-radius: var(--app-radius-xl);
  border: 2px solid #fff9f0;
  background: linear-gradient(180deg, #fffefb 0%, #f2e4d0 100%);
  backdrop-filter: blur(24px) saturate(1.4);
  -webkit-backdrop-filter: blur(24px) saturate(1.4);
  box-shadow:
    inset 0 3px 2px rgba(255, 255, 255, 0.98),
    inset 0 -4px 8px rgba(164, 126, 86, 0.24),
    0 6px 0 #c5ab8a,
    0 26px 56px rgba(48, 28, 10, 0.34);
  display: flex;
  flex-direction: column;
  gap: 16px;
  overflow-y: auto;
}

.office-modal-card.is-wide {
  max-width: 504px;
}

.office-modal-card.is-avatar-picker {
  max-width: 780px;
  width: min(780px, 92vw);
}

.office-modal-card.is-confirm {
  max-width: 392px;
}

.office-modal__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.office-modal__title {
  margin: 0;
  font-size: var(--app-text-xl);
  font-weight: 700;
  color: #1e293b;
}

.office-modal__title.is-danger {
  color: #dc2626;
}

.office-modal__desc,
.office-modal__hint {
  margin: 0;
  font-size: var(--app-text-xs);
  line-height: 1.6;
  color: #475569;
}

.office-modal__body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.office-mode-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 16px;
  border-radius: var(--app-radius-lg);
  background: rgba(241, 245, 249, 0.8);
}

.office-field-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}

.office-field {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-field__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.office-field__label {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #475569;
  text-align: left;
}

.office-field__status-preview {
  font-size: var(--app-text-xs);
  font-weight: 700;
  color: #0284c7;
  font-variant-numeric: tabular-nums;
}

.office-field__input,
.office-field__select {
  box-sizing: border-box;
  width: 100%;
  height: 40px;
  margin: 0;
  padding: 0 16px;
  border-radius: var(--app-radius-lg);
  border: 1.5px solid #d6c0a4;
  background-color: #fbf6ee;
  box-shadow:
    inset 0 2px 4px rgba(92, 60, 28, 0.12),
    0 1.5px 0 rgba(255, 255, 255, 0.92);
  color: #1e293b;
  font-family: inherit;
  font-size: var(--app-text-sm);
  line-height: 37px;
  vertical-align: middle;
  outline: none;
  transition: border-color var(--app-motion-fast) ease;
}

.office-field__select {
  padding-right: 12px;
  cursor: pointer;
}

.office-field__input.is-num {
  text-align: left;
  font-variant-numeric: tabular-nums;
}

.office-field__input:focus,
.office-field__select:focus {
  border-color: #3b82f6;
}

.office-field__capacity-note {
  margin: 0;
  padding: 8px 12px;
  border-radius: var(--app-radius-md);
  font-size: var(--app-text-xs);
  line-height: 1.5;
  color: #7c4a1d;
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(217, 119, 6, 0.26);
}

.office-swatch-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.office-swatch-dot {
  width: 32px;
  height: 32px;
  border-radius: var(--app-radius-pill);
  border: 2px solid rgba(255, 255, 255, 0.95);
  box-shadow: 0 2px 6px rgba(15, 23, 42, 0.14);
  cursor: pointer;
  transition: transform var(--app-motion-instant) ease;
}

.office-swatch-dot.is-selected {
  outline: 2px solid #3b82f6;
  transform: scale(1.12);
}

.office-status-icons {
  display: flex;
  align-items: center;
  gap: 8px;
}

.office-ai-sec {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.office-ai-quick-create {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(56, 189, 248, 0.36);
  background: rgba(240, 249, 255, 0.65);
}

.office-ai-quick-row {
  display: grid;
  grid-template-columns: 1fr 1fr auto;
  gap: 8px;
  align-items: center;
}

.office-ai-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 176px;
  overflow-y: auto;
}

.office-ai-option {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(56, 189, 248, 0.32);
  background: rgba(240, 249, 255, 0.72);
  cursor: pointer;
}

.office-ai-option__badge {
  font-size: var(--app-text-base);
}

.office-ai-option__info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.office-ai-option__info strong {
  font-size: var(--app-text-sm);
  color: #0f172a;
}

.office-ai-option__info span {
  font-size: var(--app-text-2xs);
  color: #64748b;
}

.office-ai-empty {
  padding: 16px;
  border-radius: var(--app-radius-lg);
  background: rgba(241, 245, 249, 0.75);
  font-size: var(--app-text-xs);
  color: #64748b;
  line-height: 1.5;
}

.office-cred-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  border-radius: var(--app-radius-lg);
  background: rgba(240, 253, 244, 0.85);
  border: 1px solid rgba(16, 185, 129, 0.35);
}

.office-cred-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--app-text-sm);
  color: #1e293b;
}

.office-cred-code {
  padding: 4px 8px;
  border-radius: var(--app-radius-sm);
  background: #ffffff;
  font-family: var(--app-font-family-mono);
  font-size: var(--app-text-sm);
  font-weight: 700;
  color: #047857;
}

.office-sublist-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  border-radius: var(--app-radius-lg);
  border: 1px solid rgba(148, 163, 184, 0.32);
  background: rgba(248, 250, 252, 0.85);
}

.office-sublist-box.is-join {
  border-color: rgba(59, 130, 246, 0.34);
  background: rgba(239, 246, 255, 0.72);
}

.office-sublist {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 152px;
  overflow-y: auto;
}

.office-sublist__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  border-radius: var(--app-radius-md);
  background: rgba(255, 255, 255, 0.92);
  border: 1px solid rgba(148, 163, 184, 0.24);
}

.office-sublist__info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.office-sublist__info strong {
  font-size: var(--app-text-xs);
  color: #0f172a;
}

.office-sublist__info span {
  font-size: var(--app-text-2xs);
  color: #64748b;
}

.office-modal__foot {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding-top: 8px;
}

.office-cap-presets {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 4px;
}

.office-cap-pill {
  padding: 4px 10px;
  border-radius: var(--app-radius-pill);
  border: 1px solid rgba(148, 163, 184, 0.35);
  background: rgba(255, 255, 255, 0.86);
  color: #475569;
  font-family: inherit;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  cursor: pointer;
}

.office-cap-pill.is-active {
  border-color: #2f5d62;
  background: #2f5d62;
  color: #ffffff;
}

.office-style-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.office-style-card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  padding: 8px 12px;
  border-radius: var(--app-radius-md);
  border: 1px solid rgba(148, 163, 184, 0.32);
  background: rgba(255, 255, 255, 0.85);
  text-align: left;
  font-family: inherit;
  cursor: pointer;
}

.office-style-card.is-selected {
  border-color: #2f5d62;
  background: rgba(232, 244, 242, 0.92);
  box-shadow: inset 0 0 0 1px #2f5d62;
}

.office-style-card__top {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.office-style-card__swatches {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.office-style-card__swatches i {
  display: inline-block;
  width: 14px;
  height: 14px;
  border-radius: var(--app-radius-xs);
  border: 1px solid rgba(15, 23, 42, 0.16);
}

.office-style-card__badge {
  font-style: normal;
  padding: 1px 6px;
  border-radius: var(--app-radius-xs);
  border: 1px solid transparent;
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 600;
  line-height: 1.4;
}

.office-style-card strong {
  font-size: var(--app-text-xs);
  color: #0f172a;
}

.office-style-card span {
  font-size: var(--app-text-2xs);
  color: #64748b;
  line-height: 1.35;
}

.office-avatar-layout {
  display: flex;
  align-items: flex-start;
  gap: 16px;
}

.office-avatar-layout__catalog {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.office-avatar-layout__stage {
  flex: 0 0 256px;
  width: 256px;
  position: sticky;
  top: 0;
}

.office-avatar-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  max-height: 204px;
  overflow-y: auto;
  padding-right: 4px;
}

.office-avatar-grid.is-tall {
  max-height: 344px;
}

.office-avatar-card {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 9px;
  border-radius: var(--app-radius-md);
  border: 1px solid rgba(148, 163, 184, 0.28);
  background: rgba(255, 255, 255, 0.88);
  text-align: left;
  font-family: inherit;
  cursor: pointer;
  transition:
    border-color var(--app-motion-fast) ease,
    background-color var(--app-motion-fast) ease,
    box-shadow var(--app-motion-fast) ease;
}

.office-avatar-card:hover,
.office-avatar-card.is-previewing {
  border-color: rgba(47, 93, 98, 0.52);
  background: rgba(255, 253, 248, 0.98);
}

.office-avatar-card.is-selected {
  border-color: #2f5d62;
  background: rgba(232, 244, 242, 0.94);
  box-shadow: inset 0 0 0 1px #2f5d62;
}

.office-avatar-card__thumb {
  flex: 0 0 auto;
  width: 44px;
  height: 44px;
  border-radius: var(--app-radius-sm);
  border: 1px solid rgba(180, 148, 112, 0.24);
  background: radial-gradient(circle at 50% 45%, rgba(255, 255, 255, 0.95) 0%, rgba(242, 232, 218, 0.86) 100%);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
}

.office-avatar-card__thumb img {
  width: 100%;
  height: 100%;
  object-fit: contain;
  display: block;
}

.office-avatar-card__dot {
  flex: 0 0 auto;
  padding: 4px 8px;
  border-radius: var(--app-radius-sm);
  color: #ffffff;
  font-size: var(--app-text-2xs);
  font-weight: 700;
}

.office-avatar-card__info {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.office-avatar-card__info strong {
  font-size: var(--app-text-xs);
  color: #0f172a;
}

.office-avatar-card__info span {
  font-size: var(--app-text-2xs);
  color: #64748b;
}

@media (max-width: 720px) {
  .office-avatar-layout {
    flex-direction: column-reverse;
  }

  .office-avatar-layout__stage {
    flex: 0 0 auto;
    width: 100%;
    position: static;
  }

  .office-avatar-grid.is-tall {
    max-height: 240px;
  }
}
</style>
