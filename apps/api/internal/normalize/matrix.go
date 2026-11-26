package normalize

import (
	"strings"
	"unicode"
)

type MatchKind int

const (
	MatchNotCompared MatchKind = iota
	MatchNone
	MatchPartial
	MatchExact
)

var confusables = map[rune]rune{
	'O': '0',
	'I': '1',
	'S': '5',
	'B': '8',
	'Z': '2',
	'G': '6',
}

func Matrix(raw string) string {
	mapped := strings.Map(func(r rune) rune {
		switch r {
		case '–', '—', '‑', '−':
			return '-'
		}
		return r
	}, raw)
	return strings.ToUpper(strings.Join(strings.Fields(mapped), " "))
}

func stripBracketed(s string) string {
	if !strings.Contains(s, "[") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '[')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		j := strings.IndexByte(s[i:], ']')
		if j < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteByte(' ')
		s = s[i+j+1:]
	}
}

func CompareKey(raw string) string {
	var b strings.Builder
	for _, r := range stripBracketed(raw) {
		if r == 'l' {
			b.WriteRune('1')
			continue
		}
		r = unicode.ToUpper(r)
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		if m, ok := confusables[r]; ok {
			r = m
		}
		b.WriteRune(r)
	}
	return b.String()
}

func MatchMatrix(observed, reference string, minPartial int) MatchKind {
	o := CompareKey(observed)
	r := CompareKey(reference)
	if o == "" || r == "" {
		return MatchNotCompared
	}
	if o == r {
		return MatchExact
	}
	if len(r) >= minPartial && strings.Contains(o, r) {
		return MatchPartial
	}
	return MatchNone
}
