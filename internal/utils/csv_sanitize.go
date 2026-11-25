package utils

import (
	"strings"
	"unicode"
)

// SanitizeCSVCell neutralizes Excel/LibreOffice/Google Sheets formula injection
// (DDE/CSV injection) by prepending a single quote (') whenever a cell value
// begins with '=', '+', '-', '@', '\t', or '\r', either directly or after
// leading Unicode whitespace characters.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	// Check raw first byte first so leading \t / \r are never stripped before inspection.
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + s
		}
	}
	return s
}
