package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

const (
	sgrItalic = "\x1b[3m"
	sgrStrike = "\x1b[9m"
)

// renderMarkdown formats an agent Markdown message into terminal-ready wrapped lines
// fitting strictly within width cells. It supports GFM pipe tables (with Unicode box
// borders and cell wrapping), fenced code blocks (including unclosed streaming fences),
// headings, bullet/numbered/checkbox lists, blockquotes, horizontal rules, and inline
// bold, italic, strikethrough, inline code, and links. Raw text is always sanitized first.
func renderMarkdown(raw string, width int, styled bool) []string {
	if width <= 0 {
		width = 80
	}
	clean := sanitize(raw)
	src := strings.Split(clean, "\n")
	var out []string

	for i := 0; i < len(src); {
		line := src[i]
		trimmed := strings.TrimSpace(line)

		// 1. Fenced code block (``` or ~~~), tolerant of unclosed streaming fences.
		if fence, lang, ok := parseFenceOpen(trimmed); ok {
			var codeLines []string
			i++
			closed := false
			for i < len(src) {
				if isFenceClose(strings.TrimSpace(src[i]), fence) {
					closed = true
					i++
					break
				}
				codeLines = append(codeLines, src[i])
				i++
			}
			out = append(out, renderCodeBlock(lang, codeLines, width, styled, closed)...)
			continue
		}

		// 2. GFM pipe table: header row + separator row (`|---|---|`) + 0..N body rows.
		if i+1 < len(src) && isTableRow(line) && isTableSeparator(src[i+1]) {
			header := parseTableCells(line)
			i += 2
			var rows [][]string
			for i < len(src) && isTableRow(src[i]) && !isTableSeparator(src[i]) {
				rows = append(rows, parseTableCells(src[i]))
				i++
			}
			out = append(out, renderMarkdownTable(header, rows, width, styled)...)
			continue
		}

		// 3. Blank line.
		if trimmed == "" {
			out = append(out, "")
			i++
			continue
		}

		// 4. Horizontal rule (---, ***, ___).
		if isHorizontalRule(trimmed) {
			rule := strings.Repeat("─", min(width, 48))
			if styled {
				rule = fgDiv + rule + sgrReset
			}
			out = append(out, rule)
			i++
			continue
		}

		// 5. ATX Heading (#, ##, ###, ...).
		if level, text, ok := parseHeading(trimmed); ok {
			out = append(out, renderHeading(level, text, width, styled)...)
			i++
			continue
		}

		// 6. Blockquote (> ...).
		if strings.HasPrefix(trimmed, ">") {
			quoteText := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			prefix := "│ "
			if styled {
				prefix = fgIndigo + "│ " + sgrReset
			}
			body := renderInlineMarkdown(quoteText, styled)
			if styled && !strings.Contains(body, "\x1b[") {
				body = fgMuted + body + sgrReset
			}
			out = append(out, wrapMarkdownLine(prefix, prefix, body, width)...)
			i++
			continue
		}

		// 7. Unordered / checkbox list item.
		if indent, marker, body, ok := parseUnorderedListItem(line, styled); ok {
			cont := indent + "  "
			rendered := renderInlineMarkdown(body, styled)
			out = append(out, wrapMarkdownLine(indent+marker, cont, rendered, width)...)
			i++
			continue
		}

		// 8. Ordered list item (`1. ...`).
		if indent, num, body, ok := parseOrderedListItem(line); ok {
			prefix := indent + num + " "
			if styled {
				prefix = indent + fgCyan + num + sgrReset + " "
			}
			cont := indent + strings.Repeat(" ", len(num)+1)
			rendered := renderInlineMarkdown(body, styled)
			out = append(out, wrapMarkdownLine(prefix, cont, rendered, width)...)
			i++
			continue
		}

		// 9. Normal paragraph line with inline markdown formatting.
		rendered := renderInlineMarkdown(line, styled)
		out = append(out, wrapMarkdownLine("", "", rendered, width)...)
		i++
	}

	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func parseFenceOpen(trimmed string) (fence rune, lang string, ok bool) {
	if len(trimmed) < 3 {
		return 0, "", false
	}
	ch := rune(trimmed[0])
	if ch != '`' && ch != '~' {
		return 0, "", false
	}
	count := 0
	for _, r := range trimmed {
		if r == ch {
			count++
		} else {
			break
		}
	}
	if count < 3 {
		return 0, "", false
	}
	rest := strings.TrimSpace(trimmed[count:])
	if ch == '`' && strings.ContainsRune(rest, '`') {
		// Inline triple backticks on a single line, not a fence opener.
		return 0, "", false
	}
	return ch, rest, true
}

func isFenceClose(trimmed string, fence rune) bool {
	if len(trimmed) < 3 {
		return false
	}
	for _, r := range trimmed {
		if r != fence {
			return false
		}
	}
	return true
}

func renderCodeBlock(lang string, lines []string, width int, styled, closed bool) []string {
	var out []string
	innerW := max(width-2, 4)

	// Top border with optional language label.
	var top string
	if lang != "" {
		label := " " + lang + " "
		fill := max(min(width, 64)-len("╭─")-ansi.StringWidth(label), 2)
		if styled {
			top = fgDiv + "╭─" + sgrReset + sgrBold + fgCyan + label + sgrReset + fgDiv + strings.Repeat("─", fill) + sgrReset
		} else {
			top = "╭─" + label + strings.Repeat("─", fill)
		}
	} else {
		fill := max(min(width, 64)-1, 3)
		if styled {
			top = fgDiv + "╭" + strings.Repeat("─", fill) + sgrReset
		} else {
			top = "╭" + strings.Repeat("─", fill)
		}
	}
	out = append(out, clampANSIWidth(top, width))

	bar := "│ "
	if styled {
		bar = fgDiv + "│ " + sgrReset
	}
	for _, code := range lines {
		code = strings.ReplaceAll(code, "\t", "    ")
		if ansi.StringWidth(code) <= innerW {
			ln := code
			if styled {
				ln = fgText + code + sgrReset
			}
			out = append(out, bar+ln)
			continue
		}
		for _, seg := range hardWrapPlain(code, innerW) {
			if styled {
				seg = fgText + seg + sgrReset
			}
			out = append(out, bar+seg)
		}
	}

	if closed {
		fill := max(min(width, 64)-1, 3)
		bottom := "╰" + strings.Repeat("─", fill)
		if styled {
			bottom = fgDiv + bottom + sgrReset
		}
		out = append(out, clampANSIWidth(bottom, width))
	}
	return out
}

func isHorizontalRule(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	var ch rune
	count := 0
	for _, r := range trimmed {
		if r == ' ' {
			continue
		}
		if r != '-' && r != '*' && r != '_' {
			return false
		}
		if ch == 0 {
			ch = r
		} else if r != ch {
			return false
		}
		count++
	}
	return count >= 3
}

func parseHeading(trimmed string) (level int, text string, ok bool) {
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level >= len(trimmed) || trimmed[level] != ' ' {
		return 0, "", false
	}
	text = strings.TrimSpace(trimmed[level+1:])
	text = strings.TrimRight(text, " #")
	if text == "" {
		return 0, "", false
	}
	return level, text, true
}

func renderHeading(level int, text string, width int, styled bool) []string {
	rendered := renderInlineMarkdown(text, styled)
	if !styled {
		return wrapMarkdownLine("", "", rendered, width)
	}
	color := fgWhite
	switch level {
	case 1:
		color = fgGold
	case 2:
		color = fgCyan
	}
	// Strip inner reset-only jumps by re-applying heading accent cleanly.
	styledText := sgrBold + color + ansi.Strip(rendered) + sgrReset
	return wrapMarkdownLine("", "", styledText, width)
}

func parseUnorderedListItem(line string, styled bool) (indent, marker, body string, ok bool) {
	trimmedLeft := strings.TrimLeft(line, " ")
	lead := len(line) - len(trimmedLeft)
	if len(trimmedLeft) < 2 {
		return "", "", "", false
	}
	c := trimmedLeft[0]
	if (c != '-' && c != '*' && c != '+') || trimmedLeft[1] != ' ' {
		return "", "", "", false
	}
	indent = strings.Repeat(" ", min(lead, 8))
	rest := strings.TrimSpace(trimmedLeft[2:])
	switch {
	case strings.HasPrefix(rest, "[x] ") || strings.HasPrefix(rest, "[X] "):
		m := "✓ "
		if styled {
			m = fgGreen + "✓ " + sgrReset
		}
		return indent, m, strings.TrimSpace(rest[4:]), true
	case strings.HasPrefix(rest, "[ ] "):
		m := "○ "
		if styled {
			m = fgMuted + "○ " + sgrReset
		}
		return indent, m, strings.TrimSpace(rest[4:]), true
	case strings.HasPrefix(rest, "[~] "):
		m := "◐ "
		if styled {
			m = fgAmber + "◐ " + sgrReset
		}
		return indent, m, strings.TrimSpace(rest[4:]), true
	default:
		m := "• "
		if styled {
			m = fgCyan + "• " + sgrReset
		}
		return indent, m, rest, true
	}
}

func parseOrderedListItem(line string) (indent, num, body string, ok bool) {
	trimmedLeft := strings.TrimLeft(line, " ")
	lead := len(line) - len(trimmedLeft)
	dot := strings.IndexByte(trimmedLeft, '.')
	if dot <= 0 || dot > 4 || dot+1 >= len(trimmedLeft) || trimmedLeft[dot+1] != ' ' {
		return "", "", "", false
	}
	for _, r := range trimmedLeft[:dot] {
		if !unicode.IsDigit(r) {
			return "", "", "", false
		}
	}
	return strings.Repeat(" ", min(lead, 8)), trimmedLeft[:dot+1], strings.TrimSpace(trimmedLeft[dot+2:]), true
}

// --- GFM Pipe Tables --------------------------------------------------------

func isTableRow(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.Contains(t, "|") {
		return false
	}
	return len(parseTableCells(t)) >= 2
}

func isTableSeparator(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.Contains(t, "|") || !strings.Contains(t, "-") {
		return false
	}
	cells := parseTableCells(t)
	if len(cells) < 1 {
		return false
	}
	for _, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" {
			return false
		}
		dashes := 0
		for i, r := range c {
			switch {
			case r == '-':
				dashes++
			case r == ':' && (i == 0 || i == len(c)-1):
			default:
				return false
			}
		}
		if dashes == 0 {
			return false
		}
	}
	return true
}

