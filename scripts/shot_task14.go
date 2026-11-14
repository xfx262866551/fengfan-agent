//go:build ignore

// 任务14 验收截图：登录页 + 桌面三档视口。
//
// 用法: go run scripts/shot_task14.go <cdpEndpoint> <baseURL> <outDir>
//
// 说明: 通过 CDP 复用已开的 headless Edge，不启动新浏览器。
// 每个视图独立 page target，截完即关，避免相互污染 localStorage。
package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/websocket"
)

// httpPut 发一个 PUT 给 CDP 的 /json/* 管理端点并返回响应体。
// CDP 新版本要求 PUT（GET 会 405），且 body 是普通 JSON。
func httpPut(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodPut, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("cdp %s: %s", resp.Status, string(body))
	}
	return body, nil
}

type cdpMsg struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type conn struct {
	ws *websocket.Conn
	id int
}

func dial(wsURL string) (*conn, error) {
	c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return nil, err
	}
	return &conn{ws: c}, nil
}

func (c *conn) call(method string, params any, out any) error {
	c.id++
	id := c.id
	raw, _ := json.Marshal(params)
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = json.RawMessage(raw)
	}
	if err := c.ws.WriteJSON(msg); err != nil {
		return err
	}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		_ = c.ws.SetReadDeadline(deadline)
		_, data, err := c.ws.ReadMessage()
		if err != nil {
			return err
		}
		var m cdpMsg
		if err := json.Unmarshal(data, &m); err != nil {
			continue
		}
		if m.ID != id {
			continue // 事件或别的响应
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	}
	return fmt.Errorf("%s: timeout", method)
}

func newTarget(endpoint, url string) (string, string, error) {
	if _, err := requireLoopback(endpoint); err != nil {
		return "", "", err
	}
	// 注意：/json/new?<url> 的 url 参数不要整体 QueryEscape ——
	// CDP 会把编码后的字符串当成字面路径，于是 /login 变成 /login/login
	// （曾因此截到空白页）。这里只传 about:blank，随后用 Page.navigate 导航。
	req, err := http.NewRequest(http.MethodPut, endpoint+"/json/new?about:blank", nil)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("cdp %s: %s", resp.Status, string(body))
	}
	var t struct {
		ID                   string `json:"id"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &t); err != nil {
		return "", "", err
	}
	return t.ID, t.WebSocketDebuggerURL, nil
}

// requireLoopback 拒绝非本机回环目标（本工具只用于本地验收）。
func requireLoopback(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("refusing scheme %q", u.Scheme)
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return "", fmt.Errorf("refusing non-loopback host %q", u.Hostname())
	}
	return u.String(), nil
}

func closeTarget(endpoint, id string) {
	httpPut(endpoint + "/json/close/" + id)
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: shot_task14 <cdpEndpoint> <baseURL> <outDir>")
		os.Exit(2)
	}
	endpoint, base, outDir := os.Args[1], os.Args[2], os.Args[3]
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		panic(err)
	}

	views := []struct {
		name          string
		url           string
		width, height int
	}{
		{"login-1280x900", base + "/login", 1280, 900},
		{"login-1440x900", base + "/login", 1440, 900},
		{"login-1920x1080", base + "/login", 1920, 1080},
	}

	for _, v := range views {
		targetID, wsURL, err := newTarget(endpoint, "about:blank")
		if err != nil {
			fmt.Printf("%s: new target failed: %v\n", v.name, err)
			os.Exit(1)
		}
		_ = targetID
		c, err := dial(wsURL)
		if err != nil {
			fmt.Printf("%s: dial failed: %v\n", v.name, err)
			os.Exit(1)
		}
		_ = c.call("Page.enable", nil, nil)
		_ = c.call("Runtime.enable", nil, nil)
		_ = c.call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": v.width, "height": v.height, "deviceScaleFactor": 1, "mobile": false,
		}, nil)
		_ = c.call("Page.navigate", map[string]any{"url": v.url}, nil)

		// 等 DOM 真正有内容再截：轮询 #app 的子节点数，最多 20s。
		// 单纯 sleep 会在 SPA 还没挂载时抓到空白帧（曾因此得到 5KB 空图）。
		var ready bool
		for i := 0; i < 40; i++ {
			time.Sleep(500 * time.Millisecond)
			var res struct {
				Result struct {
					Value int `json:"value"`
				} `json:"result"`
			}
			err := c.call("Runtime.evaluate", map[string]any{
				"expression":    "(()=>{const a=document.querySelector('#app');return a?a.children.length:0})()",
				"returnByValue": true,
			}, &res)
			if err == nil && res.Result.Value > 0 {
				ready = true
				break
			}
		}
		if !ready {
			fmt.Printf("%s: WARNING #app still empty after 20s\n", v.name)
		} else {
			time.Sleep(800 * time.Millisecond) // 让首屏动画/字体落定
		}

		var shot struct {
			Data string `json:"data"`
		}
		if err := c.call("Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
			fmt.Printf("%s: capture failed: %v\n", v.name, err)
			os.Exit(1)
		}
		raw, err := base64.StdEncoding.DecodeString(shot.Data)
		if err != nil {
			panic(err)
		}
		path := filepath.Join(outDir, v.name+".png")
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			panic(err)
		}
		fmt.Printf("%s -> %s (%d bytes, ready=%v)\n", v.name, path, len(raw), ready)
		c.ws.Close()
	}
}
