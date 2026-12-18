package importer

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Reading an ISDOC file embedded in a PDF (PDF/A-3 "ISDOC.PDF"): the PDF
// names the file in a file specification (/Type /Filespec with /F or /UF
// "invoice.isdoc" and /EF << /F 12 0 R >>), and object 12 is an
// /EmbeddedFile stream, usually FlateDecode. File specifications may sit
// in compressed object streams (/Type /ObjStm), so those are read too.

const maxInflate = 64 << 20

type pdfObject struct {
	dict   string
	stream []byte // raw, still encoded
}

var (
	pdfObjRe      = regexp.MustCompile(`(\d+)\s+(\d+)\s+obj\b`)
	pdfEFRe       = regexp.MustCompile(`/EF\s*<<[^>]*?/(?:UF|F)\s+(\d+)\s+\d+\s+R`)
	pdfNameRe     = regexp.MustCompile(`/(UF|F)\s*(\(|<)`)
	pdfEmbeddedRe = regexp.MustCompile(`/Type\s*/EmbeddedFile\b`)
	pdfObjStmRe   = regexp.MustCompile(`/Type\s*/ObjStm\b`)
	pdfLengthRe   = regexp.MustCompile(`/Length\s+(\d+)(\s+\d+\s+R)?`)
	pdfIntRe      = func(key string) *regexp.Regexp { return regexp.MustCompile(`/` + key + `\s+(\d+)`) }
	pdfNRe        = pdfIntRe("N")
	pdfFirstRe    = pdfIntRe("First")
)

func isdocFromPDF(data []byte) ([]byte, error) {
	objs := pdfObjects(data)
	// Objects packed in object streams.
	for _, o := range snapshot(objs) {
		if !pdfObjStmRe.MatchString(o.dict) {
			continue
		}
		body, err := pdfDecode(o)
		if err != nil {
			continue
		}
		for num, text := range pdfObjStm(o.dict, body) {
			if _, ok := objs[num]; !ok {
				objs[num] = &pdfObject{dict: text}
			}
		}
	}
	// A file specification that names an .isdoc file.
	for _, o := range objs {
		if !strings.Contains(o.dict, "/EF") {
			continue
		}
		name := pdfFileName(o.dict)
		if !strings.HasSuffix(strings.ToLower(name), ".isdoc") {
			continue
		}
		m := pdfEFRe.FindStringSubmatch(o.dict)
		if m == nil {
			continue
		}
		num, _ := strconv.Atoi(m[1])
		ef, ok := objs[num]
		if !ok || ef.stream == nil {
			return nil, fmt.Errorf("the PDF names %s as an embedded file, but its object %d has no data", name, num)
		}
		body, err := pdfDecode(ef)
		if err != nil {
			return nil, fmt.Errorf("the embedded %s cannot be decoded: %w", name, err)
		}
		return body, nil
	}
	// No named file: any embedded file that is ISDOC XML.
	for _, o := range objs {
		if o.stream == nil || !pdfEmbeddedRe.MatchString(o.dict) {
			continue
		}
		body, err := pdfDecode(o)
		if err == nil && bytes.Contains(body, []byte("isdoc.cz/namespace")) {
			return body, nil
		}
	}
	return nil, ErrNoISDOC
}

func snapshot(m map[int]*pdfObject) []*pdfObject {
	out := make([]*pdfObject, 0, len(m))
	for _, o := range m {
		out = append(out, o)
	}
	return out
}

// pdfObjects reads every "N G obj ... endobj" at the top level of the file.
// A later object with the same number (an incremental update) wins.
func pdfObjects(data []byte) map[int]*pdfObject {
	objs := map[int]*pdfObject{}
	pos := 0
	noEndobj := false // once no "endobj" follows, none follows later either
	for pos < len(data) {
		loc := pdfObjRe.FindSubmatchIndex(data[pos:])
		if loc == nil {
			break
		}
		num, _ := strconv.Atoi(string(data[pos+loc[2] : pos+loc[3]]))
		start := pos + loc[1]
		endobj := -1
		if !noEndobj {
			if endobj = bytes.Index(data[start:], []byte("endobj")); endobj < 0 {
				noEndobj = true
			}
		}
		scope := data[start:]
		if endobj >= 0 {
			scope = data[start : start+endobj]
		}
		streamAt := indexStreamKeyword(scope)
		o := &pdfObject{}
		if streamAt >= 0 {
			o.dict = string(data[start : start+streamAt])
			ds := start + streamAt + len("stream")
			if ds < len(data) && data[ds] == '\r' {
				ds++
			}
			if ds < len(data) && data[ds] == '\n' {
				ds++
			}
			de := -1
			if m := pdfLengthRe.FindStringSubmatch(o.dict); m != nil && m[2] == "" {
				if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && ds+n <= len(data) {
					tail := bytes.TrimLeft(data[ds+n:min(len(data), ds+n+12)], "\r\n ")
					if bytes.HasPrefix(tail, []byte("endstream")) {
						de = ds + n
					}
				}
			}
			if de < 0 {
				i := bytes.Index(data[ds:], []byte("endstream"))
				if i < 0 {
					break
				}
				de = ds + i
				// The EOL before "endstream" is not part of the data.
				for de > ds && (data[de-1] == '\n' || data[de-1] == '\r') {
					de--
				}
			}
			o.stream = data[ds:de]
			pos = de
			if e := bytes.Index(data[de:], []byte("endobj")); e >= 0 {
				pos = de + e + len("endobj")
			}
		} else {
			if endobj < 0 {
				o.dict = string(data[start:])
				pos = len(data)
			} else {
				o.dict = string(data[start : start+endobj])
				pos = start + endobj + len("endobj")
			}
		}
		objs[num] = o
	}
	return objs
}

