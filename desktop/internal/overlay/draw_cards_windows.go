//go:build windows

package overlay

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Card and badge metrics from DrawMetrics.swift.
const (
	badgeSize       = 26.0
	cardWidth       = 260.0
	cardHeader      = 20.0
	answerWidth     = 380.0
	answerMaxHeight = 420.0
)

// Freefall surfaces are a light material in the reference. The Win32 overlay
// has no backdrop blur, so these are the solid light surfaces with the same
// ink colours.
const (
	cardSurfaceRGB = 0xFFFFFF
	cardInkRGB     = 0x15171C
	cardInk2RGB    = 0x5A606C
	cardSunkenRGB  = 0xF2F3F5
)

// placeCard is OverlayGeometry.placeCard: right of the anchor, else left,
// else below, then clamped to the area (with the same 16 pt / 40 pt insets).
func placeCard(w, h float64, near *frect, bounds frect, margin, topInset float64) frect {
	area := frect{bounds.X + margin, bounds.Y + topInset, bounds.W - 2*margin, bounds.H - topInset - margin}
	var r frect
	if near != nil {
		right := frect{near.X + near.W + 14, near.Y, w, h}
		left := frect{near.X - 14 - w, near.Y, w, h}
		below := frect{near.X, near.Y + near.H + 14, w, h}
		r = right
		for _, c := range []frect{right, left, below} {
			if area.contains(vec{c.X, c.Y}) && area.contains(vec{c.X + c.W, c.Y}) {
				r = c
				break
			}
		}
	} else {
		r = frect{area.X + area.W - w, area.Y, w, h}
	}
	r.X = math.Min(math.Max(r.X, area.X), area.X+area.W-w)
	r.Y = math.Min(math.Max(r.Y, area.Y), math.Max(area.Y, area.Y+area.H-h))
	return r
}

// ------------------------------------------------------------- text wrap -----

// wrapText breaks a string into lines no wider than width. Words longer than
// the line are left whole rather than cut. Empty paragraphs still take a line.
func wrapText(f inkFace, text string, width float64) []string {
	if f.face == nil {
		f.height = 17
	}
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			out = append(out, "")
			continue
		}
		line := ""
		for _, word := range strings.Fields(para) {
			cand := word
			if line != "" {
				cand = line + " " + word
			}
			if line == "" || stringWidth(f, cand) <= width {
				line = cand
				continue
			}
			out = append(out, line)
			line = word
		}
		out = append(out, line)
	}
	return out
}

func maxLineWidth(f inkFace, lines []string) float64 {
	m := 0.0
	for _, l := range lines {
		if w := stringWidth(f, l); w > m {
			m = w
		}
	}
	return m
}

// --------------------------------------------------------- note card --------

func noteCardLayout(text string, fs *inkFonts) ([]string, float64, float64) {
	f := fs.card
	lines := wrapText(f, text, cardWidth-36)
	w := math.Min(cardWidth+20, math.Max(120, maxLineWidth(f, lines)+36))
	h := float64(len(lines))*f.height + 22 + cardHeader
	return lines, w, h
}

func drawCardSurface(p *painter, r frect, radius, alpha float64) {
	if alpha <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	p.fillPolygon(roundedRectPoints(r.X+1, r.Y+3, r.W, r.H, radius), cursorShadowRGB, alpha*0.16)
	p.fillPolygon(roundedRectPoints(r.X, r.Y, r.W, r.H, radius), cardSurfaceRGB, alpha*0.96)
	p.strokePolyline(roundedRectPoints(r.X, r.Y, r.W, r.H, radius), 0.8, cardHairlineRGB, alpha*0.10)
}

const cardHairlineRGB = 0x15171C

// noteCardRect is where a note card lands: DrawMetrics.cardRect for a note.
func noteCardRect(s Shape, fs *inkFonts, cw, ch int) frect {
	_, w, h := noteCardLayout(s.Label, fs)
	a := frect{float64(s.X) - 1, float64(s.Y) - 1, 2, 2}
	return placeCard(w, h, &a, frect{0, 0, float64(cw), float64(ch)}, 8, 8)
}

// shapeCardRect is the laid-out card rect for a note or an answer.
func shapeCardRect(s Shape, fs *inkFonts, cw, ch int) frect {
	if s.Kind == "answer" {
		return answerRect(s, fs, cw, ch)
	}
	return noteCardRect(s, fs, cw, ch)
}

