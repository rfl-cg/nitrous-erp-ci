package pdfkittest

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
	"strconv"
)

var streamPDF = regexp.MustCompile(`/Filter /FlateDecode /Length (\d+)>>\nstream\n`)

// Paginas devolve o conteúdo desenhado de cada página de um PDF gerado pelo fpdf (os streams Flate, na ordem das páginas):
// operadores de texto, retângulos e linhas. Serve aos testes que conferem o que sai na folha (texto presente ou proibido).
func Paginas(pdf []byte) ([]string, error) {
	var out []string
	for _, m := range streamPDF.FindAllSubmatchIndex(pdf, -1) {
		n, _ := strconv.Atoi(string(pdf[m[2]:m[3]]))
		if m[1]+n > len(pdf) {
			return nil, fmt.Errorf("stream truncado")
		}
		r, err := zlib.NewReader(bytes.NewReader(pdf[m[1] : m[1]+n]))
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	return out, nil
}
