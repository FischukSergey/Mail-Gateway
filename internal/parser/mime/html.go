package mime

import (
	"io"
	"strings"

	"golang.org/x/net/html"
)

// VisibleText извлекает видимый текст HTML и пропускает script/style.
// Ссылки и внешние ресурсы не открываются: токенайзер читает только переданный поток.
func VisibleText(r io.Reader) (string, error) {
	z := html.NewTokenizer(r)
	var b strings.Builder
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return strings.Join(strings.Fields(b.String()), " "), nil
			}
			return "", z.Err()
		case html.StartTagToken:
			name, _ := z.TagName()
			if isHiddenTag(string(name)) {
				skip++
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if isHiddenTag(string(name)) && skip > 0 {
				skip--
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
				b.WriteByte(' ')
			}
		}
	}
}

func isHiddenTag(name string) bool {
	switch strings.ToLower(name) {
	case "script", "style":
		return true
	default:
		return false
	}
}
