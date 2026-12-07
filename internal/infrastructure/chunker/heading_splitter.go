// Package chunker - heading_splitter.go implements Tier 1: Markdown
// heading-aware chunking. Documents with proper heading structure are split
// at heading boundaries and each chunk is prefixed with a breadcrumb of
// active heading context (e.g. "# Chapter 1\n## Section 1.2").
package chunker

import (
	"strings"
	"unicode/utf8"
)

// init wires this implementation into the strategy resolver.
func init() {
	splitByHeadings = splitByHeadingsImpl
}

// headingBoundary marks where a section starts. The first boundary is at
// rune offset 0 (covers any preamble before the first heading), subsequent
// boundaries sit at headings whose level is <= primaryLevel.
type headingBoundary struct {
	runeStart int
	line      string // raw heading line, "" when this is the leading boundary
}

// splitByHeadingsImpl is the Tier-1 implementation. It falls through to the
// legacy splitter when the document has no usable heading structure or when
// the heading split would produce a single section anyway.
//
// profile may be nil; we compute one on demand. When the strategy resolver
// already ran the profiler (auto strategy), the same profile is threaded
// through here so we don't re-scan the entire document.
func splitByHeadingsImpl(text string, cfg SplitterConfig, profile *DocProfile) []Chunk {
	if text == "" {
		return nil
	}
	if profile == nil {
		profile = ProfileDocument(text)
	}
	primaryLevel := profile.DominantHeadingLevel()
	if primaryLevel == 0 {
		return SplitText(text, cfg)
	}

	bounds := findHeadingBoundaries(text, primaryLevel)
	if len(bounds) <= 1 {
		return SplitText(text, cfg)
	}

	runes := []rune(text)
	hierarchy := NewHeadingHierarchy()

	// Pre-walk every heading (not just primary-level) so the hierarchy
	// reflects the full nesting context for each section's start. Beneath
	// Markdown `#` headings we also maintain the 5-level Chinese policy stack
	// (`第X章 / 第X节 / 第X条 / 一、 / （一）|第X款`) so hybrid Markdown+policy docs
	// routed to TierHeading retain clause-level breadcrumbs (P1-13).
	var out []Chunk
	seq := 0

	for i, b := range bounds {
		endRune := len(runes)
		if i+1 < len(bounds) {
			endRune = bounds[i+1].runeStart
		}
		if b.line != "" {
			hierarchy.Observe(b.line)
		}
		// Catch sub-headings that occur between this primary boundary and
		// the next so the hierarchy stays in sync for subsequent sections.
		// We intentionally do this after observing the section header so
		// the breadcrumb reflects the section-leading heading.
		breadcrumb := hierarchy.BreadcrumbWithHashes()
		sectionStart := *hierarchy
		sectionStart.hasChinese = false
		observeSubHeadings(runes[b.runeStart:endRune], primaryLevel, hierarchy)
		hasChineseSub := hierarchy.hasChinese
		hierarchy.hasChinese = false

		sectionRunes := runes[b.runeStart:endRune]
		sectionContent := string(sectionRunes)
		secLen := len(sectionRunes)
		if secLen == 0 {
			continue
		}

		var subBreadcrumbs []sectionBreadcrumb
		singleBC := breadcrumb
		if hasChineseSub {
			subBreadcrumbs = sectionBreadcrumbs(sectionRunes, primaryLevel, sectionStart)
			singleBC = resolveChineseChunkBreadcrumb(sectionRunes, subBreadcrumbs, 0, secLen, 0, breadcrumb)
		}
		bcLen := utf8.RuneCountInString(singleBC)
		// Single-chunk section: emit as-is, breadcrumb tracked separately.
		// The breadcrumb is delivered via Chunk.ContextHeader (not Content)
		// to preserve End-Start == len(Content) invariants relied on by
		// document reconstruction (knowledge.go:2278+).
		if bcLen+2+secLen <= cfg.ChunkSize {
			out = append(out, Chunk{
				Content:       sectionContent,
				ContextHeader: singleBC,
				Seq:           seq,
				Start:         b.runeStart,
				End:           endRune,
			})
			seq++
			continue
		}

		// Section too large: defer to the legacy splitter for inner
		// segmentation. We do NOT shrink the inner ChunkSize budget here
		// because the breadcrumb no longer counts against Content size.
		// Each sub-chunk gets a breadcrumb reflecting the deepest heading
		// active at its start, so deep `###`/`####` or Chinese policy
		// sub-headings inside a long section aren't collapsed.
		if subBreadcrumbs == nil {
			subBreadcrumbs = sectionBreadcrumbs(sectionRunes, primaryLevel, sectionStart)
		}
		subChunks := SplitText(sectionContent, cfg)
		for _, sub := range subChunks {
			subBC := breadcrumbAtOffset(subBreadcrumbs, sub.Start, breadcrumb)
			if hasChineseSub {
				subBC = resolveChineseChunkBreadcrumb(sectionRunes, subBreadcrumbs, sub.Start, sub.End, cfg.ChunkOverlap, subBC)
			}
			out = append(out, Chunk{
				Content:       sub.Content,
				ContextHeader: subBC,
				Seq:           seq,
				Start:         b.runeStart + sub.Start,
				End:           b.runeStart + sub.End,
			})
			seq++
		}
	}

	return coalesceTinyChunks(out, cfg.ChunkSize)
}

