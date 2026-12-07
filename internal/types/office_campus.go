package types

// 任务184/A95（阶段 7a）：多分区办公园区、岗位/AI 工位与离线态的共享类型。
//
// 这里只定义**白名单数据结构**：公司品牌、部门空间、员工岗位与 AI 工位
// 都是可展示元数据。任何 prompt/answer/个人库字段都不进入这些结构。

// JobCategory 是岗位视觉大类（8 值白名单）。
type JobCategory string

const (
	JobCategoryEngineering JobCategory = "engineering"
	JobCategoryProduct     JobCategory = "product"
	JobCategoryDesign      JobCategory = "design"
	JobCategoryOps         JobCategory = "ops"
	JobCategorySales       JobCategory = "sales"
	JobCategoryFinanceHR   JobCategory = "finance_hr"
	JobCategoryExecutive   JobCategory = "executive"
	JobCategoryGeneral     JobCategory = "general"
)

// IsValidJobCategory 校验岗位大类。
func IsValidJobCategory(category JobCategory) bool {
	switch category {
	case JobCategoryEngineering, JobCategoryProduct, JobCategoryDesign,
		JobCategoryOps, JobCategorySales, JobCategoryFinanceHR,
		JobCategoryExecutive, JobCategoryGeneral:
		return true
	default:
		return false
	}
}

// TenantOfficeConfig 存在 tenants.office_config（PG JSONB / SQLite TEXT）。
// 根租户使用 Brand* 字段；部门子租户使用 Zone* 字段。两套字段共存是为了
// 后续扩展时不必再改列，读写时仍由服务层按租户类型校验白名单。
type TenantOfficeConfig struct {
	BrandLogoURL  string `json:"brand_logo_url,omitempty"`
	BrandSlogan   string `json:"brand_slogan,omitempty"`
	AccentColor   string `json:"accent_color,omitempty"`
	ThemePreset   string `json:"theme_preset,omitempty"`
	BrandLogoFile string `json:"brand_logo_file,omitempty"`
	ZoneColor     string `json:"zone_color,omitempty"`
	FloorNo       int    `json:"floor_no,omitempty"`
	SortOrder     int    `json:"sort_order,omitempty"`
	ZoneStyle     string `json:"zone_style,omitempty"`
	Capacity      int    `json:"capacity,omitempty"`
	Description   string `json:"description,omitempty"`
}

// OfficeCompanyBrand 是态势快照中的公司品牌白名单 DTO。
type OfficeCompanyBrand struct {
	Name        string `json:"name" extensions:"x-agent"`
	LogoURL     string `json:"logo_url,omitempty" extensions:"x-agent"`
	Slogan      string `json:"slogan,omitempty" extensions:"x-agent"`
	AccentColor string `json:"accent_color,omitempty" extensions:"x-agent"`
	ThemePreset string `json:"theme_preset,omitempty" extensions:"x-agent"`
}

// OfficeBrandUpdate 是公司品牌配置写入契约；nil 表示保持原值。
type OfficeBrandUpdate struct {
	Name        *string `json:"name"`
	Slogan      *string `json:"slogan"`
	AccentColor *string `json:"accent_color"`
	ThemePreset *string `json:"theme_preset"`
}

// OfficeAISeatCandidate 是部门 AI 工位管理面可见的白名单候选项。
type OfficeAISeatCandidate struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	OfficeSeatEnabled bool   `json:"office_seat_enabled"`
	Enabled           bool   `json:"enabled,omitempty"`
}

// OfficeAISeatOptions 返回目标部门可选的共享智能体与定时自动化。
type OfficeAISeatOptions struct {
	Agents      []OfficeAISeatCandidate `json:"agents"`
	Automations []OfficeAISeatCandidate `json:"automations"`
}

// OfficeQuickSharedAgent 支持管理员在部门 AI 工位面板一键创建并上架部门共享智能体。
type OfficeQuickSharedAgent struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// OfficeAISeatUpdate 是 AI 工位勾选写入契约。
type OfficeAISeatUpdate struct {
	AgentIDs      []string                `json:"agent_ids"`
	AutomationIDs []string                `json:"automation_ids"`
	CreateAgent   *OfficeQuickSharedAgent `json:"create_agent,omitempty"`
}

