package pdfkit

import (
	"bytes"
	"strconv"
	"testing"

	"nitrous/api/internal/platform/qr"
)

func TestLogoInvalidaNaoQuebra(t *testing.T) {
	p := NovaA4(8, true)
	p.AddPage()
	for _, d := range []string{"", "sem-base64", "data:image/gif;base64,AAAA", "data:image/png;base64,@@@", "data:image/png;base64,AAAA"} {
		if p.Logo("x", d) != nil {
			t.Fatalf("logomarca inválida %q deveria devolver nil", d)
		}
		if p.Error() != nil {
			t.Fatalf("o erro do fpdf deveria ser limpo para %q: %v", d, p.Error())
		}
	}
}

func TestQRMatrizVaziaNaoDesenha(t *testing.T) {
	p := NovaA4(8, true)
	p.AddPage()
	p.QR(nil, 10, 10, 30)
	p.QR(qr.Matriz{}, 10, 10, 30)
	var b bytes.Buffer
	if err := p.Output(&b); err != nil || !bytes.HasPrefix(b.Bytes(), []byte("%PDF-")) {
		t.Fatalf("PDF: %v", err)
	}
}

func TestNovaOrientacaoERodape(t *testing.T) {
	r := Nova("L", 10, true)
	if w, h := r.GetPageSize(); w <= h {
		t.Fatalf("paisagem deveria ser mais larga que alta: %v x %v", w, h)
	}
	a4 := NovaA4(10, true)
	if w, h := a4.GetPageSize(); w >= h {
		t.Fatalf("retrato deveria ser mais alto que largo: %v x %v", w, h)
	}
	r.SetCreationDate(DataFixa)
	r.SetFooterFunc(r.Rodape(-9, [3]int{110, 118, 130},
		CelulaRodape{Alinhamento: "L", Texto: func(int) string { return "Nitrous ERP" }},
		CelulaRodape{Alinhamento: "R", Texto: func(n int) string { return "Página " + strconv.Itoa(n) }}))
	r.AddPage()
	r.AddPage()
	if r.PageNo() != 2 {
		t.Fatalf("PageNo = %d", r.PageNo())
	}
	var b bytes.Buffer
	if err := r.Output(&b); err != nil || !bytes.HasPrefix(b.Bytes(), []byte("%PDF-")) {
		t.Fatalf("PDF: %v", err)
	}
}
