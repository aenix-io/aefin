package importer

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
)

// decodeText converts bytes in the named encoding to UTF-8. An empty name
// means UTF-8; a leading BOM is dropped.
func decodeText(data []byte, enc string) (string, error) {
	e, err := lookupEncoding(enc)
	if err != nil {
		return "", err
	}
	if e == nil {
		data = trimBOM(data)
		if !utf8.Valid(data) {
			return "", fmt.Errorf("the file is not valid UTF-8: set the encoding to windows-1250 or iso-8859-2")
		}
		return string(data), nil
	}
	out, err := e.NewDecoder().Bytes(data)
	if err != nil {
		return "", fmt.Errorf("the file cannot be decoded as %s: %w", enc, err)
	}
	return string(out), nil
}

// lookupEncoding returns nil for UTF-8.
func lookupEncoding(name string) (encoding.Encoding, error) {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(name), "_", "-")) {
	case "", "utf-8", "utf8":
		return nil, nil
	case "windows-1250", "cp1250", "win1250", "cp-1250":
		return charmap.Windows1250, nil
	case "iso-8859-2", "latin2", "iso8859-2":
		return charmap.ISO8859_2, nil
	case "windows-1252", "cp1252":
		return charmap.Windows1252, nil
	case "iso-8859-1", "latin1":
		return charmap.ISO8859_1, nil
	}
	return nil, fmt.Errorf("unsupported encoding %q: use utf-8, windows-1250 or iso-8859-2", name)
}

// charsetReader lets encoding/xml read documents declared in the Central
// European code pages Czech banks use.
func charsetReader(label string, input io.Reader) (io.Reader, error) {
	e, err := lookupEncoding(label)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return input, nil
	}
	return e.NewDecoder().Reader(input), nil
}
