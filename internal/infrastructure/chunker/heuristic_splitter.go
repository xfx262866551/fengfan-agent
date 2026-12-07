// Package chunker - heuristic_splitter.go implements Tier 2: boundary-driven
// chunking for documents that lack proper Markdown headings but contain
// recognizable structural cues (page breaks, numbered sections, multilingual
// chapter markers, visual separators, all-caps section titles, page footers).
//
// The algorithm finds all candidate boundary positions, then performs greedy
// bin-packing — accumulating blocks between boundaries into chunks until the
// next block would exceed cfg.ChunkSize. Blocks larger than ChunkSize are
// recursively delegated to the legacy splitter for inner segmentation.
package chunker

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

func init() {
	splitByHeuristics = splitByHeuristicsImpl
}

// boundary marks a candidate split point in the document.
type boundary struct {
	runeStart    int // rune offset where the next chunk should start
	priority     int
	headingLevel int    // 1 = major chapter/section, 2 = clause/sub-section, 0 = non-heading
	headingText  string // trimmed heading text (capped for ContextHeader breadcrumbs)
}

var (
	chineseChapterPrefixRe      = regexp.MustCompile(`^(第[ \t]*[一二三四五六七八九十百千零〇0-9]+[ \t]*(?:章|部分|篇))`)
	chineseSubSectionRe         = regexp.MustCompile(`^(第[ \t]*[一二三四五六七八九十百千零〇0-9]+[ \t]*(?:节|節))`)
	chineseClausePrefixRe       = regexp.MustCompile(`^(第[ \t]*[一二三四五六七八九十百千零〇0-9]+[ \t]*(?:条|條))`)
	chineseSubClausePrefixRe    = regexp.MustCompile(`^(第[ \t]*[一二三四五六七八九十百千零〇0-9]+[ \t]*款)`)
	chineseMajorOutlinePrefixRe = regexp.MustCompile(`^([一二三四五六七八九十百千]+[、.])`)
	chineseMinorOutlinePrefixRe = regexp.MustCompile(`^([（(][一二三四五六七八九十百千0-9]+[）)])`)
)

const maxPromotedHeadingRunes = 50

func classifyChapterHeading(line string) (int, string) {
	trimmed := strings.TrimSpace(line)
	text := promotableHeadingText(line)
	if IsChineseSectionHeading(line) {
		if strings.HasPrefix(trimmed, "（") || strings.HasPrefix(trimmed, "(") {
			if text != "" {
				return 5, text
			}
			if m := chineseMinorOutlinePrefixRe.FindStringSubmatch(trimmed); len(m) >= 2 {
				return 5, m[1]
			}
			return 5, ""
		}
		if text != "" {
			return 4, text
		}
		if m := chineseMajorOutlinePrefixRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			return 4, m[1]
		}
		return 4, ""
	}
	if ChineseChapterPattern.MatchString(line) {
		if m := chineseSubClausePrefixRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			subClauseTag := strings.Join(strings.Fields(m[1]), "")
			if text != "" {
				return 5, text
			}
			return 5, subClauseTag
		}
		if m := chineseClausePrefixRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			// 提取内联条款号（如“第十二条 单笔采购预算在...” -> “第十二条”），避免因句号被丢弃导致长条款跨块丢失条号面包屑
			clauseTag := strings.Join(strings.Fields(m[1]), "")
			if text != "" {
				return 3, text
			}
			return 3, clauseTag
		}
		if m := chineseSubSectionRe.FindStringSubmatch(trimmed); len(m) >= 2 {
			if text != "" {
				return 2, text
			}
			return 2, strings.Join(strings.Fields(m[1]), "")
		}
		if m := chineseChapterPrefixRe.FindStringSubmatch(trimmed); len(m) >= 2 && text == "" {
			return 1, strings.Join(strings.Fields(m[1]), "")
		}
	}
	return 1, text
}

func heuristicChapterPatterns(langs []string) []*regexp.Regexp {
	patterns := ChapterPatternsForLangs(langs)
	if len(langs) == 0 {
		return append(patterns, ChineseSectionHeadingPattern)
	}
	hasKnown := false
	hasChinese := false
	for _, l := range langs {
		switch l {
		case LangChinese:
			hasKnown = true
			hasChinese = true
		case LangGerman, LangEnglish:
			hasKnown = true
		}
	}
	if hasChinese || !hasKnown {
		patterns = append(patterns, ChineseSectionHeadingPattern)
	}
	return patterns
}

