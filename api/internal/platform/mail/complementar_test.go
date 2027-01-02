package mail

import (
	"errors"
	"io"
	netmail "net/mail"
	"net/textproto"
	"slices"
	"strings"
	"testing"
)

// CD-35: os campos novos de Msg não mudam nada para quem não os usa (o cabeçalho sai byte a byte igual) e não deixam injetar linha.
func TestCabecalhoComplementar(t *testing.T) {
	fixarCabecalho(t)
	de := netmail.Address{Address: "contato@nitrous.test"}
	montado := func() []string {
		h, _, err := cabecalho(de, "ana@nitrous.test", "", "Oi", "")
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h, copias, err := complementar(montado(), Msg{Para: "ana@nitrous.test", Assunto: "Oi"})
	if err != nil || len(copias) != 0 || strings.Join(h, "\r\n") != strings.Join(montado(), "\r\n") {
		t.Fatalf("sem campos novos o cabeçalho mudou: %q (%v)", h, err)
	}
	h, copias, err = complementar(montado(), Msg{Cc: []string{"Bia <bia@nitrous.test>"}, MessageID: "novo@nitrous.test", InReplyTo: "a@nitrous.test",
		Referencias: []string{"r@nitrous.test", "a@nitrous.test"}})
	if err != nil || !slices.Equal(copias, []string{"bia@nitrous.test"}) {
		t.Fatalf("cópias %q (%v)", copias, err)
	}
	texto := strings.Join(h, "\r\n")
	for _, linha := range []string{`Cc: "Bia" <bia@nitrous.test>`, "Message-ID: <novo@nitrous.test>", "In-Reply-To: <a@nitrous.test>", "References: <r@nitrous.test>\r\n <a@nitrous.test>"} {
		if !strings.Contains(texto, linha) {
			t.Fatalf("falta %q em %q", linha, texto)
		}
	}
	if strings.Count(texto, "Message-ID:") != 1 {
		t.Fatalf("Message-ID repetido: %q", texto)
	}
	for _, ruim := range []Msg{{Cc: []string{"a@nitrous.test\r\nBcc: x@nitrous.test"}}, {MessageID: "a@b\r\nBcc: x"}, {InReplyTo: "<a@nitrous.test>"}, {Referencias: []string{"sha256:abc"}}} {
		if _, _, err := complementar(montado(), ruim); err == nil {
			t.Fatalf("aceitou %+v", ruim)
		}
	}
}

// Falha sem resposta do servidor é «incerta» (a mensagem pode ter saído); recusa com código não é.
func TestEnvioIncertoSoSemResposta(t *testing.T) {
	frase := errors.New("não foi possível enviar a mensagem")
	if e := incerto(frase, io.ErrUnexpectedEOF); !errors.Is(e, ErrEnvioIncerto) || e.Error() != frase.Error() {
		t.Fatalf("sem resposta: %v", e)
	}
	if e := incerto(frase, &textproto.Error{Code: 554}); errors.Is(e, ErrEnvioIncerto) {
		t.Fatalf("recusado: %v", e)
	}
	if !IDDeMensagemValido("a@b") || IDDeMensagemValido("sha256:1") {
		t.Fatal("formato do identificador")
	}
}
