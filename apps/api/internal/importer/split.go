package importer

import "bytes"

var (
	openTag  = []byte("<release ")
	closeTag = []byte("</release>")
	cdMarker = []byte(`name="CD"`)
)

func splitRelease(data []byte, atEOF bool) (int, []byte, error) {
	s := bytes.Index(data, openTag)
	if s < 0 {
		if atEOF {
			return len(data), nil, nil
		}
		keep := len(openTag) - 1
		if len(data) > keep {
			return len(data) - keep, nil, nil
		}
		return 0, nil, nil
	}
	e := bytes.Index(data[s:], closeTag)
	if e < 0 {
		if atEOF {
			return len(data), nil, nil
		}
		return s, nil, nil
	}
	end := s + e + len(closeTag)
	return end, data[s:end], nil
}