// promotableHeadingText returns the trimmed heading when it is concise (<= 50 runes)
// and contains no sentence-ending punctuation; otherwise empty so body sentences are
// never promoted into ContextHeader breadcrumbs.
func promotableHeadingText(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxPromotedHeadingRunes {
		return ""
	}
	if strings.ContainsAny(trimmed, "。！？；!?;") {
		return ""
	}
	return trimmed
}

func heuristicContextHeaderAt(bounds []boundary, chunkStart int) string {
	var h1, h2, h3, h4, h5 string
	for _, b := range bounds {
		if b.runeStart > chunkStart {
			break
		}
		if b.headingLevel <= 0 || b.headingText == "" {
			continue
		}
		switch b.headingLevel {
		case 1:
			h1 = b.headingText
			h2, h3, h4, h5 = "", "", "", ""
		case 2:
			h2 = b.headingText
			h3, h4, h5 = "", "", ""
		case 3:
			h3 = b.headingText
			h4, h5 = "", ""
		case 4:
			h4 = b.headingText
			h5 = ""
		case 5:
			h5 = b.headingText
		}
	}
	parts := make([]string, 0, 5)
	for _, p := range []string{h1, h2, h3, h4, h5} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " > ")
}

// splitByHeuristicsImpl is the Tier-2 implementation. Falls through to the
// legacy splitter when no heuristic boundaries are found.
//
// profile is currently unused (this tier scans for boundaries directly) but
// is accepted to keep the splitByHeadings / splitByHeuristics signatures
// uniform — see strategy.runTier.
func splitByHeuristicsImpl(text string, cfg SplitterConfig, _ *DocProfile) []Chunk {
	if text == "" {
		return nil
	}
	runes := []rune(text)
	totalRunes := len(runes)
	if totalRunes <= cfg.ChunkSize {
		chunks := SplitText(text, cfg)
		if bounds := findHeuristicBoundaries(text, cfg.Languages); len(bounds) > 0 {
			for i := range chunks {
				chunks[i].ContextHeader = heuristicContextHeaderAt(bounds, chunks[i].Start)
			}
		}
		return chunks
	}

	bounds := findHeuristicBoundaries(text, cfg.Languages)
	// Drop any boundary that falls strictly inside a protected region (table,
	// fenced code block, LaTeX block, etc.) — splitting there would cut
	// through atomic content. Boundaries on a span edge are kept since they
	// align with the protected region start/end.
	if prot := protectedSpansRune(text, protectedSpans(text)); len(prot) > 0 {
		bounds = dropBoundsInsideSpans(bounds, prot)
	}
	if len(bounds) == 0 {
		return SplitText(text, cfg)
	}

	// Append a sentinel at end-of-document so the bin-packer can flush.
	bounds = append(bounds, boundary{runeStart: totalRunes})
	// Always start with a boundary at offset 0 if not already there.
	if bounds[0].runeStart != 0 {
		bounds = append([]boundary{{runeStart: 0}}, bounds...)
	}

	// Greedy bin-packing.
	var out []Chunk
	seq := 0
	chunkStart := bounds[0].runeStart
	curEnd := chunkStart
	minChunkSize := cfg.ChunkSize / 4
	if minChunkSize < 50 {
		minChunkSize = 50
	}

	for i := 1; i < len(bounds); i++ {
		nextEnd := bounds[i].runeStart
		blockLen := nextEnd - curEnd

		if blockLen > cfg.ChunkSize {
			// The block between the previous and this boundary is itself too
			// large to fit in any chunk. Flush current accumulation, then
			// recursively chunk the oversize block via the legacy splitter.
			if curEnd-chunkStart > 0 {
				out = appendChunk(out, runes, chunkStart, curEnd, &seq, bounds)
				chunkStart = curEnd
			}
			out = appendOversizeBlock(out, runes, curEnd, nextEnd, cfg, &seq, bounds)
			curEnd = nextEnd
			chunkStart = nextEnd
			continue
		}

		// Would adding this block exceed the budget?
		accumulated := nextEnd - chunkStart
		if accumulated > cfg.ChunkSize && curEnd-chunkStart >= minChunkSize {
			// Flush accumulated content as a chunk, restart at curEnd.
			out = appendChunk(out, runes, chunkStart, curEnd, &seq, bounds)
			// Snap overlap start to the nearest semantic boundary or line
			// break instead of slicing mid-line / mid-word.
			chunkStart = applyOverlapAligned(runes, curEnd, cfg.ChunkOverlap, bounds)
		}
		curEnd = nextEnd
	}

	// Flush remaining content.
	if curEnd > chunkStart {
		out = appendChunk(out, runes, chunkStart, curEnd, &seq, bounds)
	}
	return out
}

