package normalize

import "strings"

type SIDKind int

const (
	SIDUnknown SIDKind = iota
	SIDMastering
	SIDMould
)

type SID struct {
	Kind SIDKind
	Code string
}

func ParseSID(raw string) SID {
	s := strings.ToUpper(strings.Join(strings.Fields(raw), ""))
	if !strings.HasPrefix(s, "IFPI") {
		return SID{}
	}
	rest := strings.TrimPrefix(s, "IFPI")
	for _, r := range rest {
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') {
			return SID{}
		}
	}
	if strings.HasPrefix(rest, "L") && (len(rest) == 4 || len(rest) == 5) {
		return SID{Kind: SIDMastering, Code: rest}
	}
	if len(rest) == 4 && !strings.HasPrefix(rest, "L") {
		return SID{Kind: SIDMould, Code: rest}
	}
	return SID{}
}
