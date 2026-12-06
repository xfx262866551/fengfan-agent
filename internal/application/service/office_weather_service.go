package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"golang.org/x/sync/singleflight"
)

// OfficeWeatherService 任务209/A115：服务端带 TTL 内存缓存与国内多源回退的只读园区天气服务。
//
// 安全约束：
//  1. 客户端仅能传入有限数值型经纬度（钳制在 [-90,90] × [-180,180] 并按 0.2° 网格归一），
//     绝不接收任何自定义 URL/Host/Path，彻底杜绝 SSRF；
//  2. 上游仅请求固定 HTTPS 气象端点（wttr.in 与 open-meteo.com），单次超时 3.2s；
//  3. 若内外网隔离或上游全不可达，自动降级为基于当前月份与本地时段的真实感季节气象估算，
//     始终返回 HTTP 200 结构化天气快照，消除前端直连超时报错。
type OfficeWeatherService struct {
	mu           sync.Mutex
	sf           singleflight.Group
	cache        map[string]cachedOfficeWeather
	httpClient   *http.Client
	openMeteoURL string
	wttrBaseURL  string
	nowFn        func() time.Time
}

type cachedOfficeWeather struct {
	snapshot  types.OfficeWeatherSnapshot
	expiresAt time.Time
}

const (
	officeWeatherCacheTTL    = 15 * time.Minute
	officeWeatherFallbackTTL = 3 * time.Minute
	officeWeatherMaxEntries  = 64
	defaultOfficeLat         = 31.23
	defaultOfficeLon         = 121.47
)

// NewOfficeWeatherService 构造带默认安全超时客户端的园区天气服务。
func NewOfficeWeatherService() *OfficeWeatherService {
	return &OfficeWeatherService{
		cache:        make(map[string]cachedOfficeWeather),
		httpClient:   &http.Client{Timeout: 3200 * time.Millisecond},
		openMeteoURL: "https://api.open-meteo.com/v1/forecast",
		wttrBaseURL:  "https://wttr.in",
		nowFn:        time.Now,
	}
}

// GetWeather 返回指定经纬度（缺省华东园区）的实时或缓存天气快照。
func (s *OfficeWeatherService) GetWeather(ctx context.Context, lat, lon *float64) types.OfficeWeatherSnapshot {
	useLat := defaultOfficeLat
	useLon := defaultOfficeLon
	if lat != nil && !math.IsNaN(*lat) && !math.IsInf(*lat, 0) {
		useLat = math.Max(-85.0, math.Min(85.0, *lat))
	}
	if lon != nil && !math.IsNaN(*lon) && !math.IsInf(*lon, 0) {
		useLon = math.Max(-180.0, math.Min(180.0, *lon))
	}
	// 按 0.2° 网格取整，防止任意随机小数打穿缓存。
	gridLat := math.Round(useLat*5.0) / 5.0
	gridLon := math.Round(useLon*5.0) / 5.0
	cacheKey := fmt.Sprintf("%.1f,%.1f", gridLat, gridLon)

	now := s.nowFn()
	s.mu.Lock()
	if hit, ok := s.cache[cacheKey]; ok && now.Before(hit.expiresAt) {
		s.mu.Unlock()
		return hit.snapshot
	}
	s.mu.Unlock()

	val, _, _ := s.sf.Do(cacheKey, func() (interface{}, error) {
		checkNow := s.nowFn()
		s.mu.Lock()
		if hit, ok := s.cache[cacheKey]; ok && checkNow.Before(hit.expiresAt) {
			s.mu.Unlock()
			return hit.snapshot, nil
		}
		s.mu.Unlock()

		// 使用脱钩上下文发起上游请求（各自内部仍带 3.2s 硬超时），防止单个客户端刷新断开把全局缓存毒化为降级值。
		fetchCtx := context.WithoutCancel(ctx)
		snap, ok := s.fetchWttrIn(fetchCtx, gridLat, gridLon, checkNow)
		if !ok {
			snap, ok = s.fetchOpenMeteo(fetchCtx, gridLat, gridLon, checkNow)
		}
		ttl := officeWeatherCacheTTL
		if !ok {
			snap = seasonalFallbackWeather(gridLat, checkNow)
			ttl = officeWeatherFallbackTTL
		}

		s.mu.Lock()
		if len(s.cache) >= officeWeatherMaxEntries {
			for k, v := range s.cache {
				if checkNow.After(v.expiresAt) {
					delete(s.cache, k)
				}
			}
			if len(s.cache) >= officeWeatherMaxEntries {
				for k := range s.cache {
					delete(s.cache, k)
					break
				}
			}
		}
		s.cache[cacheKey] = cachedOfficeWeather{
			snapshot:  snap,
			expiresAt: checkNow.Add(ttl),
		}
		s.mu.Unlock()
		return snap, nil
	})
	if typed, ok := val.(types.OfficeWeatherSnapshot); ok {
		return typed
	}
	return seasonalFallbackWeather(gridLat, now)
}

