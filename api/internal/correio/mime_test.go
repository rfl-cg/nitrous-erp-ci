package correio

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

func crlf(linhas ...string) []byte { return []byte(strings.Join(linhas, "\r\n")) }

func TestLerMultipartLatin1ENomeDeAnexo(t *testing.T) {
	l := ler(crlf(
		"Authentication-Results: mx.cloudflare.net;", "\tdkim=pass header.d=cliente.test;", "\tdmarc=pass (p=reject) header.from=cliente.test;", "\tspf=softfail",
		"Authentication-Results: mx.golpe.test; dmarc=fail",
		"From: =?iso-8859-1?Q?Jos=E9?= <Jose@Cliente.test>", "To: contato@nitrous.test", "Cc: outro@cliente.test", "Reply-To: resposta@outro.test",
		"Subject: =?utf-8?Q?Re:_Or=C3=A7amento?=", "Message-ID: <m2@cliente.test>", "In-Reply-To: <m1@nitrous.test>", "References: <m0@nitrous.test> <m1@nitrous.test>",
		`Content-Type: multipart/mixed; boundary="x"`, "",
		"--x", "Content-Type: text/plain; charset=iso-8859-1", "Content-Transfer-Encoding: quoted-printable", "", "Ol=E1, segue o arquivo.",
		"--x", "Content-Type: image/png", `Content-Disposition: attachment; filename="..\\..\\etc/passwd.exe"`, "Content-Transfer-Encoding: base64", "",
		base64.StdEncoding.EncodeToString([]byte("MZ\x90\x00programa")),
		"--x--", ""))
	if l.leitura != LeituraCompleta || l.texto != "Olá, segue o arquivo." {
		t.Fatalf("leitura %q, texto %q", l.leitura, l.texto)
	}
	if l.de != "jose@cliente.test" || l.deNome != "José" || l.assunto != "Re: Orçamento" || l.replyTo != "resposta@outro.test" || l.cc != "outro@cliente.test" {
		t.Fatalf("cabeçalhos: %+v", l)
	}
	if l.messageID != "m2@cliente.test" || l.inReplyTo != "m1@nitrous.test" || len(l.referencias) != 2 {
		t.Fatalf("referências: %+v", l)
	}
	if l.dmarc != "pass" || l.dkim != "pass" || l.spf != "softfail" {
		t.Fatalf("autenticação: %q %q %q", l.dmarc, l.spf, l.dkim)
	}
	if len(l.anexos) != 1 || l.anexos[0].nome != "passwd.exe" || l.anexos[0].aviso != "executavel" {
		t.Fatalf("anexos: %+v", l.anexos)
	}
}

func TestLerSoHTML(t *testing.T) {
	l := ler(crlf("From: a@cliente.test", "Subject: x", "Content-Type: text/html; charset=utf-8", "",
		`<html><head><title>t</title><style>p{color:red}</style></head><body><p>Primeira</p><script>alert(1)</script>`,
		`<div>Segunda <a href="http://golpe.test/x">clique</a></div><img src="http://rastreio.test/p.gif"></body></html>`))
	if l.texto != "Primeira\n\nSegunda clique" {
		t.Fatalf("texto: %q", l.texto)
	}
}

