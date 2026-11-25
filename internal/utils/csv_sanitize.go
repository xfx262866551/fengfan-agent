package utils

import "strings"

// SanitizeCSVCell neutralizes Excel/LibreOffice/Google Sheets formula injection
// (DDE/CSV injection) by prepending a single quote (') whenever a cell value
// begins with '=', '+', '-', '@', '\t', or '\r', either directly or after
// leading whitespace characters.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	// Check raw first rune first so leading \t / \r are never stripped before inspection.
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + s
		}
	}
	return s
}
