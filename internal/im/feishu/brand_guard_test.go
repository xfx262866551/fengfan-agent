package feishu

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The streaming card title is the product name users see on every IM answer.
func TestBuildStreamingCardJSON_TitleUsesBrandName(t *testing.T) {
	cases := []struct {
		region Region
		want   string
	}{
		{RegionFeishu, "风帆"},
		{RegionLark, "Fengfan"},
	}
	for _, tc := range cases {
		raw := buildStreamingCardJSON(tc.region)
		var card struct {
			Header struct {
				Title struct {
					Content string `json:"content"`
				} `json:"title"`
			} `json:"header"`
		}
		if err := json.Unmarshal([]byte(raw), &card); err != nil {
			t.Fatalf("%s card is not valid JSON: %v", tc.region.Label, err)
		}
		if card.Header.Title.Content != tc.want {
			t.Errorf("%s card title = %q, want %q", tc.region.Label, card.Header.Title.Content, tc.want)
		}
		if strings.Contains(raw, "WeKnora") {
			t.Errorf("%s card JSON still mentions WeKnora: %s", tc.region.Label, raw)
		}
	}
}

// allowedBrandFragments are WeKnora mentions that must stay: the Tencent-hosted
// WeKnora Cloud service and the upstream module path.
var allowedBrandFragments = []string{
	"github.com/Tencent/WeKnora",
	"Tencent/WeKnora",
	"WeKnora Cloud",
	"WeKnoraCloud",
}

// Non-test Go string literals under internal/im and internal/i18n are the text
// IM users and models see. Product self-references must say 风帆/Fengfan.
func TestIMAndI18nLiteralsDoNotMentionWeKnora(t *testing.T) {
	// The test runs from internal/im/feishu.
	roots := []string{"..", filepath.Join("..", "..", "i18n")}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			imports := map[*ast.BasicLit]bool{}
			for _, spec := range file.Imports {
				imports[spec.Path] = true
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING || imports[lit] {
					return true
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					value = lit.Value
				}
				for _, allowed := range allowedBrandFragments {
					value = strings.ReplaceAll(value, allowed, "")
				}
				if strings.Contains(value, "WeKnora") {
					t.Errorf("%s: string literal mentions WeKnora; use 风帆/Fengfan: %s",
						fset.Position(lit.Pos()), lit.Value)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}