func TestLerLimites(t *testing.T) {
	partes := []string{"From: a@cliente.test", "Subject: x", `Content-Type: multipart/mixed; boundary="x"`, ""}
	for i := range maxPartes + 5 {
		partes = append(partes, "--x", "Content-Type: application/octet-stream", `Content-Disposition: attachment; filename="a`+strconv.Itoa(i)+`.bin"`, "", "dados")
	}
	partes = append(partes, "--x--", "")
	l := ler(crlf(partes...))
	if l.leitura != LeituraParcial || len(l.anexos) != maxAnexos {
		t.Fatalf("partes demais: %q, %d anexos", l.leitura, len(l.anexos))
	}

	textos := []string{"From: a@cliente.test", `Content-Type: multipart/mixed; boundary="x"`, ""}
	for i := range maxPartes + 5 {
		textos = append(textos, "--x", "Content-Type: text/plain", "", "parte-"+strconv.Itoa(i))
	}
	l = ler(crlf(append(textos, "--x--", "")...))
	if l.leitura != LeituraParcial || !strings.Contains(l.texto, "parte-"+strconv.Itoa(maxPartes-1)) || strings.Contains(l.texto, "parte-"+strconv.Itoa(maxPartes)) {
		t.Fatalf("partes de texto além do limite: %q, %q", l.leitura, l.texto)
	}

	fundo := []string{"From: a@cliente.test"}
	for i := range maxProfundidade + 2 {
		b := "b" + strconv.Itoa(i)
		fundo = append(fundo, "Content-Type: multipart/mixed; boundary="+b, "", "--"+b)
	}
	if l := ler(crlf(append(fundo, "Content-Type: text/plain", "", "no fundo")...)); l.leitura == LeituraCompleta || l.texto != "" {
		t.Fatalf("profundidade: %q %q", l.leitura, l.texto)
	}

	grande := ler(append(crlf("From: a@cliente.test", "", ""), []byte(strings.Repeat("a", maxTexto+10))...))
	if grande.leitura != LeituraParcial || len(grande.texto) != maxTexto {
		t.Fatalf("texto grande: %q %d", grande.leitura, len(grande.texto))
	}
	if l := ler(crlf("From: a@cliente.test", "X-Grande: "+strings.Repeat("a", maxCabecalhos), "", "corpo")); l.leitura != LeituraIlegivel {
		t.Fatalf("cabeçalhos grandes: %q", l.leitura)
	}
	if l := ler([]byte("isto não é um e-mail")); l.leitura != LeituraIlegivel {
		t.Fatalf("lixo: %q", l.leitura)
	}
	if l := ler(crlf("From: a@cliente.test", `Content-Type: multipart/mixed; boundary="x"`, "", "sem fronteira nenhuma")); l.leitura != LeituraIlegivel {
		t.Fatalf("multipart quebrado: %q", l.leitura)
	}
}

func TestAutenticacaoSoDoPrimeiroCampoDaCloudflare(t *testing.T) {
	for nome, msg := range map[string][]byte{
		"comentário aninhado": crlf("Authentication-Results: mx.cloudflare.net; spf=pass (a (b) ; dmarc=pass)", "From: a@b.test", "", "x"),
		"outro servidor":      crlf("Authentication-Results: mx.golpe.test; dmarc=pass", "From: a@b.test", "", "x"),
		"no corpo":            crlf("From: a@b.test", "", "Authentication-Results: mx.cloudflare.net; dmarc=pass"),
		"dentro de aspas":     crlf(`Authentication-Results: mx.cloudflare.net; spf=pass smtp.mailfrom="x;dmarc=pass"@b.test`, "From: a@b.test", "", "x"),
		"dois remetentes":     crlf("Authentication-Results: mx.cloudflare.net; dmarc=pass", "From: a@b.test, c@d.test", "", "x"),
		"dois campos From":    crlf("Authentication-Results: mx.cloudflare.net; dmarc=pass", "From: a@b.test", "From: c@d.test", "", "x"),
		"sem o campo nenhum":  crlf("From: a@b.test", "", "x"),
		"primeiro é o golpe":  crlf("Authentication-Results: mx.golpe.test; dmarc=pass", "Authentication-Results: mx.cloudflare.net; dmarc=pass", "From: a@b.test", "", "x"),
	} {
		if l := ler(msg); l.dmarc != "" {
			t.Errorf("%s: dmarc %q", nome, l.dmarc)
		}
	}
}

func TestAssuntoBase(t *testing.T) {
	for in, quer := range map[string]string{"Re: Fwd: Pedido 12": "pedido 12", "RES: pedido 12": "pedido 12", "Pedido: 12": "pedido: 12", "": ""} {
		if got := assuntoBase(in); got != quer {
			t.Errorf("%q → %q", in, got)
		}
	}
}

func TestLerSemControleDeDirecaoESemCabecaFechada(t *testing.T) {
	const rlo = "\u202e"
	l := ler(crlf("From: Ana"+rlo+" <a"+rlo+"na@cliente.test>", "To: con"+rlo+"tato@nitrous.test", "Subject: nota"+rlo+"fdp",
		`Content-Type: multipart/mixed; boundary="x"`, "",
		"--x", "Content-Type: text/html", "", "<html><head><meta charset=utf-8><p>Texto sem fechar a cabeça</p>",
		"--x", `Content-Disposition: attachment; filename="a`+rlo+`fdp.exe"`, "", "dados", "--x--", ""))
	campos := []string{l.de, l.deNome, l.para, l.assunto, l.texto}
	for _, a := range l.anexos {
		campos = append(campos, a.nome)
	}
	for _, c := range campos {
		if strings.Contains(c, rlo) {
			t.Errorf("controle de direção em %q", c)
		}
	}
	if l.texto != "Texto sem fechar a cabeça" || len(l.anexos) != 1 {
		t.Fatalf("texto %q, %d anexos", l.texto, len(l.anexos))
	}
}