func drawNoteCard(p *painter, s Shape, alpha float64, rgb uint32, fs *inkFonts, rect *frect) {
	lines, _, _ := noteCardLayout(s.Label, fs)
	r := noteCardRect(s, fs, p.w, p.h)
	*rect = r
	drawCardSurface(p, r, 10, alpha)
	// The left accent bar.
	p.fillPolygon(roundedRectPoints(r.X+4, r.Y+8, 3, r.H-16, 1.5), rgb, alpha)
	// Header row: the Freefall mark and word.
	hx, hy := r.X+14, r.Y+11
	p.fillDisc(hx+5, hy+8, 4, rgb, alpha)
	drawInkString(p.img, fs.label, "Freefall", hx+15, fs.label.baseline(hy+8), cardInk2RGB, alpha)
	// Body text.
	f := fs.card
	for i, line := range lines {
		drawInkString(p.img, f, line, r.X+14, r.Y+31+float64(i)*f.height+f.ascent, cardInkRGB, alpha)
	}
}

// --------------------------------------------------------- answer blocks ----

type cardBlock struct {
	kind  string // heading, paragraph, bullet, numbered, code, rule
	text  string
	lines []string
	level int
	n     int
}

func plainInline(s string) string {
	return strings.NewReplacer("**", "", "`", "").Replace(s)
}

func answerBlocks(text string, fs *inkFonts) []cardBlock {
	var out []cardBlock
	var para, code []string
	inCode := false
	add := func(kind, body string, level, n int) {
		if kind == "rule" {
			out = append(out, cardBlock{kind: "rule"})
			return
		}
		b := cardBlock{kind: kind, text: body, level: level, n: n}
		f := fs.answer
		switch kind {
		case "heading":
			f = fs.title
			if level == 1 {
				f = fs.text
			}
		case "code":
			body = strings.TrimRight(body, "\n")
		}
		b.lines = wrapText(f, body, 352)
		out = append(out, b)
	}
	flush := func() {
		if len(para) > 0 {
			add("paragraph", plainInline(strings.Join(para, " ")), 0, 0)
			para = nil
		}
	}
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			if inCode {
				add("code", strings.Join(code, "\n"), 0, 0)
				code, inCode = nil, false
			} else {
				flush()
				inCode = true
			}
			continue
		}
		if inCode {
			code = append(code, raw)
			continue
		}
		if line == "" {
			flush()
			continue
		}
		if line == "---" || line == "***" {
			flush()
			add("rule", "", 0, 0)
			continue
		}
		if strings.HasPrefix(line, "#") {
			level := 0
			for level < len(line) && line[level] == '#' {
				level++
			}
			if level <= 3 && level < len(line) && (line[level] == ' ' || line[level] == '	') {
				flush()
				add("heading", plainInline(strings.TrimSpace(line[level:])), level, 0)
				continue
			}
		}
		if len(line) > 2 && (line[0] == '-' || line[0] == '*') && (line[1] == ' ' || line[1] == '\t') {
			flush()
			add("bullet", plainInline(strings.TrimSpace(line[2:])), 0, 0)
			continue
		}
		if rest, ok := strings.CutPrefix(line, "•"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			flush()
			add("bullet", plainInline(strings.TrimSpace(rest)), 0, 0)
			continue
		}
		if n, body, ok := numberedLine(line); ok {
			flush()
			add("numbered", plainInline(body), 0, n)
			continue
		}
		para = append(para, line)
	}
	if inCode {
		add("code", strings.Join(code, "\n"), 0, 0)
	}
	flush()
	return out
}

func numberedLine(line string) (int, string, bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(line) || (line[i] != '.' && line[i] != ')') {
		return 0, "", false
	}
	if i+1 >= len(line) || (line[i+1] != ' ' && line[i+1] != '	') {
		return 0, "", false
	}
	n := 0
	for _, c := range line[:i] {
		n = n*10 + int(c-'0')
	}
	if n < 1 {
		n = 1
	}
	return n, strings.TrimSpace(line[i+2:]), true
}

func blockHeight(b cardBlock, fs *inkFonts) float64 {
	switch b.kind {
	case "heading":
		f := fs.title
		if b.level == 1 {
			f = fs.text
		}
		return float64(len(b.lines))*f.height + 2
	case "numbered":
		return math.Max(18, float64(len(b.lines))*fs.answer.height)
	case "code":
		return float64(len(b.lines))*fs.answer.height + 16
	case "rule":
		return 9
	default:
		return float64(len(b.lines)) * fs.answer.height
	}
}