func parseTableCells(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	var cells []string
	var cur strings.Builder
	escaped := false
	for _, r := range t {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if escaped {
		cur.WriteByte('\\')
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

func renderMarkdownTable(header []string, rows [][]string, width int, styled bool) []string {
	cols := len(header)
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return nil
	}

	// Render inline markdown in every cell first so we measure true display widths.
	styledHeader := make([]string, cols)
	colWidths := make([]int, cols)
	for c := range cols {
		var txt string
		if c < len(header) {
			txt = header[c]
		}
		cell := ansi.Strip(renderInlineMarkdown(txt, false))
		if styled {
			cell = sgrBold + fgGold + cell + sgrReset
		}
		styledHeader[c] = cell
		colWidths[c] = max(ansi.StringWidth(cell), 3)
	}

	styledRows := make([][]string, len(rows))
	for ri, r := range rows {
		sr := make([]string, cols)
		for c := range cols {
			var txt string
			if c < len(r) {
				txt = r[c]
			}
			cell := renderInlineMarkdown(txt, styled)
			sr[c] = cell
			if w := ansi.StringWidth(cell); w > colWidths[c] {
				colWidths[c] = w
			}
		}
		styledRows[ri] = sr
	}

	// Constrain total table width (`3*cols + 1` border/padding overhead) to terminal width.
	overhead := 3*cols + 1
	avail := width - overhead
	if avail < cols {
		// Terminal far too narrow for boxed columns; fall back to wrapped compact rows.
		return renderCompactTableFallback(header, rows, width, styled)
	}
	sumW := 0
	for _, w := range colWidths {
		sumW += w
	}
	for sumW > avail {
		widest := 0
		for c := 1; c < cols; c++ {
			if colWidths[c] > colWidths[widest] {
				widest = c
			}
		}
		if colWidths[widest] <= 1 {
			break
		}
		colWidths[widest]--
		sumW--
	}

	border := func(left, mid, right string) string {
		var b strings.Builder
		if styled {
			b.WriteString(fgDiv)
		}
		b.WriteString(left)
		for c, w := range colWidths {
			if c > 0 {
				b.WriteString(mid)
			}
			b.WriteString(strings.Repeat("─", w+2))
		}
		b.WriteString(right)
		if styled {
			b.WriteString(sgrReset)
		}
		return b.String()
	}

	sep := "│"
	if styled {
		sep = fgDiv + "│" + sgrReset
	}

	renderRow := func(cells []string) []string {
		wrapped := make([][]string, cols)
		maxLines := 1
		for c := range cols {
			wLines := wrapMarkdownLine("", "", cells[c], colWidths[c])
			if len(wLines) == 0 {
				wLines = []string{""}
			}
			wrapped[c] = wLines
			if len(wLines) > maxLines {
				maxLines = len(wLines)
			}
		}
		out := make([]string, 0, maxLines)
		for li := range maxLines {
			var b strings.Builder
			b.WriteString(sep)
			for c := range cols {
				var piece string
				if li < len(wrapped[c]) {
					piece = wrapped[c][li]
				}
				b.WriteByte(' ')
				b.WriteString(padCellANSI(piece, colWidths[c]))
				b.WriteByte(' ')
				b.WriteString(sep)
			}
			out = append(out, b.String())
		}
		return out
	}

	out := make([]string, 0, len(rows)+4)
	out = append(out, border("┌", "┬", "┐"))
	out = append(out, renderRow(styledHeader)...)
	out = append(out, border("├", "┼", "┤"))
	for _, sr := range styledRows {
		out = append(out, renderRow(sr)...)
	}
	out = append(out, border("└", "┴", "┘"))
	return out
}

func renderCompactTableFallback(header []string, rows [][]string, width int, styled bool) []string {
	out := make([]string, 0, len(rows)+1)
	out = append(out, wrapMarkdownLine("", "", renderInlineMarkdown(strings.Join(header, " · "), styled), width)...)
	for _, r := range rows {
		out = append(out, wrapMarkdownLine("", "", renderInlineMarkdown(strings.Join(r, " · "), styled), width)...)
	}
	return out
}

func padCellANSI(s string, width int) string {
	w := ansi.StringWidth(s)
	if w > width {
		return ansi.Truncate(s, width, "") + sgrReset
	}
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

// --- Inline Markdown Scanner ------------------------------------------------

func renderInlineMarkdown(s string, styled bool) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); {
		switch s[i] {
		case '`':
			if end := strings.IndexByte(s[i+1:], '`'); end > 0 {
				code := s[i+1 : i+1+end]
				if styled {
					b.WriteString(fgGold)
					b.WriteString(code)
					b.WriteString(sgrReset)
				} else {
					b.WriteString(code)
				}
				i += end + 2
				continue
			}
		case '*':
			if i+1 < len(s) && s[i+1] == '*' {
				if end := strings.Index(s[i+2:], "**"); end > 0 {
					inner := s[i+2 : i+2+end]
					if styled {
						b.WriteString(sgrBold + fgWhite)
						b.WriteString(renderInlineInsideBold(inner))
						b.WriteString(sgrReset)
					} else {
						b.WriteString(renderInlineMarkdown(inner, false))
					}
					i += end + 4
					continue
				}
			} else if i+1 < len(s) && s[i+1] != ' ' && s[i+1] != '\t' {
				if end := findClosingSingleDelim(s[i+1:], '*'); end > 0 {
					inner := s[i+1 : i+1+end]
					if styled {
						b.WriteString(sgrItalic)
						b.WriteString(renderInlineMarkdown(inner, true))
						b.WriteString(sgrReset)
					} else {
						b.WriteString(renderInlineMarkdown(inner, false))
					}
					i += end + 2
					continue
				}
			}
		case '~':
			if i+1 < len(s) && s[i+1] == '~' {
				if end := strings.Index(s[i+2:], "~~"); end > 0 {
					inner := s[i+2 : i+2+end]
					if styled {
						b.WriteString(sgrStrike + fgMuted)
						b.WriteString(inner)
						b.WriteString(sgrReset)
					} else {
						b.WriteString(inner)
					}
					i += end + 4
					continue
				}
			}
		case '[':
			if label, url, consumed, ok := parseMarkdownLink(s[i:]); ok {
				if styled {
					b.WriteString(fgCyan + renderInlineMarkdown(label, false) + sgrReset + " " + fgMuted + "(" + url + ")" + sgrReset)
				} else {
					b.WriteString(renderInlineMarkdown(label, false) + " (" + url + ")")
				}
				i += consumed
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func renderInlineInsideBold(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end > 0 {
				b.WriteString(fgGold)
				b.WriteString(s[i+1 : i+1+end])
				b.WriteString(fgWhite)
				i += end + 2
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func findClosingSingleDelim(rest string, delim byte) int {
	for i := 0; i < len(rest); i++ {
		if rest[i] == delim {
			// Must not be preceded by space (so `2 * 3 * 4` stays math) and not a double `**`.
			if i == 0 || rest[i-1] == ' ' || rest[i-1] == '\t' {
				continue
			}
			if i+1 < len(rest) && rest[i+1] == delim {
				continue
			}
			return i
		}
	}
	return -1
}

func parseMarkdownLink(s string) (label, url string, consumed int, ok bool) {
	closeBracket := strings.IndexByte(s, ']')
	if closeBracket <= 1 || closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return "", "", 0, false
	}
	closeParen := strings.IndexByte(s[closeBracket+2:], ')')
	if closeParen <= 0 {
		return "", "", 0, false
	}
	label = s[1:closeBracket]
	url = strings.TrimSpace(s[closeBracket+2 : closeBracket+2+closeParen])
	if url == "" || strings.ContainsAny(url, " \t\n") {
		return "", "", 0, false
	}
	return label, url, closeBracket + 2 + closeParen + 1, true
}

// --- ANSI-Aware Wrapping ----------------------------------------------------

func wrapMarkdownLine(firstPrefix, contPrefix, body string, width int) []string {
	if width <= 0 {
		return []string{firstPrefix + body}
	}
	firstW := max(width-ansi.StringWidth(firstPrefix), 1)
	contW := max(width-ansi.StringWidth(contPrefix), 1)
	if ansi.StringWidth(body) <= firstW {
		return []string{firstPrefix + body}
	}

	wrapped := strings.Split(ansi.Wordwrap(body, firstW, ""), "\n")
	var out []string
	for idx, ln := range wrapped {
		pref := firstPrefix
		lim := firstW
		if idx > 0 {
			pref = contPrefix
			lim = contW
		}
		if ansi.StringWidth(ln) <= lim {
			out = append(out, pref+ln)
			continue
		}
		for _, hard := range strings.Split(ansi.Hardwrap(ln, lim, true), "\n") {
			out = append(out, pref+hard)
			pref = contPrefix
		}
	}
	return out
}

func hardWrapPlain(s string, width int) []string {
	if width <= 0 || ansi.StringWidth(s) <= width {
		return []string{s}
	}
	return strings.Split(ansi.Hardwrap(s, width, true), "\n")
}

func clampANSIWidth(s string, width int) string {
	if width <= 0 || ansi.StringWidth(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "") + sgrReset
}