// OfficeZoneRef 是一个活跃部门分区（或总部专区）的白名单 DTO。
// 0 人空部门也会返回，供多分区场景渲染「整洁待入驻」房间。
type OfficeZoneRef struct {
	TenantID       uint64 `json:"tenant_id" extensions:"x-agent"`
	Name           string `json:"name" extensions:"x-agent"`
	FloorNo        int    `json:"floor_no" extensions:"x-agent"`
	SortOrder      int    `json:"sort_order" extensions:"x-agent"`
	ZoneColor      string `json:"zone_color,omitempty"`
	ZoneStyle      string `json:"zone_style,omitempty"`
	Capacity       int    `json:"capacity,omitempty" extensions:"x-agent"`
	Description    string `json:"description,omitempty" extensions:"x-agent"`
	IsHQ           bool   `json:"is_hq" extensions:"x-agent"`
	TotalMembers   int    `json:"total_members" extensions:"x-agent"`
	WorkingMembers int    `json:"working_members" extensions:"x-agent"`
	AISeatCount    int    `json:"ai_seat_count" extensions:"x-agent"`
}

// OfficeSeatKind 区分人类员工与两类 AI 数字员工。
type OfficeSeatKind string

const (
	OfficeSeatKindHuman        OfficeSeatKind = "human"
	OfficeSeatKindAIAgent      OfficeSeatKind = "ai_agent"
	OfficeSeatKindAIAutomation OfficeSeatKind = "ai_automation"
)

// OfficeOnlineState 是平台自身活跃窗口判定，不采集桌面/设备行为。
type OfficeOnlineState string

const (
	OfficeOnlineWorking OfficeOnlineState = "working"
	OfficeOnlineIdle    OfficeOnlineState = "idle"
	OfficeOnlineOffline OfficeOnlineState = "offline"
)

// DepartmentOfficeUpdate 是公司管理员修改部门名与空间配置的入参。
type DepartmentOfficeUpdate struct {
	Name         *string             `json:"name"`
	OfficeConfig *TenantOfficeConfig `json:"office_config"`
}

// OfficeWeatherSnapshot 任务209/A115：服务端带缓存只读天气快照 DTO。
type OfficeWeatherSnapshot struct {
	TemperatureC    float64 `json:"temperature_c"`
	HumidityPct     float64 `json:"humidity_pct"`
	PrecipitationMm float64 `json:"precipitation_mm"`
	CloudCoverPct   float64 `json:"cloud_cover_pct"`
	WindSpeedKmh    float64 `json:"wind_speed_kmh"`
	WeatherCode     int     `json:"weather_code"`
	SceneWeather    string  `json:"scene_weather"`
	ConditionLabel  string  `json:"condition_label"`
	Source          string  `json:"source"`
	Degraded        bool    `json:"degraded"`
	UpdatedAt       string  `json:"updated_at"`
}

// OfficeAvatarUpdateRequest 任务209/A115：本人自助更新 3D 数字形象请求体。
type OfficeAvatarUpdateRequest struct {
	AvatarVariant string `json:"avatar_variant"`
}

var validOfficeAvatarVariants = map[string]struct{}{
	"":                     {},
	"avatar-01-hoodie":     {},
	"avatar-02-beret":      {},
	"avatar-03-blazer":     {},
	"avatar-04-ponytail":   {},
	"avatar-05-glasses":    {},
	"avatar-06-twinbuns":   {},
	"avatar-07-turtleneck": {},
	"avatar-08-cardigan":   {},
	"avatar-09-street":     {},
	"avatar-10-hanfu":      {},
	"pet:shiba-inu":        {},
	"pet:orange-cat":       {},
	"pet:corgi":            {},
	"pet:red-panda":        {},
	"pet:panda":            {},
	"pet:capybara":         {},
	"pet:husky":            {},
	"pet:lop-rabbit":       {},
	"pet:raccoon":          {},
	"fox":                  {},
	"cat":                  {},
	"corgi":                {},
	"panda":                {},
	"capybara":             {},
	"husky":                {},
	"rabbit":               {},
	"raccoon":              {},
}

// IsValidOfficeAvatarVariant 校验 3D 角色形象标识是否命中封闭白名单（防路径穿越/XSS）。
func IsValidOfficeAvatarVariant(variant string) bool {
	_, ok := validOfficeAvatarVariants[variant]
	return ok
}
