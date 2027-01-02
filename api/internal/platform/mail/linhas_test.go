package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"net/textproto"
	"strings"
	"testing"
)

// Partes de uma mensagem já decodificadas: «tipo» → conteúdo (anexos pelo nome do arquivo).
func decodificar(t *testing.T, cabecalho textproto.MIMEHeader, corpo io.Reader, partes map[string]string) {
	t.Helper()
	tipo, params, err := mime.ParseMediaType(cabecalho.Get("Content-Type"))
	if err != nil {
		t.Fatalf("Content-Type %q: %v", cabecalho.Get("Content-Type"), err)
	}
	if strings.HasPrefix(tipo, "multipart/") {
		r := multipart.NewReader(corpo, params["boundary"])
		for {
			p, err := r.NextPart() // desfaz o quoted-printable sozinho
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			decodificar(t, p.Header, p, partes)
		}
	}
	b, err := io.ReadAll(corpo)
	if err != nil {
		t.Fatal(err)
	}
	if strings.EqualFold(cabecalho.Get("Content-Transfer-Encoding"), "base64") {
		if b, err = base64.StdEncoding.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(string(b))); err != nil {
			t.Fatal(err)
		}
	}
	chave := tipo
	if _, d, err := mime.ParseMediaType(cabecalho.Get("Content-Disposition")); err == nil && d["filename"] != "" {
		chave, _ = new(mime.WordDecoder).DecodeHeader(d["filename"])
	}
	partes[chave] = string(b)
}

// RFC 5322/5321: nenhuma linha passa de 998 octetos, em nenhum tipo de mensagem, e o conteúdo chega igual.
func TestMailCabecalhoELinhasDentroDoLimite(t *testing.T) {
	paragrafo := strings.Repeat("Informação de preço e condições = 100% ", 60) // mais de 2.000 octetos sem quebra
	semEspaco := strings.Repeat("x", 2500)
	nomeLongo := strings.Repeat("relatório de vendas ", 12) + ".pdf"
	anexo := strings.Repeat("conteúdo do anexo ", 500)
	var copias []string
	for i := range 10 {
		copias = append(copias, strings.Repeat("c", 60)+string(rune('a'+i))+"@"+strings.Repeat("d", 50)+".nitrous.test")
	}
	casos := []struct {
		nome, assunto string
		m             Msg
		esperado      map[string]string
	}{
		{"texto com parágrafo longo", "Re: " + strings.Repeat("orçamento ação ", 60), Msg{Corpo: paragrafo + "\nfim \n" + semEspaco},
			map[string]string{"text/plain": paragrafo + "\r\nfim \r\n" + semEspaco}},
		{"assunto longo sem acento", strings.Repeat("assunto longo ", 90), Msg{Corpo: "oi"}, map[string]string{"text/plain": "oi"}},
		{"assunto longo sem espaço", "Re: " + strings.Repeat("a", 990), Msg{Corpo: "oi"}, map[string]string{"text/plain": "oi"}},
		{"assunto sem espaço maior que a linha", strings.Repeat("z", 1500), Msg{Corpo: "oi"}, map[string]string{"text/plain": "oi"}},
		{"só HTML", "Aviso", Msg{HTML: "<p>" + paragrafo + "</p>"}, map[string]string{"text/html": "<p>" + paragrafo + "</p>"}},
		{"texto, anexo e cópias", "Relatório", Msg{Corpo: paragrafo, Cc: copias, Anexos: []Anexo{{Nome: nomeLongo, Tipo: "application/pdf", Dados: []byte(anexo)}}},
			map[string]string{"text/plain": paragrafo, nomeLongo: anexo}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			c.m.Para, c.m.Assunto = "destino@nitrous.test", c.assunto
			cab, _, err := cabecalho(netmail.Address{Name: "Nitrous", Address: "contato@nitrous.test"}, c.m.Para, "", c.m.Assunto, "nitrous.test")
			if err != nil {
				t.Fatal(err)
			}
			if cab, _, err = complementar(cab, c.m); err != nil {
				t.Fatal(err)
			}
			crua := MontarConta(cab, c.m)
			for i, linha := range bytes.Split(crua, []byte("\n")) {
				if n := len(bytes.TrimSuffix(linha, []byte("\r"))); n > 998 {
					t.Fatalf("linha %d com %d octetos: %.80s", i+1, n, linha)
				}
			}
			lida, err := netmail.ReadMessage(bytes.NewReader(crua))
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := new(mime.WordDecoder).DecodeHeader(lida.Header.Get("Subject")); got != strings.TrimSpace(c.assunto) {
				t.Fatalf("assunto (%d) = %q", len(got), got)
			}
			if len(c.m.Cc) > 0 {
				if l, err := lida.Header.AddressList("Cc"); err != nil || len(l) != len(c.m.Cc) {
					t.Fatalf("cópias: %v (%v)", l, err)
				}
			}
			partes := map[string]string{}
			corpo := io.Reader(lida.Body)
			if strings.EqualFold(lida.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
				corpo = quotedprintable.NewReader(corpo)
			}
			decodificar(t, textproto.MIMEHeader(lida.Header), corpo, partes)
			for tipo, esperado := range c.esperado {
				if partes[tipo] != esperado {
					t.Fatalf("%s: %d octetos, esperados %d", tipo, len(partes[tipo]), len(esperado))
				}
			}
		})
	}
}
