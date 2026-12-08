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
        :aria-label="mode === 'dept-create' ? '新增部门空间' : '编辑部门信息'"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">
            {{ mode === 'dept-create' ? '新增真实部门空间' : '编辑部门空间信息' }}
          </h3>
          <OfficeIconButton icon="close" label="关闭弹窗" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>

        <div class="office-modal__body">
          <label class="office-field">
            <span class="office-field__label">部门名称</span>
            <input
              v-model="deptForm.name"
              type="text"
              class="office-field__input"
              maxlength="40"
              placeholder="例如：AI 研发中心 / 产品设计部"
              @keydown.enter.prevent="submitDept"
            />
          </label>

          <div class="office-field">
            <span class="office-field__label">房间马卡龙配色</span>
            <div class="office-swatch-row">
              <button
                v-for="hex in MACARON_DEPT_COLORS"
                :key="hex"
                type="button"
                class="office-swatch-dot"
                :class="{ 'is-selected': deptForm.color.toUpperCase() === hex.toUpperCase() }"
                :style="{ backgroundColor: hex }"
                :aria-label="`选择颜色 ${hex}`"
                @click="deptForm.color = hex"
              ></button>
            </div>
          </div>

          <div class="office-field-grid">
            <label class="office-field">
              <span class="office-field__label">空间人数上限（支持 12 / 24 / 48 席动态扩房）</span>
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
                  {{ capOpt }}席
                </button>
              </div>
            </label>

            <label class="office-field">
              <span class="office-field__label">所在楼层</span>
              <select v-model.number="deptForm.floorNo" class="office-field__select">
                <option v-if="mode === 'dept-create'" :value="0">自动顺延楼层（每层 6 间）</option>
                <option v-for="fl in selectableFloorOptions" :key="fl" :value="fl">{{ fl }}F 楼层</option>
              </select>
            </label>
          </div>

          <p v-if="deptEditOverCapHint" class="office-field__capacity-note">
            {{ deptEditOverCapHint }}
          </p>

          <div class="office-field">
            <span class="office-field__label">建筑空间原型（8 套差异化 Blender 主景置景）</span>
            <div class="office-style-grid" role="radiogroup" aria-label="建筑空间原型">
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
                    <i :style="{ backgroundColor: st.previewFloorHex }" title="地面主色" />
                    <i :style="{ backgroundColor: st.previewWallHex }" title="立面墙色" />
                    <i :style="{ backgroundColor: st.previewAccentHex }" title="点缀灯色" />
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
            <span class="office-field__label">职能简介</span>
            <input
              v-model="deptForm.description"
              type="text"
              class="office-field__input"
              maxlength="80"
              placeholder="简述该部门的核心职责与协作方向"
              @keydown.enter.prevent="submitDept"
            />
          </label>

          <div v-if="mode === 'dept-create' && companyAdmin && archivedDepts.length" class="office-sublist-box">
            <div class="office-field__row">
              <span class="office-field__label">已封存部门空间（可一键恢复启用）</span>
              <span class="office-field__status-preview">{{ archivedDepts.length }} 间</span>
            </div>
            <div class="office-sublist">
              <div v-for="ad in archivedDepts" :key="ad.id" class="office-sublist__row">
                <div class="office-sublist__info">
                  <strong>{{ ad.name }}</strong>
                  <span>原成员 {{ ad.member_count }} 人 · 已封存冻结</span>
                </div>
                <OfficeIconButton
                  icon="restore"
                  :label="`恢复启用部门「${ad.name}」`"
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
          <OfficeIconButton icon="close" label="取消" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            :label="mode === 'dept-create' ? '确认创建部门' : '保存部门修改'"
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
        aria-label="添加真实员工账号"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">
            {{ createdCredentials ? '账号已创建并入驻部门' : '添加真实员工账号入驻部门' }}
          </h3>
          <OfficeIconButton
            icon="close"
            label="关闭弹窗"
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
              请复制并妥善交予员工本人首次登录使用（关闭后不再明文展示初始密码）：
            </p>
            <div class="office-cred-row">
              <span>姓名</span>
              <strong>{{ createdCredentials.username }}</strong>
            </div>
            <div class="office-cred-row">
              <span>登录邮箱</span>
              <strong>{{ createdCredentials.email }}</strong>
            </div>
            <div v-if="createdCredentials.password" class="office-cred-row">
              <span>初始密码</span>
              <code class="office-cred-code">{{ createdCredentials.password }}</code>
            </div>
          </div>
          <footer class="office-modal__foot">
            <OfficeIconButton
              v-if="createdCredentials.password"
              icon="copy"
              label="复制登录账号与初始密码"
              @click="copyCredentials"
            />
            <OfficeIconButton
              icon="check"
              label="我已保存，完成关闭"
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
                <span class="office-field__label">待审批入部申请</span>
                <span class="office-field__status-preview">{{ pendingJoinRequests.length }} 条待办</span>
              </div>
              <div class="office-sublist">
                <div v-for="jr in pendingJoinRequests" :key="jr.id" class="office-sublist__row">
                  <div class="office-sublist__info">
                    <strong>{{ jr.username && jr.email ? `${jr.username}（${jr.email}）` : (jr.username || jr.email || jr.user_id) }} → {{ deptNameById(jr.dept_tenant_id) }}</strong>
                    <span>{{ jr.reason || '申请加入部门协同办公' }}</span>
                  </div>
                  <div class="office-status-icons">
                    <OfficeIconButton
                      icon="check"
                      label="批准入驻并自动创建部门个人库"
                      size="sm"
                      variant="primary"
                      :disabled="reviewingRequestId === jr.id"
                      @click="handleJoinReview(jr, 'approve')"
                    />
                    <OfficeIconButton
                      icon="close"
                      label="驳回该入驻申请"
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
              <span class="office-field__label">入驻方式：{{ humanAddMode === 'create' ? '新建系统账号并入驻' : '邀请已有注册账号' }}</span>
              <div class="office-status-icons">
                <OfficeIconButton
                  icon="user-plus"
                  label="直接新建系统员工账号并入驻部门"
                  size="sm"
                  :variant="humanAddMode === 'create' ? 'primary' : 'default'"
                  @click="humanAddMode = 'create'"
                />
                <OfficeIconButton
                  icon="directive"
                  label="按邮箱拉入已注册系统账号"
                  size="sm"
                  :variant="humanAddMode === 'invite' ? 'primary' : 'default'"
                  @click="humanAddMode = 'invite'"
                />
              </div>
            </div>

            <label class="office-field">
              <span class="office-field__label">入驻目标部门</span>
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
                  {{ d.name }}（真人 {{ d.humanCount }} / 上限 {{ d.capacity }}）
                </option>
              </select>
            </label>

            <p v-if="humanAddTargetOverCapHint" class="office-field__capacity-note">
              {{ humanAddTargetOverCapHint }}
            </p>

            <label v-if="humanAddMode === 'create' && canCreateSystemUser" class="office-field">
              <span class="office-field__label">员工真实姓名（账号用户名）</span>
              <input
                v-model="humanForm.username"
                type="text"
                class="office-field__input"
                maxlength="32"
                placeholder="例如：周子墨"
              />
            </label>

            <label class="office-field">
              <span class="office-field__label">企业登录邮箱</span>
              <input
                v-model="humanForm.email"
                type="email"
                class="office-field__input"
                maxlength="80"
                placeholder="例如：zhouzimo@fengfan.local"
              />
            </label>

            <label v-if="humanAddMode === 'create' && canCreateSystemUser" class="office-field">
              <span class="office-field__label">初始登录密码（留空则由系统自动生成安全密码）</span>
              <input
                v-model="humanForm.password"
                type="password"
                autocomplete="new-password"
                class="office-field__input"
                placeholder="留空自动生成一次性初始密码，或输入至少 8 位密码"
              />
            </label>

            <div class="office-field-grid">
              <label class="office-field">
                <span class="office-field__label">部门角色权限</span>
                <select v-model="humanForm.role" class="office-field__select">
                  <option value="contributor">部门成员（可协作/起草）</option>
                  <option value="viewer">只读成员</option>
                  <option v-if="companyAdmin" value="admin">部门管理员</option>
                </select>
              </label>

              <label class="office-field">
                <span class="office-field__label">岗位头衔</span>
                <input
                  v-model="humanForm.jobTitle"
                  type="text"
                  class="office-field__input"
                  maxlength="40"
                  placeholder="如：高级研发工程师"
                />
              </label>
            </div>
          </div>

          <footer class="office-modal__foot">
            <OfficeIconButton icon="close" label="取消" shortcut="Esc" :disabled="submitting" @click="closeHumanModal" />
            <OfficeIconButton
              icon="check"
              :label="humanAddMode === 'create' ? '创建真实账号并入驻部门' : '确认拉入该部门'"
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
        aria-label="编辑员工岗位档案"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">编辑岗位与工位档案 · {{ editingEmp.name }}</h3>
          <OfficeIconButton icon="close" label="关闭弹窗" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>

        <div class="office-modal__body">
          <div v-if="companyAdmin && canToggleEditingEmpManager" class="office-mode-bar">
            <span class="office-field__label">
              组织权限：{{ isEditingEmpManager ? '本部门管理员' : '普通部门成员' }}
            </span>
            <OfficeIconButton
              icon="shield"
              size="sm"
              :variant="isEditingEmpManager ? 'active' : 'primary'"
              :disabled="togglingManager"
              :label="
                isEditingEmpManager
                  ? '取消该员工的部门管理员权限（降为普通成员）'
                  : '任命该员工为本部门管理员（立即生效）'
              "
              @click="toggleEditingEmpManager"
            />
          </div>

          <label class="office-field">
            <span class="office-field__label">岗位头衔</span>
            <input
              v-model="profileForm.jobTitle"
              type="text"
              class="office-field__input"
              maxlength="64"
              placeholder="例如：架构师 / 产品负责人"
              @keydown.enter.prevent="submitHumanProfile"
            />
          </label>

          <label class="office-field">
            <span class="office-field__label">职业分类（联动 3D 工位专属职业道具）</span>
            <select v-model="profileForm.jobCategory" class="office-field__select">
              <option v-for="opt in JOB_CATEGORY_LIST" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
          </label>

          <label class="office-field">
            <span class="office-field__label">固定工位序号（0 为自动分配空位）</span>
            <input
              v-model.number="profileForm.seatIndex"
              type="number"
              min="0"
              max="240"
              class="office-field__input is-num"
            />
          </label>

          <p class="office-modal__hint">
            个人 3D 角色形象仅限员工本人自助更换；为便于每位成员在园区中快速识别自己，视角中其他真人同事统一展示和谐 Q 版办公形象。
          </p>
        </div>

        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" label="取消" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            label="保存岗位与工位设置"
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
        aria-label="派驻部门共享 AI 数字员工"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">派驻部门共享 AI 数字员工</h3>
          <div class="office-status-icons">
            <OfficeIconButton
              icon="sparkles"
              label="前往智能体中心创建或共享智能体"
              size="sm"
              @click="emit('go-agents')"
            />
            <OfficeIconButton icon="close" label="关闭弹窗" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
          </div>
        </header>

        <div class="office-modal__body">
          <p class="office-modal__hint">
            仅展示空间内<strong>共享可见</strong>的智能体与已启用的流程自动化（私人智能体物理隔离不入驻），每部门最多派驻 {{ OFFICE_AI_SEAT_LIMIT }} 名 AI 数字员工。
          </p>

          <label v-if="companyAdmin" class="office-field">
            <span class="office-field__label">选择派驻部门</span>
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
                {{ d.name }}（当前已派驻 {{ d.aiCount }} 名 AI）
              </option>
            </select>
          </label>

          <!-- 快速在当前部门创建真实组织共享智能体并自动勾选派驻 -->
          <div class="office-ai-quick-create">
            <span class="office-field__label">新建本部门共享智能体并直接派驻</span>
            <div class="office-ai-quick-row">
              <input
                v-model="quickAgent.name"
                type="text"
                class="office-field__input"
                maxlength="40"
                placeholder="智能体名称，如：研发代码助手 / 公文智撰官"
              />
              <input
                v-model="quickAgent.description"
                type="text"
                class="office-field__input"
                maxlength="80"
                placeholder="职责描述（选填）"
                @keydown.enter.prevent="createAndDeploySharedAgent"
              />
              <OfficeIconButton
                icon="plus"
                label="创建真实共享智能体并上架工位"
                variant="primary"
                :disabled="creatingSharedAgent || !quickAgent.name.trim() || !aiDeptTenantId"
                @click="createAndDeploySharedAgent"
              />
            </div>
          </div>

          <div class="office-ai-sec">
            <div class="office-field__row">
              <span class="office-field__label">共享智能体数字员工</span>
              <span class="office-field__status-preview">
                已选 {{ selectedAgentIds.length + selectedAutomationIds.length }} / {{ OFFICE_AI_SEAT_LIMIT }}
              </span>
            </div>
            <div v-if="loadingAI" class="office-ai-empty">正在读取该部门可用 AI 数字员工…</div>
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
                  <span>共享智能体 · 入驻后全部门成员可点名协同与确认派单</span>
                </div>
              </label>
            </div>
            <div v-else class="office-ai-empty">
              该部门暂无共享智能体（可在上方直接新建并派驻，或前往「智能体」将可见范围设为组织共享）。
            </div>
          </div>

          <div class="office-ai-sec">
            <span class="office-field__label">流程自动化数字员工</span>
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
                <span class="office-ai-option__badge">自动</span>
                <div class="office-ai-option__info">
                  <strong>{{ au.name }}</strong>
                  <span>流程自动化 · 定时或触发执行时在 3D 房间亮起运行态</span>
                </div>
              </label>
            </div>
            <div v-else-if="!loadingAI" class="office-ai-empty">
              该部门暂无已启用的共享流程自动化任务。
            </div>
          </div>
        </div>

        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" label="取消" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            label="保存 AI 数字员工派驻配置"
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
        aria-label="操作确认"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title is-danger">{{ confirmTitle }}</h3>
          <OfficeIconButton icon="close" label="取消关闭" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>
        <p class="office-modal__desc">{{ confirmMessage }}</p>
        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" label="取消保留" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="trash"
            label="确认执行移除"
            variant="danger"
            :disabled="submitting"
            @click="emit('confirm-delete')"
          />
        </footer>
      </div>

      <!-- ==================== 6. 本人自助更换 3D 员工手办 / 萌宠形象弹窗 ==================== -->
      <div
        v-else-if="mode === 'avatar-self'"
        class="office-modal-card is-wide"
        role="dialog"
        aria-modal="true"
        aria-label="更换我的 3D 数字形象"
      >
        <header class="office-modal__head">
          <h3 class="office-modal__title">更换我的 3D 角色形象（Blender 精雕手办库）</h3>
          <OfficeIconButton icon="close" label="关闭弹窗" shortcut="Esc" size="sm" variant="ghost" @click="emit('close')" />
        </header>
        <div class="office-modal__body">
          <p class="office-modal__hint">
            个人 3D 形象仅限本人更换（可选 <strong>10 款设计师手办真人模型</strong> 或 <strong>9 款治愈萌宠模型</strong>）；为方便在园区中快速锁定自己，你的专属形象仅在本人视角呈现并配「我」字金环标识，其他真人同事统一展示和谐 Q 版中性形象。
          </p>
          <div class="office-cap-presets">
            <button
              type="button"
              class="office-cap-pill"
              :class="{ 'is-active': avatarFilter === 'all' }"
              @click="avatarFilter = 'all'"
            >
              全部（19 款）
            </button>
            <button
              type="button"
              class="office-cap-pill"
              :class="{ 'is-active': avatarFilter === 'human' }"
              @click="avatarFilter = 'human'"
            >
              真人设计师手办（10 款）
            </button>
            <button
              type="button"
              class="office-cap-pill"
              :class="{ 'is-active': avatarFilter === 'pet' }"
              @click="avatarFilter = 'pet'"
            >
              治愈萌宠（9 款）
            </button>
            <button
              type="button"
              class="office-cap-pill"
              :class="{ 'is-active': selfAvatarVariant === '' }"
              @click="selfAvatarVariant = ''"
            >
              跟随全局自动分配
            </button>
          </div>
          <div class="office-avatar-grid is-tall">
            <button
              v-for="av in filteredAvatarOptions"
              :key="av.id"
              type="button"
              class="office-avatar-card"
              :class="{ 'is-selected': selfAvatarVariant === av.id }"
              @click="selfAvatarVariant = av.id"
            >
              <span class="office-avatar-card__dot" :style="{ backgroundColor: av.accent }">{{ av.badge }}</span>
              <div class="office-avatar-card__info">
                <strong>{{ av.label }}</strong>
                <span>{{ av.subtitle }}</span>
              </div>
            </button>
          </div>
        </div>
        <footer class="office-modal__foot">
          <OfficeIconButton icon="close" label="取消" shortcut="Esc" :disabled="submitting" @click="emit('close')" />
          <OfficeIconButton
            icon="check"
            label="保存我的 3D 形象"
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
import { computed, reactive, ref, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'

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
  CAMPUS_ZONE_STYLE_OPTIONS,
  OFFICE_AVATAR_CATALOG,
  resolveCampusZoneStyle,
} from './officeCampusModel'
import { aiSeatSelection, eligibleSeatEntities } from './officeConfigForm'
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