func (s *OfficeWeatherService) fetchWttrIn(
	ctx context.Context, lat, lon float64, now time.Time,
) (types.OfficeWeatherSnapshot, bool) {
	if s.httpClient == nil || s.wttrBaseURL == "" {
		return types.OfficeWeatherSnapshot{}, false
	}
	url := fmt.Sprintf("%s/%.2f,%.2f?format=j1", strings.TrimRight(s.wttrBaseURL, "/"), lat, lon)
	reqCtx, cancel := context.WithTimeout(ctx, 3200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	req.Header.Set("User-Agent", "FengfanOfficeWeather/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return types.OfficeWeatherSnapshot{}, false
	}
	var payload struct {
		CurrentCondition []struct {
			TempC         string `json:"temp_C"`
			Humidity      string `json:"humidity"`
			PrecipMM      string `json:"precipMM"`
			CloudCover    string `json:"cloudcover"`
			WindspeedKmph string `json:"windspeedKmph"`
			WeatherCode   string `json:"weatherCode"`
		} `json:"current_condition"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 128*1024)).Decode(&payload); err != nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	if len(payload.CurrentCondition) == 0 {
		return types.OfficeWeatherSnapshot{}, false
	}
	cur := payload.CurrentCondition[0]
	tempC, err := strconv.ParseFloat(strings.TrimSpace(cur.TempC), 64)
	if err != nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	humidity, _ := strconv.ParseFloat(strings.TrimSpace(cur.Humidity), 64)
	precip, _ := strconv.ParseFloat(strings.TrimSpace(cur.PrecipMM), 64)
	cloud, _ := strconv.ParseFloat(strings.TrimSpace(cur.CloudCover), 64)
	wind, _ := strconv.ParseFloat(strings.TrimSpace(cur.WindspeedKmph), 64)
	rawCode, _ := strconv.Atoi(strings.TrimSpace(cur.WeatherCode))
	wmo := wttrCodeToWMO(rawCode, precip, cloud)
	return buildWeatherSnapshot(tempC, humidity, precip, cloud, wind, wmo, "wttr", false, now), true
}

func (s *OfficeWeatherService) fetchOpenMeteo(
	ctx context.Context, lat, lon float64, now time.Time,
) (types.OfficeWeatherSnapshot, bool) {
	if s.httpClient == nil || s.openMeteoURL == "" {
		return types.OfficeWeatherSnapshot{}, false
	}
	url := fmt.Sprintf(
		"%s?latitude=%.2f&longitude=%.2f&current=temperature_2m,relative_humidity_2m,precipitation,cloud_cover,wind_speed_10m,weather_code&timezone=auto",
		s.openMeteoURL, lat, lon,
	)
	reqCtx, cancel := context.WithTimeout(ctx, 3200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return types.OfficeWeatherSnapshot{}, false
	}
	var payload struct {
		Current *struct {
			Temperature2m      float64 `json:"temperature_2m"`
			RelativeHumidity2m float64 `json:"relative_humidity_2m"`
			Precipitation      float64 `json:"precipitation"`
			CloudCover         float64 `json:"cloud_cover"`
			WindSpeed10m       float64 `json:"wind_speed_10m"`
			WeatherCode        int     `json:"weather_code"`
		} `json:"current"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 64*1024)).Decode(&payload); err != nil || payload.Current == nil {
		return types.OfficeWeatherSnapshot{}, false
	}
	c := payload.Current
	return buildWeatherSnapshot(
		c.Temperature2m, c.RelativeHumidity2m, c.Precipitation, c.CloudCover, c.WindSpeed10m,
		c.WeatherCode, "open-meteo", false, now,
	), true
}

func wttrCodeToWMO(wttrCode int, precip, cloud float64) int {
	switch {
	case wttrCode >= 317 && wttrCode <= 395:
		return 73 // Snow
	case wttrCode == 227 || wttrCode == 230 || wttrCode == 179:
		return 71 // Snow
	case wttrCode >= 263 && wttrCode <= 314, wttrCode >= 353 && wttrCode <= 389, wttrCode == 176:
		return 61 // Rain
	case precip >= 0.4:
		return 61
	case wttrCode == 143 || wttrCode == 248 || wttrCode == 260:
		return 45 // Fog
	case wttrCode == 119 || wttrCode == 122 || cloud >= 70:
		return 3 // Overcast / Cloudy
	case wttrCode == 116 || cloud >= 30:
		return 2 // Partly cloudy
	default:
		return 0 // Clear
	}
}

