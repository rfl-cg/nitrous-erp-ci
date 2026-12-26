package mail

import (
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"strings"
	"testing"
)

func TestLogomarcaEmail(t *testing.T) {
	m := Msg{Corpo: "Texto <teste>"}
	if got := ComLogomarca(m, ""); got.HTML != "" || len(got.Anexos) != 0 {
		t.Fatal("mudou email sem logo")
	}
	m = ComLogomarca(m, "data:image/png;base64,aW1hZ2Vt")
	raw := montar(nil, m)
	for _, want := range []string{"multipart/related", "Content-ID: <logomarca>", "Content-Disposition: inline", "cid:logomarca", "&lt;teste&gt;"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("faltou %s", want)
		}
	}
}

func TestLogomarcaEmailLinkClicavel(t *testing.T) {
	m := ComLogomarca(Msg{Corpo: "Veja: https://app.nitrous.test/c/abc?x=1&y=2. Obrigado <b>"}, "data:image/png;base64,aW1hZ2Vt")
	for _, want := range []string{`<a href="https://app.nitrous.test/c/abc?x=1&amp;y=2">https://app.nitrous.test/c/abc?x=1&amp;y=2</a>. Obrigado &lt;b&gt;`} {
		if !strings.Contains(m.HTML, want) {
			t.Fatalf("faltou %s em %s", want, m.HTML)
		}
	}
}

func TestLogomarcaEmailLinkTerminaEmEcomercial(t *testing.T) {
	m := ComLogomarca(Msg{Corpo: "Abra https://app.nitrous.test/c?a=1& agora"}, "data:image/png;base64,aW1hZ2Vt")
	want := `<a href="https://app.nitrous.test/c?a=1&amp;">https://app.nitrous.test/c?a=1&amp;</a> agora`
	if !strings.Contains(m.HTML, want) {
		t.Fatalf("faltou %s em %s", want, m.HTML)
	}
}

// Logo + XML: multipart/mixed { multipart/related { html, imagem }, xml }.
func TestLogomarcaEmailComXMLEstrutura(t *testing.T) {
	m := ComLogomarca(Msg{Corpo: "Segue a nota"}, "data:image/png;base64,aW1hZ2Vt")
	m.Anexos = append(m.Anexos, Anexo{Nome: "n.xml", Tipo: "application/xml", Dados: []byte("<a/>")})
	raw := montar([]string{"Subject: x", "MIME-Version: 1.0"}, m)
	msg, err := netmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	tipo, par, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || tipo != "multipart/mixed" {
		t.Fatalf("raiz = %s (%v)", tipo, err)
	}
	mr := multipart.NewReader(msg.Body, par["boundary"])
	p1, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	tipo1, par1, _ := mime.ParseMediaType(p1.Header.Get("Content-Type"))
	if tipo1 != "multipart/related" || par1["type"] != "text/html" {
		t.Fatalf("1ª parte = %s %v", tipo1, par1)
	}
	rr := multipart.NewReader(p1, par1["boundary"])
	var tipos []string
	for {
		p, err := rr.NextPart()
		if err != nil {
			break
		}
		tp, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		tipos = append(tipos, tp)
	}
	if strings.Join(tipos, ",") != "text/html,image/png" {
		t.Fatalf("related = %v", tipos)
	}
	p2, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if tp, _, _ := mime.ParseMediaType(p2.Header.Get("Content-Type")); tp != "application/xml" {
		t.Fatalf("2ª parte = %s", tp)
	}
	if _, err := mr.NextPart(); err == nil {
		t.Fatal("sobrou parte")
	}
}
