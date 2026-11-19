//go:build ignore

// 打开一个页面并把 console / pageerror 打印出来 —— 排查 SPA 白屏用。
// 用法: go run scripts/probe_console.go <loopbackCDPEndpoint> <url> <waitSeconds>
//
// 安全约束: 本工具只用于本地调试，两个入参都必须指向回环地址且为 http(s)；
// 任何其他目标一律拒绝，避免被当作 SSRF 跳板。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
)

// requireLoopback 校验目标只指向本机回环，并返回规范化后的 URL。
func requireLoopback(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ws" && u.Scheme != "wss" {
		return "", fmt.Errorf("refusing scheme %q", u.Scheme)
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return "", fmt.Errorf("refusing non-loopback host %q", u.Hostname())
	}
	return u.String(), nil
}

func newTarget(endpoint, pageURL string) (string, error) {
	if _, err := requireLoopback(endpoint); err != nil {
		return "", err
	}
	target, err := requireLoopback(endpoint + "/json/new?" + url.QueryEscape(pageURL))
	if err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPut, target, nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s: %s", resp.Status, string(body))
	}
	var t struct {
		ID                   string `json:"id"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &t); err != nil {
		return "", err
	}
	return t.WebSocketDebuggerURL, nil
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: probe_console <loopbackCDP> <loopbackURL> <waitSeconds>")
		os.Exit(2)
	}
	endpoint := os.Args[1]
	pageURL, err := requireLoopback(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "rejected:", err)
		os.Exit(2)
	}
	wait, _ := strconv.Atoi(os.Args[3])

	wsURL, err := newTarget(endpoint, pageURL)
	if err != nil {
		panic(err)
	}
	if _, err := requireLoopback(wsURL); err != nil {
		fmt.Fprintln(os.Stderr, "rejected ws target:", err)
		os.Exit(2)
	}
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		panic(err)
	}
	defer ws.Close()

	send := func(id int, method string, params any) error {
		m := map[string]any{"id": id, "method": method}
		if params != nil {
			m["params"] = params
		}
		return ws.WriteJSON(m)
	}
	_ = send(1, "Runtime.enable", nil)
	_ = send(2, "Log.enable", nil)
	_ = send(3, "Page.enable", nil)
	_ = send(4, "Page.navigate", map[string]any{"url": pageURL})

	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	for time.Now().Before(deadline) {
		_ = ws.SetReadDeadline(deadline)
		_, data, readErr := ws.ReadMessage()
		if readErr != nil {
			break
		}
		var m struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Method {
		case "Runtime.consoleAPICalled":
			var p struct {
				Type string `json:"type"`
				Args []struct {
					Value any    `json:"value"`
					Desc  string `json:"description"`
				} `json:"args"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				text := ""
				for _, a := range p.Args {
					if a.Value != nil {
						text += fmt.Sprintf("%v ", a.Value)
					} else {
						text += a.Desc + " "
					}
				}
				fmt.Printf("[console.%s] %s\n", p.Type, text)
			}
		case "Runtime.exceptionThrown":
			var p struct {
				ExceptionDetails struct {
					Text      string `json:"text"`
					Exception struct {
						Description string `json:"description"`
					} `json:"exception"`
				} `json:"exceptionDetails"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				fmt.Printf("[exception] %s %s\n",
					p.ExceptionDetails.Text, p.ExceptionDetails.Exception.Description)
			}
		case "Log.entryAdded":
			var p struct {
				Entry struct {
					Level string `json:"level"`
					Text  string `json:"text"`
					URL   string `json:"url"`
				} `json:"entry"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				fmt.Printf("[log.%s] %s (%s)\n", p.Entry.Level, p.Entry.Text, p.Entry.URL)
			}
		}
	}
	fmt.Println("--- done ---")

	_ = send(5, "Runtime.evaluate", map[string]any{
		"expression":    "JSON.stringify({title:document.title,bodyLen:document.body?document.body.innerHTML.length:0,appLen:document.querySelector('#app')?document.querySelector('#app').innerHTML.length:-1,url:location.href})",
		"returnByValue": true,
	})
	_ = ws.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		_, data, readErr := ws.ReadMessage()
		if readErr != nil {
			break
		}
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			} `json:"result"`
		}
		if json.Unmarshal(data, &m) == nil && m.ID == 5 {
			fmt.Println("DOM:", m.Result.Result.Value)
			break
		}
	}

	// 再取一段实际 HTML，判断是"没渲染"还是"渲染了但不可见"。
	_ = send(6, "Runtime.evaluate", map[string]any{
		"expression":    "(document.querySelector('#app')||document.body).innerHTML.slice(0,900)",
		"returnByValue": true,
	})
	_ = ws.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		_, data, readErr := ws.ReadMessage()
		if readErr != nil {
			break
		}
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			} `json:"result"`
		}
		if json.Unmarshal(data, &m) == nil && m.ID == 6 {
			fmt.Println("HTML:", m.Result.Result.Value)
			break
		}
	}

	// 计算实际可见元素数量：能区分"DOM 有内容但被 CSS 隐藏/尺寸为 0"
	// 与"根本没挂载"。
	_ = send(7, "Runtime.evaluate", map[string]any{
		"expression": `JSON.stringify((()=>{
			const all=[...document.querySelectorAll('body *')];
			const visible=all.filter(e=>{const r=e.getBoundingClientRect();return r.width>0&&r.height>0});
			const app=document.querySelector('#app');
			const cs=app?getComputedStyle(app):null;
			return {total:all.length,visible:visible.length,
				appDisplay:cs?cs.display:null,appOpacity:cs?cs.opacity:null,
				appRect:app?JSON.stringify(app.getBoundingClientRect()):null};
		})())`,
		"returnByValue": true,
	})
	_ = ws.SetReadDeadline(time.Now().Add(8 * time.Second))
	for {
		_, data, readErr := ws.ReadMessage()
		if readErr != nil {
			break
		}
		var m struct {
			ID     int `json:"id"`
			Result struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			} `json:"result"`
		}
		if json.Unmarshal(data, &m) == nil && m.ID == 7 {
			fmt.Println("VISIBLE:", m.Result.Result.Value)
			break
		}
	}
}