func answerLayout(text string, fs *inkFonts) ([]cardBlock, float64) {
	blocks := answerBlocks(text, fs)
	h := float64(10 + 22 + 4 + 14) // top pad, header row, gap, bottom pad
	for i, b := range blocks {
		if i > 0 {
			h += 8
		}
		h += blockHeight(b, fs)
	}
	return blocks, math.Min(answerMaxHeight, h)
}

// answerRect is DrawMetrics.cardRect for an answer: near its element or
// point, else the top-right corner of the area.
func answerRect(s Shape, fs *inkFonts, canvasW, canvasH int) frect {
	_, h := answerLayout(s.Label, fs)
	bounds := frect{0, 0, float64(canvasW), float64(canvasH)}
	var near *frect
	if s.HasTarget {
		t := frect{s.TX, s.TY, s.TW, s.TH}
		near = &t
	} else if s.Connector {
		t := frect{float64(s.X), float64(s.Y), 0, 0}
		near = &t
	}
	return placeCard(answerWidth, h, near, bounds, 16, 40)
}

func drawAnswerCard(p *painter, s Shape, alpha float64, rgb uint32, fs *inkFonts, rect *frect) {
	blocks, _ := answerLayout(s.Label, fs)
	r := answerRect(s, fs, p.w, p.h)
	*rect = r
	drawCardSurface(p, r, 14, alpha)
	// Header: the mark, the Freefall word, then Copy and close on the right.
	hy := r.Y + 10
	p.fillDisc(r.X+14+5, hy+8, 4, rgb, alpha)
	drawInkString(p.img, fs.label, "Freefall", r.X+29, fs.label.baseline(hy+8), cardInk2RGB, alpha)
	drawCardButtons(p, r, alpha, fs)

	y := r.Y + 10 + 22 + 4
	limit := r.Y + r.H - 14
	for i, b := range blocks {
		if i > 0 {
			y += 8
		}
		if y >= limit {
			break
		}
		switch b.kind {
		case "heading":
			f := fs.title
			if b.level == 1 {
				f = fs.text
			}
			y += 2
			for _, l := range b.lines {
				drawInkString(p.img, f, l, r.X+14, y+f.ascent, cardInkRGB, alpha)
				y += f.height
			}
		case "paragraph":
			for _, l := range b.lines {
				drawInkString(p.img, fs.answer, l, r.X+14, y+fs.answer.ascent, cardInkRGB, alpha)
				y += fs.answer.height
			}
		case "bullet":
			p.fillDisc(r.X+14+2.5, y+fs.answer.height/2, 2.5, rgb, alpha)
			for _, l := range b.lines {
				drawInkString(p.img, fs.answer, l, r.X+14+12, y+fs.answer.ascent, cardInkRGB, alpha)
				y += fs.answer.height
			}
		case "numbered":
			top := y
			p.fillDisc(r.X+14+9, y+9, 9, rgb, alpha)
			num := fmt.Sprintf("%d", b.n)
			nw := stringWidth(fs.label, num)
			drawInkString(p.img, fs.label, num, r.X+14+9-nw/2, fs.label.baseline(y+9), 0xFFFFFF, alpha)
			for _, l := range b.lines {
				drawInkString(p.img, fs.answer, l, r.X+14+25, y+fs.answer.ascent, cardInkRGB, alpha)
				y += fs.answer.height
			}
			if h := blockHeight(b, fs); y-top < h {
				y = top + h
			}
		case "code":
			ch := float64(len(b.lines))*fs.answer.height + 16
			p.fillPolygon(roundedRectPoints(r.X+14, y, r.W-28, ch, 6), cardSunkenRGB, alpha)
			for _, l := range b.lines {
				drawInkString(p.img, fs.answer, l, r.X+22, y+8+fs.answer.ascent, cardInkRGB, alpha)
				y += fs.answer.height
			}
			y += 16
		case "rule":
			p.fillPolygon([]vec{{r.X + 14, y + 4}, {r.X + r.W - 14, y + 4}, {r.X + r.W - 14, y + 5}, {r.X + 14, y + 5}}, cardHairlineRGB, alpha*0.12)
			y += 9
		}
	}
}

