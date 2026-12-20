package entradaxml

import (
	"strconv"
	"testing"
	"time"
)

// O mesmo vetor do worker.test.js: se um lado mudar o formato da assinatura, os dois testes quebram.
func TestAssinarVetorDoWorker(t *testing.T) {
	got := Assinar([]byte("segredo-de-vetor"), "1700000000", []byte(`{"a":1}`))
	if got != "c3345f29c9fcf1d3b9e60c2780e3f6952bef8066144a32563c4849db6306c03c" {
		t.Fatalf("assinatura = %s", got)
	}
}

func TestAssinaturaValidaJanela(t *testing.T) {
	agora := time.Unix(1700000000, 0)
	s := &Service{cfg: Config{Segredo: []byte("segredo-de-vetor-com-mais-de-32-caracteres")}, agora: func() time.Time { return agora }}
	corpo := []byte(`{"a":1}`)
	ok := func(at time.Time) bool {
		c := strconv.FormatInt(at.Unix(), 10)
		return s.assinaturaValida(c, Assinar(s.cfg.Segredo, c, corpo), corpo)
	}
	if !ok(agora) || !ok(agora.Add(-4*time.Minute)) {
		t.Fatal("carimbo dentro da janela deveria valer")
	}
	if ok(agora.Add(-6*time.Minute)) || ok(agora.Add(2*time.Minute)) {
		t.Fatal("carimbo fora da janela deveria ser recusado")
	}
	if s.assinaturaValida("1700000000", Assinar(s.cfg.Segredo, "1700000000", []byte("outro")), corpo) {
		t.Fatal("corpo alterado deveria ser recusado")
	}
}

func TestMascararERemetentes(t *testing.T) {
	if got := MascararRemetente("Vendas <Vendas@Fornecedor.com.br>"); got != "ve***@for***.com.br" {
		t.Fatalf("máscara: %s", got)
	}
	if MascararRemetente("sem-arroba") != "***" {
		t.Fatal("endereço sem @")
	}
	l := []string{"a@b.test", "@c.test"}
	if !remetenteConfiavel(l, "A@B.test") || !remetenteConfiavel(l, "x@c.test") || remetenteConfiavel(l, "x@d.test") || remetenteConfiavel(nil, "qualquer@x.test") {
		t.Fatal("lista de confiáveis")
	}
	if codigoDe("Nome <xml-abcdefghijklmnop@entrada.test>") != "abcdefghijklmnop" || codigoDe("xml-curto@x") != "" || codigoDe("abcdefghijklmnop@x") != "" {
		t.Fatal("código do endereço")
	}
}