// findHeuristicBoundaries scans text and returns boundary positions in
// ascending order. Lower-priority duplicates at the same offset are dropped.
func findHeuristicBoundaries(text string, langs []string) []boundary {
	var bounds []boundary

	// Form feeds — strongest single-character boundary.
	for _, idx := range allRuneIndices(text, "\f") {
		bounds = append(bounds, boundary{runeStart: idx, priority: PrioFormFeed})
	}

	// Per-line patterns walk the text once, line by line.
	lines := strings.Split(text, "\n")
	chapterPatterns := heuristicChapterPatterns(langs)
	pos := 0
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		} else if !inFence {
			runeStart := pos
			added := false
			if m := MarkdownHeadingPattern.FindStringSubmatch(line); m != nil {
				inner := strings.TrimSpace(m[2])
				lvl := len(m[1])
				if lvl > 5 {
					lvl = 5
				}
				hText := promotableHeadingText(inner)
				if IsChineseSectionHeading(inner) || ChineseChapterPattern.MatchString(inner) {
					lvl, hText = classifyChapterHeading(inner)
				}
				bounds = append(bounds, boundary{
					runeStart:    runeStart,
					priority:     PrioChapterMarker,
					headingLevel: lvl,
					headingText:  hText,
				})
				added = true
			}
			for _, pat := range chapterPatterns {
				if added {
					break
				}
				if pat == ChineseSectionHeadingPattern {
					if IsChineseSectionHeading(line) {
						lvl, hText := classifyChapterHeading(line)
						bounds = append(bounds, boundary{
							runeStart:    runeStart,
							priority:     PrioChapterMarker,
							headingLevel: lvl,
							headingText:  hText,
						})
						added = true
						break
					}
					continue
				}
				if pat.MatchString(line) {
					lvl, hText := classifyChapterHeading(line)
					bounds = append(bounds, boundary{
						runeStart:    runeStart,
						priority:     PrioChapterMarker,
						headingLevel: lvl,
						headingText:  hText,
					})
					added = true
					break
				}
			}
			if !added && NumberedSectionPattern.MatchString(line) {
				bounds = append(bounds, boundary{
					runeStart:    runeStart,
					priority:     PrioNumberedHead,
					headingLevel: 2,
					headingText:  promotableHeadingText(line),
				})
				added = true
			}
			if !added && AllCapsHeadingPattern.MatchString(line) {
				bounds = append(bounds, boundary{
					runeStart:    runeStart,
					priority:     PrioAllCapsHeading,
					headingLevel: 1,
					headingText:  promotableHeadingText(line),
				})
				added = true
			}
			if !added && VisualSeparatorPattern.MatchString(line) {
				bounds = append(bounds, boundary{runeStart: runeStart, priority: PrioVisualSep})
				added = true
			}
			if !added && PageFooterPattern.MatchString(line) {
				bounds = append(bounds, boundary{runeStart: runeStart, priority: PrioPageFooter})
			}
		}
		pos += utf8.RuneCountInString(line)
		if i < len(lines)-1 {
			pos++ // \n
		}
	}

	// Excessive blank blocks (\n{3,}). Match at the *start* of the run so we
	// drop into the next paragraph cleanly.
	for _, idx := range ExcessiveBlanksPattern.FindAllStringIndex(text, -1) {
		runeStart := utf8.RuneCountInString(text[:idx[1]])
		bounds = append(bounds, boundary{runeStart: runeStart, priority: PrioBlankBlock})
	}

	if len(bounds) == 0 {
		return nil
	}

	// Sort by position; drop near-duplicate offsets keeping the highest priority.
	sort.Slice(bounds, func(i, j int) bool {
		if bounds[i].runeStart != bounds[j].runeStart {
			return bounds[i].runeStart < bounds[j].runeStart
		}
		return bounds[i].priority > bounds[j].priority
	})
	deduped := bounds[:0]
	prev := -1
	for _, b := range bounds {
		if b.runeStart != prev {
			deduped = append(deduped, b)
			prev = b.runeStart
		}
	}
	return deduped
}

