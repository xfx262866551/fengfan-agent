import { get, post, put, del, postChat, getDown, postUpload } from "../../utils/request";

/**
 * 落库的会话类型：空串=普通会话，assistant=助手会话。
 * 注意与 `SessionKindFilter` 区分——`'all'` 只能用于**列表筛选**，
 * 后端创建接口会拒绝它（`IsValidSessionKind` 不含 all）。
 */
export type SessionKind = '' | 'assistant';

/**
 * 列表筛选口径（任务191/A102 P1-A）。
 *
 * `'all'` = 当前用户自己的普通会话 + 助手会话，一条时间线。
 * 办公室底部对话栏、右侧助手历史、个人控制台必须**统一**用它：
 * 否则助手新建的 kind='assistant' 会话会被不带 kind 的列表（等价于
 * kind=''）整批过滤掉，表现为"新建后凭空消失"。
 */
export type SessionKindFilter = SessionKind | 'all';

export interface SessionSummary {
  id: string;
  kind: SessionKind;
  title: string;
  created_at: string;
  updated_at: string;
  /**
   * 任务191/A102：置顶状态。
   *
   * 后端 `SessionListItem` 嵌入 `Session`，已含 `is_pinned` / `pinned_at`
   * （迁移 `000039_session_user_id_and_pin` 早已建列），且列表接口注释明确
   * "Response items always include pin state"——**无需新增迁移或端点**。
   * 这里只补前端类型声明，避免被当成"没有这个字段"。
   */
  is_pinned?: boolean;
  pinned_at?: string | null;
  archived_at?: string | null;
}

export interface CreateSessionRequest {
  title?: string;
  description?: string;
  project_dir?: string;
  kind?: SessionKind;
}

export async function createSessions(data: CreateSessionRequest = {}) {
  return post("/api/v1/sessions", data);
}

export interface VoiceTranscription {
  text: string;
  duration?: number;
}

// Transcribes a dictated clip with the agent's ASR model. The agent must have
// audio upload enabled and an ASR model selected.
export async function transcribeVoice(
  audio: Blob,
  agentId: string,
  agentSourceTenantId?: string,
  locale?: string,
): Promise<{ success: boolean; data: VoiceTranscription }> {
  const form = new FormData();
  form.append("file", audio, "voice.wav");
  form.append("agent_id", agentId);
  if (agentSourceTenantId) form.append("agent_source_tenant_id", agentSourceTenantId);
  // The backend turns the UI locale into the ASR language hint (zh-CN -> zh).
  if (locale) form.append("locale", locale);
  // Upstream ASR services can take a while on long clips.
  return postUpload("/api/v1/sessions/transcriptions", form, undefined, { timeout: 120000 });
}

export interface SessionsListOptions {
  source?: string;
  kind?: SessionKindFilter;
  /** 任务191/A102：服务端关键词检索（标题/描述），避免把全量历史拉到前端再过滤。 */
  keyword?: string;
  archived?: 'false' | 'true' | 'all';
}

export async function getSessionsList(
  page: number,
  page_size: number,
  source?: string,
  kind?: SessionKindFilter,
  options: SessionsListOptions = {},
) {
  const params = new URLSearchParams({ page: String(page), page_size: String(page_size) });
  if (source) {
    params.set("source", source);
  }
  if (kind) params.set("kind", kind);
  const keyword = String(options.keyword ?? '').trim();
  if (keyword) params.set("keyword", keyword);
  if (options.archived) params.set("archived", options.archived);
  return get(`/api/v1/sessions?${params.toString()}`);
}

export async function archiveSession(sessionId: string) {
  return post(`/api/v1/sessions/${sessionId}/archive`, {});
}

export async function unarchiveSession(sessionId: string) {
  return post(`/api/v1/sessions/${sessionId}/unarchive`, {});
}

export async function pinSession(session_id: string) {
  return post(`/api/v1/sessions/${session_id}/pin`, {});
}

export async function unpinSession(session_id: string) {
  return del(`/api/v1/sessions/${session_id}/pin`);
}

export async function generateSessionsTitle(session_id: string, data: any) {
  return post(`/api/v1/sessions/${session_id}/generate_title`, data);
}

export async function updateSession(session_id: string, data: { title: string; description?: string }) {
  return put(`/api/v1/sessions/${session_id}`, data);
}

export async function forkSession(
  session_id: string,
  data: { message_id: string; title?: string },
) {
  return post(`/api/v1/sessions/${session_id}/fork`, data, { timeout: 180000 });
}

export async function rewindSession(
  session_id: string,
  data: { message_id: string },
) {
  return post(`/api/v1/sessions/${session_id}/rewind`, data, { timeout: 180000 });
}

