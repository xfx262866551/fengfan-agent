package i18n

func init() {
	RegisterExact(map[string]string{
		// ── approvalcard/card.go – approval card fields ───────────────
		"待审批事项":          "Pending Approval",
		"- 申请人：%s\n":     "- Applicant: %s\n",
		"- 说明：%s\n":      "- Description: %s\n",
		"- 申请单号：%s\n":    "- Request ID: %s\n",

		// ── think.go – IM thinking headers (catalog-only; wrapping
		//    needs cross-platform refactor, see think.go:186-190) ──────
		"> 💭 **思考**\n": "> 💭 **Thought**\n",
	})
}
