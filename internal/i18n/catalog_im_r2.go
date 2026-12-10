package i18n

// catalog_im_r2.go – second-pass IM catalog.
//
// All other Chinese literals in internal/im production files are already
// covered by catalog_im.go, catalog_r6.go or the R3–R7 catalogs. What remains
// is the reply text produced by two pieces of IM code:
//
//  1. internal/im/service.go:formatQuotedContext – the quoted-message
//     ("引用回复") context handed to the LLM: per-type labels from
//     nonTextTypeLabel, two context prefixes, and the assembled non-text
//     instruction.
//  2. internal/im/tool_display.go – the "label：「value」" title wrapper used by
//     every tool progress line.
//
// Several entries are catalog-only for now: formatQuotedContext takes no locale
// and imAppendQueryTitle wraps "%s：「%s」" without a localize call. Registering
// the source strings keeps them authoritative and makes wiring a locale later a
// one-line change at each call site (same precedent as catalog_r6.go's think
// headers).

func init() {
	RegisterExact(map[string]string{
		// ── service.go – nonTextTypeLabel values ──────────────────────
		// "图片" → "Image" already lives in catalog_im.go.
		"文件":   "File",
		"视频":   "Video",
		"语音":   "Voice",
		"该类型的": "this type of",

		// ── service.go – quoted-message context prefixes ──────────────
		"以下是用户引用的一条历史消息，仅作为上下文参考：":      "The following is a historical message quoted by the user, provided for context only:",
		"以下是用户引用的你（机器人）之前的回复，仅作为上下文参考：": "The following is your (the bot's) previous reply quoted by the user, provided for context only:",

		// ── service.go – assembled non-text quote instruction ─────────
		// The sentence is built as "用户引用了一条" + label + "消息…" + label +
		// "消息…", so only the finished string is ever looked up. Enumerate the
		// finite label set; the pattern below covers anything else.
		"用户引用了一条图片消息，但你无法查看该内容。请直接告知用户你目前无法处理图片消息，建议用户用文字描述问题。不要猜测该消息的内容。":     "The user quoted an image message, but you cannot view its content. Tell the user directly that you currently cannot process image messages and suggest they describe the issue in text. Do not guess the content of this message.",
		"用户引用了一条文件消息，但你无法查看该内容。请直接告知用户你目前无法处理文件消息，建议用户用文字描述问题。不要猜测该消息的内容。":     "The user quoted a file message, but you cannot view its content. Tell the user directly that you currently cannot process file messages and suggest they describe the issue in text. Do not guess the content of this message.",
		"用户引用了一条视频消息，但你无法查看该内容。请直接告知用户你目前无法处理视频消息，建议用户用文字描述问题。不要猜测该消息的内容。":     "The user quoted a video message, but you cannot view its content. Tell the user directly that you currently cannot process video messages and suggest they describe the issue in text. Do not guess the content of this message.",
		"用户引用了一条语音消息，但你无法查看该内容。请直接告知用户你目前无法处理语音消息，建议用户用文字描述问题。不要猜测该消息的内容。":     "The user quoted a voice message, but you cannot view its content. Tell the user directly that you currently cannot process voice messages and suggest they describe the issue in text. Do not guess the content of this message.",
		"用户引用了一条该类型的消息，但你无法查看该内容。请直接告知用户你目前无法处理该类型的消息，建议用户用文字描述问题。不要猜测该消息的内容。": "The user quoted a message of this type, but you cannot view its content. Tell the user directly that you currently cannot process messages of this type and suggest they describe the issue in text. Do not guess the content of this message.",

		// ── tool_display.go – "label：「value」" title wrapper ─────────
		// Registered as the literal format string (same convention as
		// "正在检索网络：「%s」" in catalog_im.go), so call sites that wrap the
		// Sprintf argument in imL pick them up. The "、" joiner inside
		// imAppendPatternsTitle is part of the wrapped value, not reply text,
		// so it is intentionally left alone.
		"%s：「%s」":   "%s: \"%s\"",
		"%s：「%s%s」": "%s: \"%s%s\"",
	})

	// ── service.go – fallback for an unknown non-text type label ──────
	// Deliberately does not capture the label: it is Chinese and would leak
	// into the English output. The generic sentence keeps information loss at
	// zero while never emitting mixed-language text.
	RegisterPattern(
		`^用户引用了一条.+?消息，但你无法查看该内容。请直接告知用户你目前无法处理.+?消息，建议用户用文字描述问题。不要猜测该消息的内容。$`,
		"The user quoted a message whose type you cannot view. Tell the user directly that you currently cannot process messages of this type and suggest they describe the issue in text. Do not guess the content of this message.",
	)

	// ── service.go – full quoted-context blocks ──────────────────────
	// The bare prefixes above are the standalone strings; these cover the
	// assembled "<prefix>\n<quoted_message>\n…\n</quoted_message>" form,
	// translating only the prefix and preserving the quoted text verbatim.
	RegisterPattern(
		`(?s)^以下是用户引用的一条历史消息，仅作为上下文参考：\n<quoted_message>\n(.*)\n</quoted_message>$`,
		"The following is a historical message quoted by the user, provided for context only:\n<quoted_message>\n$1\n</quoted_message>",
	)
	RegisterPattern(
		`(?s)^以下是用户引用的你（机器人）之前的回复，仅作为上下文参考：\n<quoted_message>\n(.*)\n</quoted_message>$`,
		"The following is your (the bot's) previous reply quoted by the user, provided for context only:\n<quoted_message>\n$1\n</quoted_message>",
	)
}