// coalesceTinyChunks merges adjacent small chunks under their shared heading
// context so that documents whose primary sections are mostly short (FAQs,
// install logs, change-lists) don't trip the validator's "too many tiny
// chunks" rule and fall through all the way to legacy. The merged breadcrumb
// is the line-prefix shared by both inputs; the original sub-headings remain
// visible because heading_splitter includes the heading line in each
// section's Content.
//
// Safety:
//   - We only merge when cur.End == next.Start. That preserves the
//     End-Start == len([]rune(Content)) invariant that document
//     reconstruction relies on, and naturally skips legacy sub-chunks (which
//     may overlap due to ChunkOverlap).
//   - We stop accumulating once the running chunk reaches the merge target
//     (≈ ChunkSize/2) so we don't aggressively pack chunks beyond what the
//     validator considers comfortable.
func coalesceTinyChunks(in []Chunk, chunkSize int) []Chunk {
	if len(in) <= 1 || chunkSize <= 0 {
		return in
	}
	target := chunkSize / 2
	if target < 200 {
		target = 200
	}

	out := make([]Chunk, 0, len(in))
	cur := in[0]
	curLen := utf8.RuneCountInString(cur.Content)

	for i := 1; i < len(in); i++ {
		next := in[i]
		nextLen := utf8.RuneCountInString(next.Content)
		sharedHeader := commonHeadingPrefix(cur.ContextHeader, next.ContextHeader)
		// Adjacent + still-small + would not blow the size budget → merge.
		if sharedHeader != "" && cur.End == next.Start && curLen < target && curLen+nextLen <= chunkSize {
			cur.Content += next.Content
			cur.ContextHeader = sharedHeader
			cur.End = next.End
			curLen += nextLen
			continue
		}
		out = append(out, cur)
		cur = next
		curLen = nextLen
	}
	out = append(out, cur)

	// Re-sequence — downstream code (knowledge.go) expects Seq to be a dense
	// 0..N-1 range over the returned slice.
	for i := range out {
		out[i].Seq = i
	}
	return out
}

// commonHeadingPrefix returns the longest line-aligned prefix shared by two
// breadcrumb strings. Heading hierarchies are emitted as
// "# Top\n## Section\n### Sub", so a line-by-line comparison is sufficient
// and avoids partial-line truncation that would corrupt the breadcrumb.
func commonHeadingPrefix(a, b string) string {
	if a == b {
		return a
	}
	la := strings.Split(a, "\n")
	lb := strings.Split(b, "\n")
	n := len(la)
	if len(lb) < n {
		n = len(lb)
	}
	common := 0
	var tailChain string
	for i := 0; i < n; i++ {
		if la[i] != lb[i] {
			if !strings.HasPrefix(la[i], "#") && !strings.HasPrefix(lb[i], "#") &&
				strings.Contains(la[i], " > ") && strings.Contains(lb[i], " > ") {
				pa := strings.Split(la[i], " > ")
				pb := strings.Split(lb[i], " > ")
				m := len(pa)
				if len(pb) < m {
					m = len(pb)
				}
				sc := 0
				for k := 0; k < m; k++ {
					if pa[k] != pb[k] {
						break
					}
					sc = k + 1
				}
				if sc > 0 {
					tailChain = strings.Join(pa[:sc], " > ")
				}
			}
			break
		}
		common = i + 1
	}
	if common == 0 && tailChain == "" {
		return ""
	}
	parts := append([]string(nil), la[:common]...)
	if tailChain != "" {
		parts = append(parts, tailChain)
	}
	return strings.Join(parts, "\n")
}

// findHeadingBoundaries returns one boundary at offset 0 plus one per
// Markdown heading at level <= primaryLevel that sits outside fenced code
// blocks. Heading detection is line-oriented — a heading must occupy a
// whole line to be recognized.
func findHeadingBoundaries(text string, primaryLevel int) []headingBoundary {
	runes := []rune(text)
	bounds := []headingBoundary{{runeStart: 0}}
	if len(runes) == 0 {
		return bounds
	}

	pos := 0
	var fence markdownFence
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if code, _ := fence.consume(line); !code {
			m := MarkdownHeadingPattern.FindStringSubmatch(line)
			if m != nil {
				level := len(m[1])
				if level >= 1 && level <= primaryLevel && pos > 0 {
					bounds = append(bounds, headingBoundary{
						runeStart: pos,
						line:      line,
					})
				}
				if level >= 1 && level <= primaryLevel && pos == 0 {
					// First line is a heading — replace the leading boundary
					bounds[0].line = line
				}
			}
		}
		pos += utf8.RuneCountInString(line)
		if i < len(lines)-1 {
			pos++ // account for the \n that strings.Split removed
		}
	}
	return bounds
}