// indexStreamKeyword finds "stream" that is not the tail of "endstream".
func indexStreamKeyword(b []byte) int {
	off := 0
	for {
		i := bytes.Index(b[off:], []byte("stream"))
		if i < 0 {
			return -1
		}
		at := off + i
		if at >= 3 && string(b[at-3:at]) == "end" {
			off = at + 6
			continue
		}
		return at
	}
}

// pdfDecode returns the decoded data of a stream: unfiltered or FlateDecode.
func pdfDecode(o *pdfObject) ([]byte, error) {
	d := o.dict
	if !strings.Contains(d, "/Filter") {
		return o.stream, nil
	}
	if !strings.Contains(d, "/FlateDecode") && !strings.Contains(d, "/Fl ") && !strings.Contains(d, "/Fl/") && !strings.Contains(d, "/Fl]") {
		return nil, errors.New("the stream uses a filter other than FlateDecode")
	}
	if strings.Contains(d, "/Predictor") {
		return nil, errors.New("the stream uses a FlateDecode predictor, which embedded files do not need")
	}
	if zr, err := zlib.NewReader(bytes.NewReader(o.stream)); err == nil {
		out, err := io.ReadAll(io.LimitReader(zr, maxInflate))
		if err == nil || len(out) > 0 && errors.Is(err, io.ErrUnexpectedEOF) {
			return out, nil
		}
	}
	out, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(o.stream)), maxInflate))
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("the FlateDecode data is corrupt: %w", err)
	}
	return out, nil
}

// pdfObjStm splits an object stream into its objects' texts.
func pdfObjStm(dict string, body []byte) map[int]string {
	out := map[int]string{}
	nm, fm := pdfNRe.FindStringSubmatch(dict), pdfFirstRe.FindStringSubmatch(dict)
	if nm == nil || fm == nil {
		return out
	}
	n, _ := strconv.Atoi(nm[1])
	first, _ := strconv.Atoi(fm[1])
	if first > len(body) || n > 100000 {
		return out
	}
	head := strings.Fields(string(body[:first]))
	type entry struct{ num, off int }
	var entries []entry
	for i := 0; i+1 < len(head) && len(entries) < n; i += 2 {
		num, err1 := strconv.Atoi(head[i])
		off, err2 := strconv.Atoi(head[i+1])
		if err1 != nil || err2 != nil || off < 0 || first+off > len(body) {
			return out
		}
		entries = append(entries, entry{num, off})
	}
	for i, e := range entries {
		end := len(body)
		if i+1 < len(entries) && first+entries[i+1].off >= first+e.off {
			end = first + entries[i+1].off
		}
		out[e.num] = string(body[first+e.off : end])
	}
	return out
}

// pdfFileName reads /UF (preferred) or /F of a file specification.
func pdfFileName(dict string) string {
	names := map[string]string{}
	for _, m := range pdfNameRe.FindAllStringSubmatchIndex(dict, -1) {
		key := dict[m[2]:m[3]]
		if _, ok := names[key]; ok {
			continue
		}
		start := m[4]
		if dict[start] == '(' {
			names[key] = pdfLiteral(dict[start:])
		} else {
			end := strings.IndexByte(dict[start:], '>')
			if end < 0 {
				continue
			}
			b, err := hex.DecodeString(strings.Join(strings.Fields(dict[start+1:start+end]), ""))
			if err != nil {
				continue
			}
			names[key] = pdfText(b)
		}
	}
	return firstNonEmpty(names["UF"], names["F"])
}

// pdfLiteral reads a "(...)" string with nested parentheses and escapes.
func pdfLiteral(s string) string {
	var b []byte
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			i++
			switch e := s[i]; e {
			case 'n':
				b = append(b, '\n')
			case 'r':
				b = append(b, '\r')
			case 't':
				b = append(b, '\t')
			case 'b', 'f':
			case '0', '1', '2', '3', '4', '5', '6', '7':
				j := i
				for j < len(s) && j < i+3 && s[j] >= '0' && s[j] <= '7' {
					j++
				}
				v, _ := strconv.ParseUint(s[i:j], 8, 8)
				b = append(b, byte(v))
				i = j - 1
			default:
				b = append(b, e)
			}
		case c == '(':
			if depth > 0 {
				b = append(b, c)
			}
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return pdfText(b)
			}
			b = append(b, c)
		default:
			b = append(b, c)
		}
	}
	return pdfText(b)
}

// pdfText decodes a PDF text string: UTF-16BE with a BOM, else bytes.
func pdfText(b []byte) string {
	if len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		return string(utf16.Decode(u))
	}
	return string(b)
}
