package router

import (
	"context"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/logger"
)

// spaContentSecurityPolicy aligns Go Lite static SPA serving with frontend/nginx.conf
// and deploy/{nginx-ssl.conf,Caddyfile}.example so standalone deployments get full CSP protection.
const spaContentSecurityPolicy = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; font-src 'self' data:; connect-src 'self' ws: wss: https:; media-src 'self' blob: data:; worker-src 'self' blob:; frame-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'"

// serveFrontendStatic registers a middleware that serves the frontend SPA
// from the ./web directory if it exists. Must be called BEFORE auth middleware
// so static files are served without authentication.
func serveFrontendStatic(r *gin.Engine) {
	webDir := os.Getenv("WEKNORA_WEB_DIR")
	if webDir == "" {
		webDir = "./web"
	}
	absDir, _ := filepath.Abs(webDir)
	indexPath := filepath.Join(absDir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		return
	}

	logger.Infof(context.Background(), "[Router] Serving frontend static files from %s", absDir)

	fs := http.Dir(absDir)
	fileServer := http.FileServer(fs)

	r.Use(func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
			c.Next()
			return
		}
		// Gin resolves registered routes before middleware; preserve their auth and handlers.
		if c.FullPath() != "" {
			c.Next()
			return
		}
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/health") || strings.HasPrefix(path, "/swagger/") ||
			strings.HasPrefix(path, "/mcp/") || strings.HasPrefix(path, "/r/") || path == "/files" {
			c.Next()
			return
		}
		// Embed pages need the dedicated entry point and the channel CSP set by
		// embedFrameAncestorsMiddleware. Keep the main SPA same-origin only.
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		if strings.HasPrefix(path, "/embed/") {
			if c.Writer.Header().Get("Content-Security-Policy") == "" {
				c.Header("Content-Security-Policy", "frame-ancestors 'none'")
			}
			c.File(filepath.Join(absDir, "embed.html"))
			c.Abort()
			return
		}
		// Clean URL path before joining with absDir so ".." segments cannot probe host files outside webDir.
		cleanPath := pathpkg.Clean("/" + path)
		fullPath := filepath.Join(absDir, filepath.FromSlash(cleanPath))
		rel, relErr := filepath.Rel(absDir, fullPath)
		inWebRoot := relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))

		if cleanPath == "/weknora-widget.js" && inWebRoot {
			if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
				c.Header("Cache-Control", "public, max-age=3600")
				fileServer.ServeHTTP(c.Writer, c.Request)
				c.Abort()
				return
			}
		}

		c.Header("X-Frame-Options", "SAMEORIGIN")
		c.Header("Content-Security-Policy", spaContentSecurityPolicy)
		if inWebRoot {
			if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
				setFrontendCacheHeaders(c.Writer, cleanPath)
				fileServer.ServeHTTP(c.Writer, c.Request)
				c.Abort()
				return
			}
		}
		setFrontendCacheHeaders(c.Writer, "/index.html")
		c.File(indexPath)
		c.Abort()
	})
}

// setFrontendCacheHeaders sets Cache-Control headers for frontend static resources.
// Vite 构建产物中 /assets/* 的文件名带 hash，可长期缓存；其余（index.html、config.js、favicon 等）
// 每次都需 revalidate，避免前端升级后用户看到旧版本。
func setFrontendCacheHeaders(w http.ResponseWriter, path string) {
	if strings.HasPrefix(path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	w.Header().Set("Cache-Control", "no-cache, must-revalidate")
}