const JOB_CATEGORY_LIST: ReadonlyArray<{ value: OfficeJobCategory; label: string }> = [
  { value: 'engineering', label: '研发工程 · 代码终端' },
  { value: 'product', label: '产品规划 · 原型画板' },
  { value: 'design', label: '创意设计 · 数位屏色卡' },
  { value: 'ops', label: '运营增长 · 监控看板' },
  { value: 'sales', label: '市场销售 · 客户礼盒' },
  { value: 'finance_hr', label: '财务人事 · 印章档案' },
  { value: 'executive', label: '经营管理 · 领航奖杯' },
  { value: 'general', label: '综合职能 · 治愈绿植' },
]

const ZONE_STYLE_LIST = CAMPUS_ZONE_STYLE_OPTIONS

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
  const aiSuffix = props.editingDept.aiCount > 0 ? `与 ${props.editingDept.aiCount} 名 AI ` : ''
  return `当前已有 ${props.editingDept.humanCount} 名真人${aiSuffix}在编：调低上限不会移除现有成员，3D 房间会自动保留 ${keptDesks} 个实体工位并标记「超编运行」。`
})

const humanAddTargetOverCapHint = computed(() => {
  if (props.mode !== 'human-add') return ''
  const targetDept = selectableHumanDepts.value.find((d) => d.backendTenantId === humanForm.deptTenantId)
  if (!targetDept) return ''
  if (targetDept.memberCount < targetDept.capacity && targetDept.humanCount < targetDept.capacity) {
    return ''
  }
  return `该部门当前编制已满（真人 ${targetDept.humanCount} / 上限 ${targetDept.capacity}），继续入驻将自动扩容 3D 实体工位并标记「超编运行」。`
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
const filteredAvatarOptions = computed(() =>
  avatarFilter.value === 'all'
    ? OFFICE_AVATAR_CATALOG
    : OFFICE_AVATAR_CATALOG.filter((item) => item.kind === avatarFilter.value),
)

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
  return fromAll?.name || `部门 #${deptTenantId}`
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
    MessagePlugin.success(`已恢复启用部门「${dept.name}」，3D 房间已重新显现`)
    await loadArchivedDepartments()
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '恢复部门失败')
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
        ? `已批准「${jr.username || jr.email || jr.user_id}」入驻部门`
        : '已驳回该入驻申请',
    )
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '审批入驻申请失败')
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
      MessagePlugin.success(`已将「${emp.name}」调整为普通部门成员`)
    } else {
      await setDepartmentManager(emp.backendDeptTenantId, emp.backendUserId)
      isEditingEmpManager.value = true
      MessagePlugin.success(`已任命「${emp.name}」为本部门管理员`)
    }
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '调整部门管理员权限失败')
  } finally {
    togglingManager.value = false
  }
}

