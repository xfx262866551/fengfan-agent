package i18n

func init() {
	RegisterExact(map[string]string{
		// ── system.go – inline c.JSON responses ────────────────────────
		"未配置":      "Not configured",
		"无效的地址":    "Invalid address",
		"连接成功":     "Connection successful",
		"本地存储无需检测": "Local storage does not require connectivity check",
		"本地文件系统存储，仅适合单机部署":             "Local file system storage, suitable for single-node deployments only",
		"S3 兼容的自托管对象存储，适合内网和私有云部署":     "S3-compatible self-hosted object storage, suitable for intranet and private cloud deployments",
		"腾讯云对象存储服务，适合公有云部署，支持 CDN 加速":  "Tencent Cloud Object Storage, suitable for public cloud deployments with CDN acceleration",
		"火山引擎对象存储服务，适合公有云部署":           "Volcengine TOS, suitable for public cloud deployments",
		"AWS S3 与兼容对象存储服务，适合公有云与混合云部署": "AWS S3 and compatible object storage, suitable for public and hybrid cloud deployments",
		"阿里云对象存储服务，适合公有云部署，支持 S3 兼容协议": "Alibaba Cloud OSS, suitable for public cloud deployments with S3 compatibility",
		"金山云对象存储服务，适合公有云部署":            "Kingsoft Cloud KS3, suitable for public cloud deployments",
		"华为云对象存储服务，适合公有云部署":            "Huawei Cloud OBS, suitable for public cloud deployments",
		"该存储引擎已被禁用":                    "This storage engine has been disabled",
		"解析引擎配置仅公司管理员可操作":              "Only company administrators can configure the parsing engine",
		"存储引擎配置仅公司管理员可操作":              "Only company administrators can configure the storage engine",
		"请提供 addr 参数":                  "The addr parameter is required",
		"addr 不能为空":                    "addr must not be empty",
		"空间为空":                         "Workspace is empty",
		"沙箱配置服务不可用":                    "Sandbox configuration service is unavailable",
		"沙箱配置不存在":                      "Sandbox configuration not found",

		// ── system.go – storage check results ──────────────────────────
		"未提供 MinIO 配置": "MinIO configuration not provided",
		"Bucket 名称格式不正确，仅允许字母、数字、点、连字符":       "Invalid Bucket name format; only letters, digits, dots, and hyphens are allowed",
		"Endpoint、Access Key、Secret Key 不能为空": "Endpoint, Access Key, and Secret Key must not be empty",
		"未提供 COS 配置": "COS configuration not provided",
		"Secret ID、Secret Key、Region、Bucket 名称不能为空": "Secret ID, Secret Key, Region, and Bucket name must not be empty",
		"Region 格式不正确，仅允许字母、数字、点、连字符":               "Invalid Region format; only letters, digits, dots, and hyphens are allowed",
		"认证失败，请检查 Secret ID / Secret Key 是否正确":      "Authentication failed; please check that Secret ID / Secret Key are correct",
		"未提供 TOS 配置": "TOS configuration not provided",
		"Endpoint、Region、Access Key、Secret Key、Bucket 名称不能为空": "Endpoint, Region, Access Key, Secret Key, and Bucket name must not be empty",
		"认证失败，请检查 Access Key / Secret Key 是否正确":               "Authentication failed; please check that Access Key / Secret Key are correct",
		"未提供 S3 配置":            "S3 configuration not provided",
		"Region、Bucket 名称不能为空": "Region and Bucket name must not be empty",
		"Access Key 与 Secret Key 必须同时填写或同时留空（使用 AWS 默认凭证链）": "Access Key and Secret Key must both be provided or both be left empty (to use the AWS default credential chain)",
		"认证失败，请检查静态密钥或 AWS IAM Role / 默认凭证链权限":              "Authentication failed; please check static credentials or AWS IAM Role / default credential chain permissions",
		"未提供 OSS 配置": "OSS configuration not provided",
		"Endpoint、Access Key、Secret Key、Bucket Name 不能为空": "Endpoint, Access Key, Secret Key, and Bucket Name must not be empty",
		"未提供 KS3 配置": "KS3 configuration not provided",
		"未提供 OBS 配置": "OBS configuration not provided",

		// ── sandbox_check.go – inline probe results ────────────────────
		"沙箱没有返回执行结果":          "The sandbox did not return an execution result",
		"出网探测无返回":             "Egress probe returned no result",
		"出网探测超时":              "Egress probe timed out",
		"国内与国际探测目标均不可达":       "Neither domestic nor international probe targets are reachable",
		"执行超时被终止":             "Execution timed out and was killed",
		"没有任何输出":              "No output produced",
		"认证失败：API Key 无效或无权限": "Authentication failed: API Key is invalid or lacks permissions",
		"资源不存在：请检查模板 ID":      "Resource not found: please check the template ID",
		"请求超时：端点不可达或响应过慢":     "Request timed out: endpoint unreachable or responding too slowly",
		"服务不可用：端点拒绝连接":        "Service unavailable: endpoint refused the connection",
		"配额不足或触发限流":           "Quota exhausted or rate limit triggered",
		"该后端不支持此操作":           "This backend does not support the requested operation",
		"无法连接 Docker 守护进程":    "Cannot connect to the Docker daemon",

		// ── sandbox_config.go – inline conflict responses ──────────────
		"该配置仍有运行中或已暂停的沙箱，请先结束或删除相关会话，或新建一份配置":               "This configuration still has running or paused sandboxes. Please end or delete the related sessions, or create a new configuration",
		"无法连接该后端核实是否仍有沙箱":                                   "Unable to connect to the backend to verify whether sandboxes still exist",
		"无法销毁该配置下的技能快照，已中止删除以免快照继续计费":                       "Unable to destroy skill snapshots under this configuration; deletion aborted to avoid continued billing",
		"该配置已安装 Skill，不能更换连接、DNS 或重建运行模板。请新建一份沙箱后再装 Skill。": "This configuration has an installed Skill; you cannot change the connection, DNS, or rebuild the runtime template. Please create a new sandbox before installing a Skill.",
		"该配置正在被其他人修改，请稍后重试":                                 "This configuration is being modified by another user; please try again later",

		// ── initialization.go – inline c.JSON "message" ────────────────
		"配置更新成功":    "Configuration updated successfully",
		"知识库配置更新成功": "Knowledge base configuration updated successfully",
		"模型已存在":     "Model already exists",
		"模型下载任务已存在": "Model download task already exists",
		"准备下载":      "Preparing to download",
		"模型下载任务已创建": "Model download task created",
		"开始下载模型":    "Starting model download",
		"下载完成":      "Download completed",
		"下载中":       "Downloading",

		// ── initialization.go – errors (via c.Error / NewXxxError) ─────
		"知识库中已有文件，无法修改Embedding模型": "The knowledge base already contains files; the Embedding model cannot be changed",
		"LLM模型不存在":                           "LLM model not found",
		"Embedding模型不存在":                     "Embedding model not found",
		"启用多模态时需要配置VLM信息":                    "VLM configuration is required when multimodal is enabled",
		"VLM配置不完整":                           "VLM configuration is incomplete",
		"COS配置不完整":                           "COS configuration is incomplete",
		"MinIO配置不完整":                         "MinIO configuration is incomplete",
		"Rerank配置不完整":                        "Rerank configuration is incomplete",
		"请正确配置环境变量NEO4J_ENABLE":              "Please correctly configure the NEO4J_ENABLE environment variable",
		"Node Extractor配置不完整":                "Node Extractor configuration is incomplete",
		"请先提取实体和关系":                          "Please extract entities and relations first",
		"模型名称和Base URL不能为空":                  "Model name and Base URL must not be empty",
		"空间信息未找到":                            "Workspace information not found",
		"任务ID不能为空":                           "Task ID must not be empty",
		"下载任务不存在":                            "Download task not found",
		"文本内容不能为空":                           "Text content must not be empty",
		"文本内容长度不能超过5000字符":                   "Text content must not exceed 5000 characters",
		"至少需要选择一个关系标签":                       "At least one relation tag must be selected",
		"表单参数解析失败":                           "Failed to parse form parameters",
		"VLM模型名称和Base URL不能为空":               "VLM model name and Base URL must not be empty",
		"COS配置信息不能为空":                        "COS configuration must not be empty",
		"MinIO配置信息不能为空":                      "MinIO configuration must not be empty",
		"无效的存储类型":                            "Invalid storage type",
		"获取上传图片失败":                           "Failed to retrieve the uploaded image",
		"只允许上传图片文件":                          "Only image files are allowed",
		"读取图片文件失败":                           "Failed to read the image file",
		"无效的 Base URL":                       "Invalid Base URL",
		"认证失败，请检查API Key":                    "Authentication failed; please check the API Key",
		"权限不足，请检查API Key权限":                  "Insufficient permissions; please check API Key permissions",
		"API端点不存在，请检查Base URL":               "API endpoint not found; please check the Base URL",
		"连接超时，请检查网络连接":                       "Connection timed out; please check the network connection",
		"无法连接到服务器，请检查Base URL":               "Unable to connect to the server; please check the Base URL",
		"连接失败":                               "Connection failed",
		"连接正常，模型可用":                          "Connection is normal; model is available",
		"重排接口连接成功，但未返回重排结果":                  "Rerank endpoint connection succeeded, but no rerank results were returned",
		"ASR连接成功":                            "ASR connection successful",
		"出图模型端点连接成功":                         "Image generation model endpoint connection successful",
		"出图模型端点可达（/images/generations 响应正常）": "Image generation model endpoint reachable (/images/generations responded normally)",
		"认证失败，请检查API Key（HTTP 401）":          "Authentication failed; please check the API Key (HTTP 401)",
		"访问被拒绝，请检查API Key权限或网络代理/安全软件拦截（HTTP 403）":                         "Access denied; please check API Key permissions or network proxy / security software interception (HTTP 403)",
		"API端点 /images/generations 不存在，请检查Base URL（HTTP 404）":              "API endpoint /images/generations not found; please check the Base URL (HTTP 404)",
		"阿里云多模态 Embedding 模型暂不支持，请使用纯文本 Embedding 模型（如 text-embedding-v4）": "Alibaba Cloud multimodal Embedding models are not yet supported; please use a text-only Embedding model (e.g. text-embedding-v4)",
	})

	// ── fmt.Sprintf patterns ───────────────────────────────────────
	// system.go storage check
	RegisterPattern(`^连接成功，Bucket「(.+?)」已确认存在$`, "Connection successful; Bucket \"$1\" confirmed to exist")
	RegisterPattern(`^Bucket「(.+?)」不存在，请检查名称和 Region$`, "Bucket \"$1\" does not exist; please check the name and Region")
	RegisterPattern(`^Bucket「(.+?)」不存在$`, "Bucket \"$1\" does not exist")
	RegisterPattern(`^OSS 连通性检测失败: (.+)$`, "OSS connectivity check failed: $1")
	RegisterPattern(`^连接失败: (.+)$`, "Connection failed: $1")

	// sandbox_check.go
	RegisterPattern(`^退出码 (\d+)$`, "exit code $1")
	RegisterPattern(`^参数无效：(.+)$`, "Invalid parameter: $1")
	RegisterPattern(`^无法连接 Docker 守护进程：(.+)$`, "Cannot connect to the Docker daemon: $1")
	RegisterPattern(
		`^无法连接 Docker 守护进程 (.+?)。留空地址时跟随本机 docker CLI（DOCKER_HOST 或当前 docker context）。`+
			`Colima 一般是 unix://\$HOME/\.colima/default/docker\.sock；`+
			`WeKnora 跑在容器里时需要把该 socket 挂进 app。$`,
		"Cannot connect to the Docker daemon at $1. "+
			"When the address is left empty, the local docker CLI is followed (DOCKER_HOST or current docker context). "+
			"For Colima this is usually unix://$HOME/.colima/default/docker.sock; "+
			"when WeKnora runs inside a container, mount that socket into the app.",
	)
	RegisterPattern(
		`^模板 (.+?) 的构建已完成，但没有一个构建带上 "(.+?)" 标签，创建沙箱时无法解析；请重新构建该模板（删除后由 WeKnora 重新创建即可）$`,
		"Template $1 has been built, but no build carries the \"$2\" tag so the sandbox cannot be resolved at creation time. Please rebuild the template (delete it and let WeKnora recreate it).",
	)
	RegisterPattern(
		`^模板 (.+?) 在列表中已就绪，但集群拒绝创建沙箱（HTTP 404）；通常是构建快照尚未生效，请稍后重试或重新构建模板$`,
		"Template $1 appears ready in the catalog but the cluster refused to create a sandbox (HTTP 404). The build snapshot may not have taken effect yet; please retry later or rebuild the template.",
	)
	RegisterPattern(
		`^模板 (.+?) 存在，但构建状态为 (.+?)，还不能启动沙箱；请等待构建完成或查看构建日志$`,
		"Template $1 exists but its build status is $2 and cannot start a sandbox yet. Please wait for the build to finish or check the build logs.",
	)
	RegisterPattern(
		`^当前 API Key 看不到模板 (.+?)：模板可能已删除，或该 Key 属于其他团队/集群$`,
		"The current API Key cannot see template $1: the template may have been deleted, or the Key belongs to another team/cluster.",
	)

	// initialization.go – fmt.Sprintf patterns
	RegisterPattern(`^更新知识库失败: (.+)$`, "Failed to update knowledge base: $1")
	RegisterPattern(`^更新知识库配置失败: (.+)$`, "Failed to update knowledge base configuration: $1")
	RegisterPattern(`^获取知识库信息失败: (.+)$`, "Failed to retrieve knowledge base information: $1")
	RegisterPattern(`^Ollama服务不可用: (.+)$`, "Ollama service is unavailable: $1")
	RegisterPattern(`^检查模型状态失败: (.+)$`, "Failed to check model status: $1")
	RegisterPattern(`^获取模型列表失败: (.+)$`, "Failed to retrieve model list: $1")
	RegisterPattern(`^下载失败: (.+)$`, "Download failed: $1")
	RegisterPattern(`^下载中: (.+)$`, "Downloading: $1")
	RegisterPattern(`^更新模型失败: (.+)$`, "Failed to update model: $1")
	RegisterPattern(`^创建模型失败: (.+)$`, "Failed to create model: $1")
	RegisterPattern(`^创建Embedder失败: (.+)$`, "Failed to create Embedder: $1")
	RegisterPattern(`^调用Embedding失败: (.+)$`, "Failed to call Embedding: $1")
	RegisterPattern(`^测试成功，向量维度=(\d+)$`, "Test successful; vector dimension = $1")
	RegisterPattern(`^创建聊天实例失败: (.+)$`, "Failed to create chat instance: $1")
	RegisterPattern(`^创建Reranker失败: (.+)$`, "Failed to create Reranker: $1")
	RegisterPattern(`^重排测试失败: (.+)$`, "Rerank test failed: $1")
	RegisterPattern(`^重排功能正常，返回(\d+)个结果$`, "Rerank is working; returned $1 results")
	RegisterPattern(`^创建ASR实例失败: (.+)$`, "Failed to create ASR instance: $1")
	RegisterPattern(`^认证失败，请检查API Key：(.+)$`, "Authentication failed; please check the API Key: $1")
	RegisterPattern(`^访问被拒绝，请检查API Key权限或网络代理/安全软件拦截：(.+)$`, "Access denied; please check API Key permissions or network proxy / security software interception: $1")
	RegisterPattern(`^连接超时，请检查网络连接：(.+)$`, "Connection timed out; please check the network connection: $1")
	RegisterPattern(`^API端点不存在，请检查Base URL：(.+)$`, "API endpoint not found; please check the Base URL: $1")
	RegisterPattern(`^无法连接到服务器，请检查Base URL：(.+)$`, "Unable to connect to the server; please check the Base URL: $1")
	RegisterPattern(`^模型不存在，请检查模型名称：(.+)$`, "Model not found; please check the model name: $1")
	RegisterPattern(`^ASR端点可达（非致命错误: (.+)）$`, "ASR endpoint reachable (non-fatal error: $1)")
	RegisterPattern(`^ASR连接成功，转写结果: (.+)$`, "ASR connection successful; transcription result: $1")
	RegisterPattern(`^连接出图端点失败：(.+)$`, "Failed to connect to the image generation endpoint: $1")
	RegisterPattern(`^上游服务暂时异常（HTTP (\d+)）$`, "Upstream service temporarily unavailable (HTTP $1)")
	RegisterPattern(`^出图端点返回异常状态（HTTP (\d+)）$`, "Image generation endpoint returned an abnormal status (HTTP $1)")
	RegisterPattern(`^图片文件大小不能超过(\d+)MB$`, "Image file size must not exceed $1 MB")
	RegisterPattern(`^获取模型失败: (.+)$`, "Failed to retrieve model: $1")
	RegisterPattern(`^文本关系提取失败: (.+)$`, "Text relation extraction failed: $1")
	RegisterPattern(`^调用DocReader服务失败: (.+)$`, "Failed to call DocReader service: $1")
	RegisterPattern(`^DocReader服务返回错误: (.+)$`, "DocReader service returned an error: $1")
}