// dropBoundsInsideSpans returns bounds with entries that fall strictly
// inside any of the (rune-offset) protected spans removed. Bounds at a
// span's start or end are kept — they align with the span edge and don't
// split protected content. spans must be sorted by start.
func dropBoundsInsideSpans(bounds []boundary, spans []span) []boundary {
	if len(spans) == 0 {
		return bounds
	}
	out := bounds[:0]
boundLoop:
	for _, b := range bounds {
		for _, s := range spans {
			if s.start >= b.runeStart {
				break // remaining spans start at or after b — can't contain b
			}
			if b.runeStart < s.end {
				continue boundLoop
			}
		}
		out = append(out, b)
	}
	return out
}

// allRuneIndices returns every rune offset where needle starts in text.
// Only used for single-rune needles like form-feed.
func allRuneIndices(text, needle string) []int {
	var out []int
	if needle == "" {
		return out
	}
	pos := 0
	for _, r := range text {
		if string(r) == needle {
			out = append(out, pos)
		}
		pos++
	}
	return out
}

// appendChunk slices runes[start:end] into a Chunk and appends it to out.
// Pure-whitespace slices are skipped (boundary clustering can occasionally
// produce them). The Content stored is the raw slice — Start/End rune
// offsets must match utf8.RuneCountInString(Content) for downstream
// reconstruction code; whitespace stripping for embedding happens in
// Chunk.EmbeddingContent.
func appendChunk(out []Chunk, runes []rune, start, end int, seq *int, bounds []boundary) []Chunk {
	if end <= start {
		return out
	}
	raw := string(runes[start:end])
	if strings.TrimSpace(raw) == "" {
		return out
	}
	c := Chunk{
		Content:       raw,
		ContextHeader: heuristicContextHeaderAt(bounds, start),
		Seq:           *seq,
		Start:         start,
		End:           end,
	}
	*seq++
	return append(out, c)
}

// appendOversizeBlock recursively chunks a region that is itself larger than
// cfg.ChunkSize, using the legacy splitter so internal length budgets and
// protected patterns are still respected.
func appendOversizeBlock(out []Chunk, runes []rune, start, end int, cfg SplitterConfig, seq *int, bounds []boundary) []Chunk {
	if end <= start {
		return out
	}
	subText := string(runes[start:end])
	subs := SplitText(subText, cfg)
	for _, s := range subs {
		absStart := start + s.Start
		out = append(out, Chunk{
			Content:       s.Content,
			ContextHeader: heuristicContextHeaderAt(bounds, absStart),
			Seq:           *seq,
			Start:         absStart,
			End:           start + s.End,
		})
		*seq++
	}
	return out
}

// applyOverlapAligned returns the rune offset where the next chunk should
// start. The target is `curEnd - overlap`, but we snap to the nearest
// preceding boundary (within 2x overlap) or, failing that, the previous
// newline so chunks don't begin mid-line / mid-word. Falls back to the raw
// target only if neither option is available.
//
// curEnd itself is always a boundary (the bin-packer flushes at boundary
// positions), so we exclude it from the search — picking it would yield
// zero overlap, defeating the purpose of this function.
func applyOverlapAligned(runes []rune, curEnd, overlap int, bounds []boundary) int {
	if overlap <= 0 {
		return curEnd
	}
	target := curEnd - overlap
	if target < 0 {
		target = 0
	}
	// Allowed search window: [curEnd - 2*overlap, curEnd)
	windowStart := curEnd - 2*overlap
	if windowStart < 0 {
		windowStart = 0
	}

	// Prefer a semantic boundary strictly inside the window.
	bestBound := -1
	for _, b := range bounds {
		if b.runeStart >= windowStart && b.runeStart < curEnd && b.runeStart > bestBound {
			bestBound = b.runeStart
		}
	}
	if bestBound >= 0 {
		return bestBound
	}

	// Fallback: scan backwards from `target` to the previous newline, but
	// not past windowStart so we keep the overlap roughly the right size.
	for i := target; i > windowStart && i < len(runes); i-- {
		if runes[i] == '\n' {
			return i + 1
		}
	}
	return target
}
