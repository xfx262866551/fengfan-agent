{{/*
Copyright 2025 Tencent
SPDX-License-Identifier: MIT

WeKnora Helm Chart Template Helpers

Best Practices References:
- https://helm.sh/docs/chart_best_practices/templates/
- https://github.com/argoproj/argo-helm/blob/main/charts/argo-cd/templates/_helpers.tpl
*/}}

{{/*
Expand the name of the chart.
*/}}
{{- define "weknora.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "weknora.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Resolve a component Service name while preserving names used by existing releases.
Usage: include "weknora.serviceName" (dict "component" "postgresql" "context" .)
*/}}
{{- define "weknora.serviceName" -}}
{{- $service := (index .context.Values .component).service | default dict -}}
{{- $legacyName := .component -}}
{{- if eq .component "postgresql" -}}
{{- $legacyName = "postgres" -}}
{{- end -}}
{{- default $legacyName $service.name -}}
{{- end -}}

{{/*
Create chart name and version as used by the chart label.
Ref: https://helm.sh/docs/chart_best_practices/labels/
*/}}
{{- define "weknora.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels following Kubernetes recommended labels.
Ref: https://kubernetes.io/docs/concepts/overview/working-with-objects/common-labels/
*/}}
{{- define "weknora.labels" -}}
helm.sh/chart: {{ include "weknora.chart" . }}
{{ include "weknora.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: weknora
{{- end }}

{{/*
Selector labels
*/}}
{{- define "weknora.selectorLabels" -}}
app.kubernetes.io/name: {{ include "weknora.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Component labels - use for individual components
Usage: {{ include "weknora.componentLabels" (dict "component" "app" "context" .) }}
*/}}
{{- define "weknora.componentLabels" -}}
{{ include "weknora.labels" .context }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/*
Component selector labels
Usage: {{ include "weknora.componentSelectorLabels" (dict "component" "app" "context" .) }}
*/}}
{{- define "weknora.componentSelectorLabels" -}}
{{ include "weknora.selectorLabels" .context }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/*
Create the name of the service account to use.
Ref: https://helm.sh/docs/chart_best_practices/rbac/
*/}}
{{- define "weknora.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "weknora.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Secret name - supports existing secret
*/}}
{{- define "weknora.secretName" -}}
{{- if .Values.secrets.existingSecret }}
{{- .Values.secrets.existingSecret }}
{{- else }}
{{- include "weknora.fullname" . }}-secrets
{{- end }}
{{- end }}

{{/*
Return the app image with tag.
Defaults to Chart.appVersion if tag is not specified.
*/}}
{{- define "weknora.app.image" -}}
{{- $tag := default .Chart.AppVersion .Values.app.image.tag }}
{{- printf "%s:%s" .Values.app.image.repository $tag }}
{{- end }}

{{/*
Return the frontend image with tag.
Defaults to Chart.appVersion if tag is not specified.
*/}}
{{- define "weknora.frontend.image" -}}
{{- $tag := default .Chart.AppVersion .Values.frontend.image.tag }}
{{- printf "%s:%s" .Values.frontend.image.repository $tag }}
{{- end }}

{{/*
Return the docreader image with tag.
Defaults to Chart.appVersion if tag is not specified.
*/}}
{{- define "weknora.docreader.image" -}}
{{- $tag := default .Chart.AppVersion .Values.docreader.image.tag }}
{{- printf "%s:%s" .Values.docreader.image.repository $tag }}
{{- end }}

{{/*
Return the PostgreSQL image with tag.
*/}}
{{- define "weknora.postgresql.image" -}}
{{- printf "%s:%s" .Values.postgresql.image.repository .Values.postgresql.image.tag }}
{{- end }}

{{/*
Return the Redis image with tag.
*/}}
{{- define "weknora.redis.image" -}}
{{- printf "%s:%s" .Values.redis.image.repository .Values.redis.image.tag }}
{{- end }}

{{/*
Return the Neo4j image with tag.
*/}}
{{- define "weknora.neo4j.image" -}}
{{- printf "%s:%s" .Values.neo4j.image.repository .Values.neo4j.image.tag }}
{{- end }}