func mapWMOToOfficeScene(wmo int, windKmh, precip, cloud, tempC float64) (string, string) {
	if (wmo >= 71 && wmo <= 77) || (wmo >= 85 && wmo <= 86) || (precip > 0.2 && tempC <= 0.5) {
		return "snow", "瑞雪"
	}
	if (wmo >= 51 && wmo <= 67) || (wmo >= 80 && wmo <= 82) || (wmo >= 95 && wmo <= 99) || precip >= 0.3 {
		return "rain", "细雨"
	}
	if wmo == 45 || wmo == 48 {
		return "breeze", "薄雾"
	}
	if windKmh >= 20 || cloud >= 68 || wmo == 3 {
		if windKmh >= 20 {
			return "breeze", "微风"
		}
		return "breeze", "多云"
	}
	if wmo == 1 || wmo == 2 || cloud >= 30 {
		return "clear", "少云"
	}
	return "clear", "晴朗"
}

func buildWeatherSnapshot(
	tempC, humidity, precip, cloud, windKmh float64,
	wmo int, source string, degraded bool, now time.Time,
) types.OfficeWeatherSnapshot {
	sceneWeather, label := mapWMOToOfficeScene(wmo, windKmh, precip, cloud, tempC)
	return types.OfficeWeatherSnapshot{
		TemperatureC:    math.Round(tempC*10.0) / 10.0,
		HumidityPct:     math.Max(0, math.Min(100, math.Round(humidity))),
		PrecipitationMm: math.Max(0, math.Round(precip*10.0)/10.0),
		CloudCoverPct:   math.Max(0, math.Min(100, math.Round(cloud))),
		WindSpeedKmh:    math.Max(0, math.Round(windKmh*10.0)/10.0),
		WeatherCode:     wmo,
		SceneWeather:    sceneWeather,
		ConditionLabel:  label,
		Source:          source,
		Degraded:        degraded,
		UpdatedAt:       now.Format(time.RFC3339),
	}
}

func seasonalFallbackWeather(lat float64, now time.Time) types.OfficeWeatherSnapshot {
	month := int(now.Month())
	// 北半球温带月均基准气温
	monthlyBase := [...]float64{6, 8, 13, 18, 23, 27, 31, 30, 26, 20, 14, 8}
	base := monthlyBase[(month-1)%12]
	if lat < 0 {
		base = monthlyBase[(month+5)%12]
	}
	hour := float64(now.Hour()) + float64(now.Minute())/60.0
	diurnal := 3.6 * math.Sin(((hour-9.0)/24.0)*2.0*math.Pi)
	return buildWeatherSnapshot(base+diurnal, 58, 0, 26, 11.5, 1, "seasonal_estimate", true, now)
}

// OfficeAvatarUserStore 任务209/A115：更新用户 3D 形象所需的最小仓储窄接口（interfaces.UserRepository 天然满足）。
type OfficeAvatarUserStore interface {
	GetUserByID(ctx context.Context, id string) (*types.User, error)
	UpdateUser(ctx context.Context, user *types.User) error
}

// OfficeAvatarService 任务209/A115：员工本人自助修改 3D 数字形象偏好并实时广播园区刷新。
type OfficeAvatarService struct {
	users    OfficeAvatarUserStore
	rootRepo CompanyRootTenantResolver
	notifier OfficeOrgChangeNotifier
}

// NewOfficeAvatarService 构造本人自助 3D 形象服务。
func NewOfficeAvatarService(
	users OfficeAvatarUserStore,
	rootRepo CompanyRootTenantResolver,
	notifier OfficeOrgChangeNotifier,
) *OfficeAvatarService {
	return &OfficeAvatarService{
		users:    users,
		rootRepo: rootRepo,
		notifier: notifier,
	}
}

// UpdateSelfAvatar 允许任意已登录活跃用户修改自己的 3D 角色形象（10 款手办 + 8 款萌宠 + 空串自动）。
func (s *OfficeAvatarService) UpdateSelfAvatar(ctx context.Context, userID, variant string) (string, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return "", werrors.NewUnauthorizedError("未登录用户无法修改 3D 形象")
	}
	clean := strings.TrimSpace(variant)
	if !types.IsValidOfficeAvatarVariant(clean) {
		return "", werrors.NewValidationError("所选 3D 形象不在平台内置白名单中")
	}
	if s.users == nil {
		return "", werrors.NewInternalServerError("用户服务未就绪")
	}
	u, err := s.users.GetUserByID(ctx, uid)
	if err != nil || u == nil {
		return "", werrors.NewNotFoundError("未找到当前登录用户")
	}
	if !u.IsActive {
		return "", werrors.NewForbiddenError("账号已停用")
	}
	u.AvatarVariant = clean
	if err := s.users.UpdateUser(ctx, u); err != nil {
		return "", err
	}
	if s.notifier != nil && s.rootRepo != nil {
		if root, rootErr := s.rootRepo.GetCompanyRootTenant(ctx); rootErr == nil && root != nil {
			s.notifier.NotifyOrgChanged(root.ID, "member.avatar_updated:"+uid)
		}
	}
	return clean, nil
}
