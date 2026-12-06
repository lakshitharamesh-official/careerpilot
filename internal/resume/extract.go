package resume

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	pdfMediaType  = "application/pdf"
	docxMediaType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	maxUpload     = 5 << 20
	maxText       = 256 << 10
	maxDOCXXML    = 8 << 20
)

var (
	errInvalid   = errors.New("invalid document")
	errNoText    = errors.New("no readable text")
	errTooMuch   = errors.New("document text limit exceeded")
	errExtractor = errors.New("PDF extractor unavailable")
)

func extract(ctx context.Context, data []byte) (mediaType, text string, err error) {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		mediaType = pdfMediaType
		text, err = extractPDF(ctx, data)
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		mediaType = docxMediaType
		text, err = extractDOCX(data)
	default:
		return "", "", errInvalid
	}
	if err != nil {
		return "", "", err
	}
	text = strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", ""))
	if text == "" {
		return "", "", errNoText
	}
	return mediaType, text, nil
}

type limitedText struct {
	buffer bytes.Buffer
}

func (text *limitedText) Write(p []byte) (int, error) {
	if len(p) > maxText-text.buffer.Len() {
		return 0, errTooMuch
	}
	return text.buffer.Write(p)
}

func extractPDF(ctx context.Context, data []byte) (string, error) {
	path, err := exec.LookPath("pdftotext")
	if err != nil {
		return "", errExtractor
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, path, "-enc", "UTF-8", "-nopgbrk", "-", "-")
	command.Stdin = bytes.NewReader(data)
	var output limitedText
	command.Stdout = &output
	command.WaitDelay = time.Second
	if err := command.Run(); err != nil {
		if errors.Is(err, errTooMuch) || ctx.Err() != nil {
			return "", errTooMuch
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", errInvalid
		}
		return "", errExtractor
	}
	return output.buffer.String(), nil
}

func extractDOCX(data []byte) (string, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errInvalid
	}
	var contentTypes, document *zip.File
	for _, file := range archive.File {
		switch file.Name {
		case "[Content_Types].xml":
			contentTypes = file
		case "word/document.xml":
			document = file
		}
	}
	if contentTypes == nil || document == nil {
		return "", errInvalid
	}
	types, err := readXML(contentTypes, 256<<10)
	if err != nil {
		return "", err
	}
	var manifest struct {
		Parts []struct {
			Name string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	if xml.Unmarshal(types, &manifest) != nil {
		return "", errInvalid
	}
	for _, part := range manifest.Parts {
		if part.Name == "/word/document.xml" &&
			part.Type == "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml" {
			data, err := readXML(document, maxDOCXXML)
			if err != nil {
				return "", err
			}
			return parseWordXML(data)
		}
	}
	return "", errInvalid
}

func readXML(file *zip.File, maximum int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(maximum) {
		return nil, errTooMuch
	}
	stream, err := file.Open()
	if err != nil {
		return nil, errInvalid
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, maximum+1))
	if err != nil {
		return nil, errInvalid
	}
	if int64(len(data)) > maximum {
		return nil, errTooMuch
	}
	return data, nil
}

func parseWordXML(data []byte) (string, error) {
	const word = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	const strictWord = "http://purl.oclc.org/ooxml/wordprocessingml/main"
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var text limitedText
	inText := false
	seenDocument := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			if !seenDocument {
				return "", errInvalid
			}
			return text.buffer.String(), nil
		}
		if err != nil {
			return "", errInvalid
		}
		switch token := token.(type) {
		case xml.StartElement:
			if !seenDocument {
				if token.Name.Local != "document" || (token.Name.Space != word && token.Name.Space != strictWord) {
					return "", errInvalid
				}
				seenDocument = true
			}
			if token.Name.Space != word && token.Name.Space != strictWord {
				continue
			}
			switch token.Name.Local {
			case "t":
				inText = true
			case "tab":
				_, err = text.Write([]byte("\t"))
			case "br", "cr":
				_, err = text.Write([]byte("\n"))
			}
		case xml.EndElement:
			if token.Name.Space != word && token.Name.Space != strictWord {
				continue
			}
			switch token.Name.Local {
			case "t":
				inText = false
			case "p":
				_, err = text.Write([]byte("\n"))
			}
		case xml.CharData:
			if inText {
				_, err = text.Write(token)
			}
		}
		if err != nil {
			return "", err
		}
	}
}

func safeFilename(name string) bool {
	return name != "" && len(name) <= 255 && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\\\x00\r\n")
}