watch(
  () => props.mode,
  (m) => {
    submitting.value = false
    createdCredentials.value = null
    if (m === 'dept-create') {
      deptForm.name = ''
      deptForm.color =
        MACARON_DEPT_COLORS[props.departments.length % MACARON_DEPT_COLORS.length]!
      deptForm.capacity = 8
      deptForm.floorNo = 0
      deptForm.zoneStyle =
        ZONE_STYLE_LIST[props.departments.length % ZONE_STYLE_LIST.length]?.value || 'tech_lab'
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
      profileForm.jobTitle = props.editingEmp.role === '部门成员' ? '' : props.editingEmp.role
      profileForm.jobCategory = (props.editingEmp.jobCategory as OfficeJobCategory) || 'general'
      profileForm.seatIndex = props.editingEmp.seatIndex ?? 0
      void loadEditingEmpManagerFlag()
    } else if (m === 'avatar-self') {
      selfAvatarVariant.value = props.currentSelfAvatar || ''
      avatarFilter.value = 'all'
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
      MessagePlugin.success('真实员工账号已创建并入驻部门')
    } else {
      MessagePlugin.success('真实成员已入驻目标部门')
      emit('close')
    }
  } catch (err: any) {
    MessagePlugin.error(err?.message || '添加成员失败，请检查邮箱格式或权限')
  } finally {
    submitting.value = false
  }
}

