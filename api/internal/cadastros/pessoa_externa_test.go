package cadastros

import (
	"strings"
	"testing"
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// TestAjustarPessoaExterna (SEG-36): a pessoa montada com texto de fora (comprador do marketplace, destinatário do XML) é cortada no
// teto de cada campo e passa pelo validar do cadastro; o e-mail longo demais é descartado em vez de cortado.
func TestAjustarPessoaExterna(t *testing.T) {
	in := AjustarPessoaExterna(PessoaInput{TipoPessoa: "PJ", Documento: "11222333000181",
		Nome: strings.Repeat("ã", 400), RazaoSocial: strings.Repeat("r", 151), Responsavel: strings.Repeat("x", 300),
		Telefone: strings.Repeat("9", 40), Celular: "+55 (11) 99999-9999 ramal " + strings.Repeat("1", 20), Fax: strings.Repeat("f", 31),
		Site: strings.Repeat("s", 300), Email: strings.Repeat("a", 250) + "@nitrous.test",
		Enderecos: []Endereco{{Principal: true, CEP: "01310100", UF: "SP", Logradouro: strings.Repeat("l", 200), Numero: strings.Repeat("9", 60),
			Complemento: strings.Repeat("c", 90), Bairro: strings.Repeat("b", 130), Cidade: strings.Repeat("c", 130)}}})
	quer := map[string]struct {
		got string
		max int
	}{
		"nome": {in.Nome, texto.MaxNome}, "razao_social": {in.RazaoSocial, texto.MaxRazaoSocial}, "responsavel": {in.Responsavel, texto.MaxNome},
		"telefone": {in.Telefone, texto.MaxTelefone}, "celular": {in.Celular, texto.MaxTelefone}, "fax": {in.Fax, texto.MaxTelefone},
		"site":       {in.Site, texto.MaxSite},
		"logradouro": {in.Enderecos[0].Logradouro, texto.MaxEndereco}, "numero": {in.Enderecos[0].Numero, texto.MaxNumeroEndereco},
		"complemento": {in.Enderecos[0].Complemento, texto.MaxComplemento}, "bairro": {in.Enderecos[0].Bairro, texto.MaxEndereco},
		"cidade": {in.Enderecos[0].Cidade, texto.MaxEndereco},
	}
	for campo, q := range quer {
		if c := utf8.RuneCountInString(q.got); c != q.max {
			t.Errorf("%s tem %d caracteres, quer %d", campo, c, q.max)
		}
		if !texto.Cabe(apperr.Fields{}, campo, q.got, q.max, "O campo") {
			t.Errorf("%s ainda não cabe no teto", campo)
		}
	}
	if in.Email != "" {
		t.Errorf("e-mail acima de %d caracteres deve ser descartado, veio %d caracteres", texto.MaxEmail, utf8.RuneCountInString(in.Email))
	}
	if in.Documento != "11222333000181" || in.TipoPessoa != "PJ" || in.Enderecos[0].CEP != "01310100" || in.Enderecos[0].UF != "SP" || !in.Enderecos[0].Principal {
		t.Errorf("documento, tipo, CEP, UF e Principal não mudam: %+v", in)
	}
}

// A pessoa que já cabe sai igual (o e-mail válido fica), e a lista de endereços do chamador não é alterada no lugar.
func TestAjustarPessoaExternaQueCabeFicaIgual(t *testing.T) {
	ends := []Endereco{{Logradouro: strings.Repeat("l", 200)}}
	curta := PessoaInput{TipoPessoa: "PF", Nome: "Ana", Telefone: "(11) 3333-4444", Email: "ana@nitrous.test"}
	got := AjustarPessoaExterna(curta)
	if got.Nome != "Ana" || got.Telefone != "(11) 3333-4444" || got.Email != "ana@nitrous.test" || got.Enderecos != nil {
		t.Errorf("pessoa que cabe não pode mudar: %+v", got)
	}
	curta.Enderecos = ends
	AjustarPessoaExterna(curta)
	if utf8.RuneCountInString(ends[0].Logradouro) != 200 {
		t.Errorf("a lista de endereços do chamador foi alterada")
	}
	maximo := strings.Repeat("a", texto.MaxEmail-len("@nitrous.test")) + "@nitrous.test"
	if AjustarPessoaExterna(PessoaInput{Email: maximo}).Email != maximo {
		t.Errorf("e-mail com exatamente %d caracteres cabe e deve ficar", texto.MaxEmail)
	}
}