export async function knowledgeChat(data: { session_id: string; query: string; }) {
  return postChat(`/api/v1/knowledge-chat/${data.session_id}`, { query: data.query, channel: "web" });
}

// Agent chat with streaming support
export async function agentChat(data: { 
  session_id: string; 
  query: string;
  knowledge_base_ids?: string[];
  agent_enabled: boolean;
}) {
  return postChat(`/api/v1/agent-chat/${data.session_id}`, { 
    query: data.query,
    knowledge_base_ids: data.knowledge_base_ids,
    agent_enabled: data.agent_enabled,
    channel: "web"
  });
}

export async function getMessageList(data: { session_id: string; limit: number, created_at: string }) {
  if (data.created_at) {
    return get(`/api/v1/messages/${data.session_id}/load?before_time=${encodeURIComponent(data.created_at)}&limit=${data.limit}`);
  } else {
    return get(`/api/v1/messages/${data.session_id}/load?limit=${data.limit}`);
  }
}

export async function delSession(session_id: string) {
  return del(`/api/v1/sessions/${session_id}`);
}

export async function batchDelSessions(ids: string[]) {
  return del(`/api/v1/sessions/batch`, { ids });
}

export async function deleteAllSessions() {
  return del(`/api/v1/sessions/batch`, { delete_all: true });
}

export async function getSession(session_id: string) {
  return get(`/api/v1/sessions/${session_id}`);
}

export async function stopSession(session_id: string, message_id: string) {
  return post(`/api/v1/sessions/${session_id}/stop`, { message_id });
}

export async function clearSessionMessages(session_id: string) {
  return del(`/api/v1/sessions/${session_id}/messages`);
}

// ---------------------------------------------------------------------------
// Skill artifacts (files generated by skill scripts during agent turns)
//
// The backend keeps the physical storage path private and indexes each file by
// its position (:index) in the owning assistant message. The list endpoints
// return metadata only — clients must go through downloadArtifact to fetch
// the actual bytes so ownership checks always run server-side.
// ---------------------------------------------------------------------------

export interface ArtifactMeta {
  index: number;
  /**
   * `resource://<handle>` — the artifact's stable identity, and the destination
   * the answer body references. Empty when the deployment runs without a
   * resource catalog, in which case the body references files by name.
   */
  handle?: string;
  file_name: string;
  file_type: string;
  file_size: number;
  source_path: string;
  mod_time: string;
  created_at: string;
  /**
   * Set when the user deleted the file. The entry stays in the list so the
   * artifacts after it keep their index — which is their download address —
   * so clients filter on this rather than on position.
   */
  deleted_at?: string;
}

// listMessageArtifacts returns the artifacts attached to a single assistant
// message. Used by the drawer opened from the message action toolbar.
export async function listMessageArtifacts(session_id: string, message_id: string) {
  return get(
    `/api/v1/sessions/${session_id}/messages/${message_id}/artifacts`,
  );
}

// listSessionArtifacts returns every artifact recorded against the whole
// session, in creation order. Powers "download everything generated in this
// chat" drawers.
export async function listSessionArtifacts(session_id: string) {
  return get(`/api/v1/sessions/${session_id}/artifacts`);
}

// downloadArtifact streams a single artifact's bytes as a Blob so the caller
// can trigger a browser download. A plain `<a href>` cannot be used because
// axios attaches the Bearer token per request; issuing the download via
// `getDown` keeps auth intact and lets the response be turned into an
// object URL.
export async function downloadArtifact(
  session_id: string,
  message_id: string,
  index: number,
): Promise<Blob> {
  return getDown(
    `/api/v1/sessions/${session_id}/messages/${message_id}/artifacts/${index}/download`,
  );
}

// deleteMessageArtifact removes a generated file from the session. The stored
// bytes are reclaimed, so this is not reversible; callers confirm first.
//
// The in-chat panel lists every regeneration of a file as its own row, so it
// deletes exactly the row the user clicked. The artifact library folds them
// into one entry and passes all_versions.
export async function deleteMessageArtifact(
  session_id: string,
  message_id: string,
  index: number,
  allVersions = false,
) {
  const query = allVersions ? '?all_versions=true' : '';
  return del(
    `/api/v1/sessions/${session_id}/messages/${message_id}/artifacts/${index}${query}`,
  );
}

export async function getHostApprovalMode(session_id: string) {
  return get(`/api/v1/sessions/${encodeURIComponent(session_id)}/host-approval-mode`);
}

export async function setHostApprovalMode(session_id: string, mode: 'ask' | 'auto') {
  return put(`/api/v1/sessions/${encodeURIComponent(session_id)}/host-approval-mode`, { mode });
}