// observeSubHeadings walks the section's lines and feeds every Markdown
// heading deeper than primaryLevel (plus Chinese policy sub-headings) into the
// hierarchy. This keeps the hierarchy state correct for subsequent sections.
func observeSubHeadings(runes []rune, primaryLevel int, h *HeadingHierarchy) {
	if len(runes) == 0 {
		return
	}
	text := string(runes)
	var fence markdownFence
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if code, _ := fence.consume(line); code {
			continue
		}
		if m := MarkdownHeadingPattern.FindStringSubmatch(line); m != nil {
			level := len(m[1])
			if level > primaryLevel {
				h.Observe(line)
			}
			continue
		}
		h.ObserveChinese(line)
	}
}

// sectionBreadcrumb pairs a rune offset within a section with the breadcrumb
// in effect from that offset onward.
type sectionBreadcrumb struct {
	runeStart  int
	breadcrumb string
}

// sectionBreadcrumbs walks a section's deeper sub-headings (level >
// primaryLevel and 5-level Chinese policy sub-headings) and records, for each,
// the rune offset where it takes effect and the resulting breadcrumb.
func sectionBreadcrumbs(sectionRunes []rune, primaryLevel int, seed HeadingHierarchy) []sectionBreadcrumb {
	h := seed
	result := []sectionBreadcrumb{{runeStart: 0, breadcrumb: h.BreadcrumbWithHashes()}}
	pos := 0
	var fence markdownFence
	lines := strings.Split(string(sectionRunes), "\n")
	for i, line := range lines {
		if code, _ := fence.consume(line); !code {
			if m := MarkdownHeadingPattern.FindStringSubmatch(line); m != nil {
				if len(m[1]) > primaryLevel {
					h.Observe(line)
					result = append(result, sectionBreadcrumb{
						runeStart:  pos,
						breadcrumb: h.BreadcrumbWithHashes(),
					})
				}
			} else if h.ObserveChinese(line) {
				result = append(result, sectionBreadcrumb{
					runeStart:  pos,
					breadcrumb: h.BreadcrumbWithHashes(),
				})
			}
		}
		pos += utf8.RuneCountInString(line)
		if i < len(lines)-1 {
			pos++
		}
	}
	return result
}

func isStandaloneHeadingLine(line string) bool {
	if MarkdownHeadingPattern.MatchString(line) {
		return true
	}
	if IsChineseSectionHeading(line) || ChineseChapterPattern.MatchString(line) {
		return promotableHeadingText(line) != ""
	}
	return false
}

// resolveChineseChunkBreadcrumb computes the shared active breadcrumb across
// non-heading body lines in [chunkStart, chunkEnd), ignoring a leading overlap
// tail when post-overlap body lines exist.
func resolveChineseChunkBreadcrumb(
	sectionRunes []rune,
	bcs []sectionBreadcrumb,
	chunkStart, chunkEnd, overlap int,
	fallback string,
) string {
	if chunkStart < 0 {
		chunkStart = 0
	}
	if chunkEnd > len(sectionRunes) {
		chunkEnd = len(sectionRunes)
	}
	if chunkEnd <= chunkStart {
		return fallback
	}

	effectiveMinPos := chunkStart
	if chunkStart > 0 && overlap > 0 && chunkStart+overlap < chunkEnd {
		effectiveMinPos = chunkStart + overlap
	}

	collectShared := func(minPos int) (string, bool) {
		pos := chunkStart
		var fence markdownFence
		shared := ""
		found := false
		lines := strings.Split(string(sectionRunes[chunkStart:chunkEnd]), "\n")
		for i, line := range lines {
			lineLen := utf8.RuneCountInString(line)
			inFence, _ := fence.consume(line)
			trimmed := strings.TrimSpace(line)
			if pos >= minPos && trimmed != "" && (inFence || !isStandaloneHeadingLine(line)) {
				lineBC := breadcrumbAtOffset(bcs, pos, fallback)
				if !found {
					shared = lineBC
					found = true
				} else {
					shared = commonHeadingPrefix(shared, lineBC)
				}
			}
			pos += lineLen
			if i < len(lines)-1 {
				pos++
			}
		}
		return shared, found
	}

	if effectiveMinPos > chunkStart {
		if shared, ok := collectShared(effectiveMinPos); ok && shared != "" {
			return shared
		}
	}
	if shared, ok := collectShared(chunkStart); ok && shared != "" {
		return shared
	}
	return breadcrumbAtOffset(bcs, chunkEnd-1, fallback)
}

// breadcrumbAtOffset returns the breadcrumb in effect at the given rune offset
// — the last entry whose runeStart <= offset. fallback covers the (unreachable
// in practice) empty-slice case.
func breadcrumbAtOffset(bcs []sectionBreadcrumb, offset int, fallback string) string {
	bc := fallback
	for _, e := range bcs {
		if e.runeStart > offset {
			break
		}
		bc = e.breadcrumb
	}
	return bc
}