async function copyCredentials() {
  if (!createdCredentials.value) return
  const text = [
    `姓名：${createdCredentials.value.username}`,
    `登录邮箱：${createdCredentials.value.email}`,
    createdCredentials.value.password ? `初始密码：${createdCredentials.value.password}` : '',
  ]
    .filter(Boolean)
    .join('\n')
  try {
    await navigator.clipboard.writeText(text)
    MessagePlugin.success('已复制员工登录凭证')
  } catch {
    MessagePlugin.warning('请手动选中复制凭证')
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
    MessagePlugin.success('员工岗位与工位设置已保存')
    emit('refresh-backend')
    emit('close')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '保存员工岗位档案失败')
  } finally {
    submitting.value = false
  }
}

async function submitSelfAvatar() {
  if (submitting.value) return
  submitting.value = true
  try {
    await updateMyOfficeAvatar(selfAvatarVariant.value)
    MessagePlugin.success('你的 3D 角色形象已更新并同步至办公室')
    emit('refresh-backend')
    emit('close')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '更新 3D 形象失败')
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
    MessagePlugin.error(err?.message || '读取部门 AI 席位失败')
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
          description: quickAgent.description.trim() || `${name}（部门共享 AI 数字员工）`,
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
    MessagePlugin.success(`共享智能体「${name}」已创建并派驻入驻 3D 办公室`)
    emit('refresh-backend')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '创建共享智能体失败')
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
    MessagePlugin.success('AI 数字员工派驻席位已实时同步至 3D 办公室')
    emit('refresh-backend')
    emit('close')
  } catch (err: any) {
    MessagePlugin.error(err?.message || '保存 AI 数字员工派驻失败')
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

.office-avatar-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  max-height: 204px;
  overflow-y: auto;
  padding-right: 4px;
}

.office-avatar-grid.is-tall {
  max-height: 320px;
}

.office-avatar-card {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border-radius: var(--app-radius-md);
  border: 1px solid rgba(148, 163, 184, 0.28);
  background: rgba(255, 255, 255, 0.88);
  text-align: left;
  font-family: inherit;
  cursor: pointer;
}

.office-avatar-card.is-selected {
  border-color: #2f5d62;
  background: rgba(232, 244, 242, 0.94);
  box-shadow: inset 0 0 0 1px #2f5d62;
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
</style>