{{/*
Create image pull secrets list.
*/}}
{{- define "weknora.imagePullSecrets" -}}
{{- with .Values.global.imagePullSecrets }}
imagePullSecrets:
{{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{/*
Return the storage class name.
*/}}
{{- define "weknora.storageClass" -}}
{{- if .Values.global.storageClass }}
{{- if eq .Values.global.storageClass "-" }}
storageClassName: ""
{{- else }}
storageClassName: {{ .Values.global.storageClass | quote }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Pod security context.
Merges global defaults with component-specific overrides.
*/}}
{{- define "weknora.podSecurityContext" -}}
{{- $global := .Values.global.podSecurityContext | default dict }}
{{- $component := .componentSecurityContext | default dict }}
{{- $merged := merge $component $global }}
{{- if $merged }}
securityContext:
{{- toYaml $merged | nindent 2 }}
{{- end }}
{{- end }}

{{/*
Container security context.
*/}}
{{- define "weknora.containerSecurityContext" -}}
{{- if . }}
securityContext:
{{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{/*
Safely read a stringified environment variable from a values map while
preserving explicit boolean false / "false" overrides.
Usage: {{ include "weknora.envVal" (dict "dict" .Values.app.env "key" "DISABLE_REGISTRATION" "default" "true") }}
*/}}
{{- define "weknora.envVal" -}}
{{- $dict := .dict | default dict -}}
{{- if hasKey $dict .key -}}
{{- index $dict .key | toString | quote -}}
{{- else -}}
{{- .default | toString | quote -}}
{{- end -}}
{{- end }}

{{/*
Validate storage configuration when roleSplit.enabled=true:
  1. Cannot share a ReadWriteOnce PVC across api/worker/scheduler Deployments.
  2. Cannot disable PVC while leaving STORAGE_TYPE=local (each pod would get an isolated emptyDir).
*/}}
{{- define "weknora.roleSplit.validateStorage" -}}
{{- $roleSplit := .Values.roleSplit | default dict -}}
{{- if $roleSplit.enabled -}}
{{- $persistence := (.Values.dataFiles | default dict).persistence | default dict -}}
{{- $accessModes := $persistence.accessModes | default (list "ReadWriteOnce") -}}
{{- if and $persistence.enabled (not (has "ReadWriteMany" $accessModes)) -}}
{{- fail "roleSplit.enabled=true cannot share a ReadWriteOnce dataFiles PVC across api/worker/scheduler pods; disable dataFiles.persistence and configure object storage (s3/minio/cos/oss) or use ReadWriteMany accessModes" -}}
{{- end -}}
{{- if not $persistence.enabled -}}
{{- $appEnv := (.Values.app | default dict).env | default dict -}}
{{- $storageType := "local" -}}
{{- if and (hasKey $appEnv "STORAGE_TYPE") (not (kindIs "invalid" (index $appEnv "STORAGE_TYPE"))) -}}
{{- $storageType = index $appEnv "STORAGE_TYPE" | toString | trim | lower -}}
{{- end -}}
{{- range ((.Values.app | default dict).extraEnv | default (list)) -}}
{{- if and (eq (.name | default "") "STORAGE_TYPE") (hasKey . "value") -}}
{{- $storageType = .value | toString | trim | lower -}}
{{- else if and (eq (.name | default "") "STORAGE_TYPE") (hasKey . "valueFrom") -}}
{{- $storageType = "__external__" -}}
{{- end -}}
{{- end -}}
{{- if or (eq $storageType "") (eq $storageType "local") -}}
{{- fail "roleSplit.enabled=true with dataFiles.persistence.enabled=false requires shared object storage (STORAGE_TYPE != local), otherwise api/worker/scheduler pods will use isolated emptyDir volumes" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end }}

{{/*
Render shared environment variables for WeKnora Go backend workloads
(app/api, worker, scheduler, and optional CronJobs) to guarantee zero config drift
and mathematically unique env keys.
Usage:
  {{- include "weknora.app.commonEnv" (dict "context" . "role" "worker" "forceAutoMigrateFalse" true "roleEnv" $worker.env "extraEnv" $worker.extraEnv) | nindent 12 }}
*/}}
{{- define "weknora.app.commonEnv" -}}
{{- $ctx := .context -}}
{{- $role := .role | default "all" -}}
{{- $forceNoMigrate := .forceAutoMigrateFalse | default false -}}
{{- $roleEnv := .roleEnv | default dict -}}
{{- $roleExtraEnv := .extraEnv | default (list) -}}
{{- $appVals := $ctx.Values.app | default dict -}}
{{- $appEnv := $appVals.env | default dict -}}
{{- $effectiveEnv := deepCopy $appEnv -}}
{{- range $k, $v := $roleEnv -}}
{{- $_ := set $effectiveEnv $k $v -}}
{{- end -}}
{{- $roleSplit := $ctx.Values.roleSplit | default dict -}}
{{- $roleSplitEnabled := $roleSplit.enabled | default false -}}
{{- $migJob := $ctx.Values.migrationJob | default dict -}}
{{- $secrets := $ctx.Values.secrets | default dict -}}
{{- $pg := $ctx.Values.postgresql | default dict -}}
{{- $neo4j := $ctx.Values.neo4j | default dict -}}
{{- $global := $ctx.Values.global | default dict -}}
{{- $lockedKeys := list "WEKNORA_ROLE" -}}
{{- if $forceNoMigrate -}}
{{- $lockedKeys = append $lockedKeys "AUTO_MIGRATE" -}}
{{- end -}}
{{- $roleOverrideNames := list -}}
{{- range $roleExtraEnv -}}
{{- $nm := .name | default "" -}}
{{- if and $nm (not (has $nm $lockedKeys)) -}}
{{- $roleOverrideNames = append $roleOverrideNames $nm -}}
{{- end -}}
{{- end -}}
{{- $mergedExtra := list -}}
{{- $extraOverrideNames := list -}}
{{- range ($appVals.extraEnv | default (list)) -}}
{{- $nm := .name | default "" -}}
{{- if and (not (has $nm $lockedKeys)) (not (has $nm $roleOverrideNames)) -}}
{{- $mergedExtra = append $mergedExtra . -}}
{{- if $nm -}}
{{- $extraOverrideNames = append $extraOverrideNames $nm -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $roleExtraEnv -}}
{{- $nm := .name | default "" -}}
{{- if not (has $nm $lockedKeys) -}}
{{- $mergedExtra = append $mergedExtra . -}}
{{- if $nm -}}
{{- $extraOverrideNames = append $extraOverrideNames $nm -}}
{{- end -}}
{{- end -}}
{{- end -}}
# Application settings
- name: WEKNORA_ROLE
  {{- if eq $role "all" }}
  value: {{ include "weknora.envVal" (dict "dict" $effectiveEnv "key" "WEKNORA_ROLE" "default" "all") }}
  {{- else }}
  value: {{ $role | quote }}
  {{- end }}
{{- $isMultiReplica := or $roleSplitEnabled (gt (int ($appVals.replicaCount | default 1)) 1) }}
{{- if and (not (has "WEKNORA_MULTI_REPLICA" $extraOverrideNames)) (or $isMultiReplica (hasKey $effectiveEnv "WEKNORA_MULTI_REPLICA")) }}
- name: WEKNORA_MULTI_REPLICA
  value: {{ include "weknora.envVal" (dict "dict" $effectiveEnv "key" "WEKNORA_MULTI_REPLICA" "default" (ternary "true" "false" $isMultiReplica)) }}
{{- end }}
{{- if not (has "MAX_FILE_SIZE_MB" $extraOverrideNames) }}
- name: MAX_FILE_SIZE_MB
  value: {{ $global.maxFileSizeMB | default 50 | quote }}
{{- end }}
{{- if not (has "MAX_SKILL_BUNDLE_SIZE_MB" $extraOverrideNames) }}
- name: MAX_SKILL_BUNDLE_SIZE_MB
  value: {{ $global.maxSkillBundleSizeMB | default 256 | quote }}
{{- end }}
{{- if or $forceNoMigrate (not (has "AUTO_MIGRATE" $extraOverrideNames)) }}
- name: AUTO_MIGRATE
  {{- if $forceNoMigrate }}
  value: "false"
  {{- else if and $migJob.enabled (not $pg.enabled) $secrets.existingSecret (not $migJob.keepAppAutoMigrate) }}
  value: "false"
  {{- else }}
  value: {{ include "weknora.envVal" (dict "dict" $effectiveEnv "key" "AUTO_MIGRATE" "default" "true") }}
  {{- end }}
{{- end }}
{{- $pgSvc := include "weknora.serviceName" (dict "component" "postgresql" "context" $ctx) -}}
{{- $redisSvc := printf "%s:6379" (include "weknora.serviceName" (dict "component" "redis" "context" $ctx)) -}}
{{- $docSvc := printf "%s:50051" (include "weknora.serviceName" (dict "component" "docreader" "context" $ctx)) -}}
{{- $plainEntries := list
  (list "GIN_MODE" "release")
  (list "LOG_LEVEL" "info")
  (list "TZ" "Asia/Shanghai")
  (list "AUTO_MIGRATE_STRICT" "true")
  (list "DB_DRIVER" "postgres")
  (list "DB_HOST" $pgSvc)
  (list "DB_PORT" "5432")
  (list "DB_SSLMODE" "disable")
  (list "REDIS_ADDR" $redisSvc)
  (list "REDIS_DB" "0")
  (list "REDIS_PREFIX" "stream:")
  (list "REDIS_USE_TLS" "false")
  (list "STREAM_MANAGER_TYPE" "redis")
  (list "DISABLE_REGISTRATION" "true")
  (list "WEKNORA_AUTH_COMPLEX_PASSWORD_ENABLED" "true")
  (list "WEKNORA_AUTH_DEFAULT_TENANT_MODE" "create_personal")
  (list "WEKNORA_TENANT_ENABLE_RBAC" "true")
  (list "WEKNORA_TENANT_ENABLE_CROSS_TENANT_ACCESS" "false")
  (list "WEKNORA_TENANT_SELF_SERVICE_CREATION_ENABLED" "false")
  (list "WEKNORA_AUDIT_RETENTION_DAYS" "180")
  (list "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_EMAIL" "")
  (list "ENABLE_DEMO_SEED" "false")
  (list "CORS_ALLOWED_ORIGINS" "")
  (list "APP_EXTERNAL_URL" "")
  (list "FRONTEND_BASE_URL" "")
  (list "WEKNORA_PUBLIC_BASE_URL" "")
  (list "SSRF_WHITELIST_EXTRA" "")
  (list "ENTERPRISE_ORG_STRUCTURE" "true")
  (list "ENTERPRISE_ORG_STRUCTURE_ENABLED" "true")
  (list "ENTERPRISE_TIER_WRITE_GATE" "true")
  (list "ENTERPRISE_AGENT_SCOPE_BY_PERMISSION" "true")
  (list "ENTERPRISE_IM_ZERO_TRUST" "true")
  (list "ENTERPRISE_GRAPH_HYBRID_RETRIEVAL" "true")
  (list "ENTERPRISE_AGENT_INPUT_FILTER" "true")
  (list "ENTERPRISE_AGENT_INPUT_FILTER_MODE" "block")
  (list "ENTERPRISE_AGENT_OUTPUT_GUARD" "true")
  (list "ENTERPRISE_AGENT_OUTPUT_GUARD_MODE" "mask")
  (list "ENTERPRISE_AGENT_TOOL_WHITELIST" "true")
  (list "ENTERPRISE_AGENT_TOOL_WHITELIST_MODE" "enforce")
  (list "ENTERPRISE_AGENT_CONFIRM_RISKY" "true")
  (list "ENTERPRISE_EVAL_CONSOLE" "true")
  (list "ENTERPRISE_EVAL_RELEASE_GATE" "false")
  (list "ENTERPRISE_EVAL_RELEASE_GATE_MODE" "enforce")
  (list "RETRIEVE_DRIVER" "postgres")
  (list "STORAGE_TYPE" "local")
  (list "LOCAL_STORAGE_BASE_DIR" "/data/files")
  (list "DOCREADER_ADDR" $docSvc)
  (list "AUTO_RECOVER_DIRTY" "false")
  (list "CONCURRENCY_POOL_SIZE" "5")
  (list "WEKNORA_SANDBOX_DOCKER_ENABLED" "false")
-}}
{{- range $entry := $plainEntries }}
{{- $k := index $entry 0 }}
{{- $def := index $entry 1 }}
{{- if not (has $k $extraOverrideNames) }}
- name: {{ $k }}
  value: {{ include "weknora.envVal" (dict "dict" $effectiveEnv "key" $k "default" $def) }}
{{- end }}
{{- end }}
{{- if and (not (has "WEKNORA_TRUSTED_PROXIES" $extraOverrideNames)) (hasKey $effectiveEnv "WEKNORA_TRUSTED_PROXIES") }}
- name: WEKNORA_TRUSTED_PROXIES
  value: {{ index $effectiveEnv "WEKNORA_TRUSTED_PROXIES" | toString | quote }}
{{- end }}
# Secret-backed credentials
{{- range $sk := list "DB_USER" "DB_PASSWORD" "DB_NAME" "REDIS_PASSWORD" "JWT_SECRET" "SYSTEM_AES_KEY" }}
{{- if not (has $sk $extraOverrideNames) }}
- name: {{ $sk }}
  valueFrom:
    secretKeyRef:
      name: {{ include "weknora.secretName" $ctx }}
      key: {{ $sk }}
{{- end }}
{{- end }}
{{- if not (has "REDIS_USERNAME" $extraOverrideNames) }}
- name: REDIS_USERNAME
  valueFrom:
    secretKeyRef:
      name: {{ include "weknora.secretName" $ctx }}
      key: REDIS_USERNAME
      optional: true
{{- end }}
{{- if not (has "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD" $extraOverrideNames) }}
{{- if or $secrets.bootstrapAdminPassword $secrets.existingSecret }}
- name: WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ include "weknora.secretName" $ctx }}
      key: WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD
      optional: true
{{- else if hasKey $effectiveEnv "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD" }}
- name: WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD
  value: {{ index $effectiveEnv "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD" | toString | quote }}
{{- end }}
{{- end }}
{{- if and (not (has "GRPC_AUTH_TOKEN" $extraOverrideNames)) (or $secrets.grpcAuthToken $secrets.existingSecret) }}
- name: GRPC_AUTH_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "weknora.secretName" $ctx }}
      key: GRPC_AUTH_TOKEN
      optional: true
{{- end }}
{{- if $neo4j.enabled }}
# Neo4j configuration (for GraphRAG)
{{- if not (has "NEO4J_ENABLE" $extraOverrideNames) }}
- name: NEO4J_ENABLE
  value: "true"
{{- end }}
{{- if not (has "NEO4J_URI" $extraOverrideNames) }}
- name: NEO4J_URI
  value: {{ printf "bolt://%s:7687" (include "weknora.serviceName" (dict "component" "neo4j" "context" $ctx)) | quote }}
{{- end }}
{{- if not (has "NEO4J_USERNAME" $extraOverrideNames) }}
- name: NEO4J_USERNAME
  valueFrom:
    secretKeyRef:
      name: {{ include "weknora.secretName" $ctx }}
      key: NEO4J_USERNAME
{{- end }}
{{- if not (has "NEO4J_PASSWORD" $extraOverrideNames) }}
- name: NEO4J_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ include "weknora.secretName" $ctx }}
      key: NEO4J_PASSWORD
{{- end }}
{{- end }}
{{- $renderedAppKeys := list
  "WEKNORA_ROLE" "WEKNORA_MULTI_REPLICA" "MAX_FILE_SIZE_MB" "MAX_SKILL_BUNDLE_SIZE_MB" "AUTO_MIGRATE"
  "WEKNORA_TRUSTED_PROXIES" "DB_USER" "DB_PASSWORD" "DB_NAME" "REDIS_USERNAME" "REDIS_PASSWORD"
  "JWT_SECRET" "SYSTEM_AES_KEY" "WEKNORA_BOOTSTRAP_SYSTEM_ADMIN_PASSWORD" "GRPC_AUTH_TOKEN"
-}}
{{- range $entry := $plainEntries }}
{{- $renderedAppKeys = append $renderedAppKeys (index $entry 0) }}
{{- end }}
{{- if $neo4j.enabled }}
{{- $renderedAppKeys = concat $renderedAppKeys (list "NEO4J_ENABLE" "NEO4J_URI" "NEO4J_USERNAME" "NEO4J_PASSWORD") }}
{{- end }}
{{- $renderedAppKeys = concat $renderedAppKeys $extraOverrideNames }}
{{- range $k := (keys $effectiveEnv | sortAlpha) }}
{{- if and (not (has $k $renderedAppKeys)) (not (kindIs "invalid" (index $effectiveEnv $k))) }}
- name: {{ $k }}
  value: {{ index $effectiveEnv $k | toString | quote }}
{{- end }}
{{- end }}
{{- with $mergedExtra }}
{{- toYaml . | nindent 0 }}
{{- end }}
{{- end }}