// drawCardButtons draws the static Copy pill and the close disc the reference
// puts in the answer header.
func drawCardButtons(p *painter, r frect, alpha float64, fs *inkFonts) {
	// Close disc at the top-right.
	cx, cy := r.X+r.W-22, r.Y+10+11
	p.fillDisc(cx, cy, 11, cardSunkenRGB, alpha)
	l := 4.5
	p.strokePolyline([]vec{{cx - l, cy - l}, {cx + l, cy + l}}, 1.6, cardInkRGB, alpha*0.8)
	p.strokePolyline([]vec{{cx + l, cy - l}, {cx - l, cy + l}}, 1.6, cardInkRGB, alpha*0.8)
	// Copy pill left of it.
	tw := stringWidth(fs.label, "Copy")
	pw := tw + 20
	px := cx - 18 - pw
	p.fillPolygon(roundedRectPoints(px, cy-11, pw, 22, 11), cardSunkenRGB, alpha)
	drawInkString(p.img, fs.label, "Copy", px+10, fs.label.baseline(cy), cardInk2RGB, alpha)
}

// --------------------------------------------------------- step badge -------

func drawStepBadge(p *painter, s Shape, k, alpha float64, rgb uint32, fs *inkFonts) {
	pop := 1.0
	if k < 1 {
		if k < 0.7 {
			pop = 0.6 + 0.48*k/0.7
		} else {
			pop = 1.08 - 0.08*(k-0.7)/0.3
		}
	}
	d := badgeSize * pop
	cx, cy := float64(s.X), float64(s.Y)
	p.fillDisc(cx, cy+2, d/2+2, cursorShadowRGB, alpha*0.30)
	p.fillDisc(cx, cy, d/2, rgb, alpha)
	ring := ellipsePoints(cx, cy, d/2, d/2)
	ring = append(ring, ring[0])
	p.strokePolyline(ring, 2, 0xFFFFFF, alpha)
	num := fmt.Sprintf("%d", s.Step)
	nw := stringWidth(fs.label, num)
	drawInkString(p.img, fs.label, num, cx-nw/2, fs.label.baseline(cy), 0xFFFFFF, alpha)
	if s.Label != "" && k > 0.5 {
		w := math.Ceil(stringWidth(fs.label, s.Label)) + 38
		h := math.Max(22, math.Ceil(fs.label.height+8))
		ax, top := shapeLabelAnchor(s, w, h, p.w, p.h)
		drawPill(p, s.Label, ax, top, rgb, alpha, fs)
	}
}

// ------------------------------------------------------------- connector ----

func drawDashedLine(p *painter, a, b vec, width float64, rgb uint32, alpha float64) {
	d := math.Hypot(b.X-a.X, b.Y-a.Y)
	if d <= 0 {
		return
	}
	ux, uy := (b.X-a.X)/d, (b.Y-a.Y)/d
	for pos := 0.0; pos < d; pos += 8 {
		end := math.Min(pos+4, d)
		p.strokePolyline([]vec{{a.X + ux*pos, a.Y + uy*pos}, {a.X + ux*end, a.Y + uy*end}}, 1.5, rgb, alpha)
	}
}

func drawCardConnector(p *painter, s Shape, card frect, alpha float64, rgb uint32) {
	var target frect
	if s.HasTarget {
		target = frect{s.TX, s.TY, s.TW, s.TH}
	} else {
		target = frect{float64(s.X), float64(s.Y), 0, 0}
	}
	tc := target.mid()
	cc := card.mid()
	from := edgePoint(card, tc, cc)
	to := edgePoint(target.inset(-4, -4), from, tc)
	if math.Hypot(to.X-from.X, to.Y-from.Y) <= 12 {
		return
	}
	drawDashedLine(p, from, to, 1.5, rgb, alpha*0.8)
	p.fillDisc(to.X, to.Y, 3, rgb, alpha)
}

// drawCardShape renders a note or answer card, its connector and returns the
// card rect (used by the hit test later).
func drawCardShape(p *painter, s Shape, now time.Time, alpha float64, rgb uint32, fs *inkFonts) {
	var rect frect
	if s.Kind == "answer" {
		drawAnswerCard(p, s, alpha, rgb, fs, &rect)
	} else {
		drawNoteCard(p, s, alpha, rgb, fs, &rect)
	}
	if s.Connector {
		drawCardConnector(p, s, rect, alpha, rgb)
	}
}
