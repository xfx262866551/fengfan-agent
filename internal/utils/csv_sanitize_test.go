package utils

import "testing"

func TestSanitizeCSVCell(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "plain_text", in: "audit.exported", want: "audit.exported"},
		{name: "numeric", in: "12345", want: "12345"},
		{name: "equals_cmd", in: "=CMD('calc')", want: "'=CMD('calc')"},
		{name: "plus_expr", in: "+1+1", want: "'+1+1"},
		{name: "minus_expr", in: "-2+3", want: "'-2+3"},
		{name: "at_sum", in: "@SUM(1+1)", want: "'@SUM(1+1)"},
		{name: "tab_prefix", in: "\t=CMD()", want: "'\t=CMD()"},
		{name: "tab_plain", in: "\tpayload", want: "'\tpayload"},
		{name: "cr_prefix", in: "\r=CMD()", want: "'\r=CMD()"},
		{name: "cr_plain", in: "\rpayload", want: "'\rpayload"},
		{name: "leading_spaces_equals", in: "   =1+1", want: "'   =1+1"},
		{name: "leading_spaces_at", in: "  @SUM(A1:A2)", want: "'  @SUM(A1:A2)"},
		{name: "leading_spaces_plus", in: " +cmd", want: "' +cmd"},
		{name: "leading_spaces_minus", in: " -cmd", want: "' -cmd"},
		{name: "fullwidth_space_equals", in: "\u3000=CMD()", want: "'\u3000=CMD()"},
		{name: "nbsp_space_at", in: "\u00a0@SUM(1)", want: "'\u00a0@SUM(1)"},
		{name: "safe_with_spaces", in: "  hello world", want: "  hello world"},
		{name: "middle_equals_safe", in: "key=value+1", want: "key=value+1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeCSVCell(tc.in); got != tc.want {
				t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
