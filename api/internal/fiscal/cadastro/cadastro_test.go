package cadastro

import (
	"strings"
	"testing"

	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/endereco"
)

// campos é a parte sem ponteiros, para montar os casos.
type campos struct {
	Nome, Documento, IM, Email, Telefone                                      string
	CEP, Logradouro, Numero, Complemento, Bairro, Cidade, UF, CodigoMunicipio string
}

func (c *campos) parte() Parte {
	return Parte{Nome: &c.Nome, Documento: &c.Documento, IM: &c.IM, Email: &c.Email, Telefone: &c.Telefone,
		CEP: &c.CEP, Logradouro: &c.Logradouro, Numero: &c.Numero, Complemento: &c.Complemento, Bairro: &c.Bairro,
		Cidade: &c.Cidade, UF: &c.UF, CodigoMunicipio: &c.CodigoMunicipio}
}

// antigo é a regra como estava escrita em `resolverDestinatario` e `resolverTomador` antes do DUP-179 (cópia fiel, só para a prova).
func antigo(out campos, l linha, end endereco.Endereco, achouEnd bool) campos {
	pre := func(dst *string, v string) {
		if strings.TrimSpace(*dst) == "" {
			*dst = v
		}
	}
	if l.razao != "" {
		pre(&out.Nome, l.razao)
	}
	pre(&out.Nome, l.nome)
	pre(&out.Documento, l.doc)
	pre(&out.IM, l.im)
	pre(&out.Email, l.email)
	pre(&out.Telefone, l.tel)
	if achouEnd {
		if (strings.TrimSpace(out.Cidade) == "" || ibge.Normalizar(out.Cidade) == ibge.Normalizar(end.Cidade)) && (strings.TrimSpace(out.UF) == "" || strings.EqualFold(strings.TrimSpace(out.UF), end.UF)) {
			pre(&out.CodigoMunicipio, end.CodigoIBGE)
		}
		pre(&out.CEP, end.CEP)
		pre(&out.Logradouro, end.Logradouro)
		pre(&out.Numero, end.Numero)
		pre(&out.Complemento, end.Complemento)
		pre(&out.Bairro, end.Bairro)
		pre(&out.Cidade, end.Cidade)
		pre(&out.UF, end.UF)
	}
	return out
}

var cadastroCompleto = linha{nome: "Fulano de Tal", razao: "Fulano Comércio Ltda", doc: "11222333000181", im: "123", email: "fulano@nitrous.test", tel: "11999990000"}
var enderecoCompleto = endereco.Endereco{CEP: "01310100", Logradouro: "Av. Paulista", Numero: "1000", Complemento: "sala 1", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP", CodigoIBGE: "3550308"}

func TestCompletarPreencheSoOQueVeioVazio(t *testing.T) {
	casos := []struct {
		nome     string
		nota     campos
		cad      linha
		end      endereco.Endereco
		comEnd   bool
		esperado campos
	}{
		{"nota vazia recebe tudo do cadastro", campos{}, cadastroCompleto, enderecoCompleto, true, campos{
			Nome: "Fulano Comércio Ltda", Documento: "11222333000181", IM: "123", Email: "fulano@nitrous.test", Telefone: "11999990000",
			CEP: "01310100", Logradouro: "Av. Paulista", Numero: "1000", Complemento: "sala 1", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP", CodigoMunicipio: "3550308"}},
		{"sem razão social o nome do cadastro vale", campos{}, linha{nome: "Fulano de Tal"}, endereco.Endereco{}, false, campos{Nome: "Fulano de Tal"}},
		{"só espaços conta como vazio", campos{Nome: "  ", Email: " \t"}, cadastroCompleto, endereco.Endereco{}, false, campos{
			Nome: "Fulano Comércio Ltda", Documento: "11222333000181", IM: "123", Email: "fulano@nitrous.test", Telefone: "11999990000"}},
		{"nota toda informada não muda", campos{
			Nome: "Outro Nome", Documento: "99", IM: "9", Email: "x@nitrous.test", Telefone: "1", CEP: "1", Logradouro: "R. A", Numero: "2", Complemento: "c", Bairro: "B", Cidade: "Santos", UF: "SP", CodigoMunicipio: "3548500"},
			cadastroCompleto, enderecoCompleto, true, campos{
				Nome: "Outro Nome", Documento: "99", IM: "9", Email: "x@nitrous.test", Telefone: "1", CEP: "1", Logradouro: "R. A", Numero: "2", Complemento: "c", Bairro: "B", Cidade: "Santos", UF: "SP", CodigoMunicipio: "3548500"}},
		{"parcial: completa o que falta", campos{Nome: "Meu Nome", Cidade: "SAO PAULO", UF: "sp"}, cadastroCompleto, enderecoCompleto, true, campos{
			Nome: "Meu Nome", Documento: "11222333000181", IM: "123", Email: "fulano@nitrous.test", Telefone: "11999990000",
			CEP: "01310100", Logradouro: "Av. Paulista", Numero: "1000", Complemento: "sala 1", Bairro: "Bela Vista", Cidade: "SAO PAULO", UF: "sp", CodigoMunicipio: "3550308"}},
		{"cidade diferente da do cadastro: sem código do município", campos{Cidade: "Santos"}, cadastroCompleto, enderecoCompleto, true, campos{
			Nome: "Fulano Comércio Ltda", Documento: "11222333000181", IM: "123", Email: "fulano@nitrous.test", Telefone: "11999990000",
			CEP: "01310100", Logradouro: "Av. Paulista", Numero: "1000", Complemento: "sala 1", Bairro: "Bela Vista", Cidade: "Santos", UF: "SP"}},
		{"UF diferente da do cadastro: sem código do município", campos{UF: "RJ"}, cadastroCompleto, enderecoCompleto, true, campos{
			Nome: "Fulano Comércio Ltda", Documento: "11222333000181", IM: "123", Email: "fulano@nitrous.test", Telefone: "11999990000",
			CEP: "01310100", Logradouro: "Av. Paulista", Numero: "1000", Complemento: "sala 1", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "RJ"}},
		{"pessoa sem endereço: só os dados da pessoa", campos{}, cadastroCompleto, endereco.Endereco{}, false, campos{
			Nome: "Fulano Comércio Ltda", Documento: "11222333000181", IM: "123", Email: "fulano@nitrous.test", Telefone: "11999990000"}},
		{"cadastro vazio não apaga o que a nota trouxe", campos{Nome: "Meu Nome", Documento: "123"}, linha{}, endereco.Endereco{}, true, campos{Nome: "Meu Nome", Documento: "123"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := c.nota
			completar(got.parte(), c.cad, c.end, c.comEnd)
			if got != c.esperado {
				t.Fatalf("completar =\n%+v\nquer\n%+v", got, c.esperado)
			}
			if velho := antigo(c.nota, c.cad, c.end, c.comEnd); velho != got {
				t.Fatalf("a regra nova diverge da antiga:\nnova  %+v\nantiga %+v", got, velho)
			}
		})
	}
}

func TestCompletarIgnoraCampoQueANotaNaoTem(t *testing.T) {
	var nome string
	completar(Parte{Nome: &nome}, cadastroCompleto, enderecoCompleto, true) // os demais ponteiros são nulos: sem pânico
	if nome != "Fulano Comércio Ltda" {
		t.Fatalf("nome = %q", nome)
	}
}

func TestPreencherVazio(t *testing.T) {
	for _, c := range []struct{ dst, v, quer string }{{"", "x", "x"}, {" \t", "x", "x"}, {"a", "x", "a"}, {"", "", ""}} {
		d := c.dst
		PreencherVazio(&d, c.v)
		if d != c.quer {
			t.Errorf("PreencherVazio(%q, %q) = %q, quer %q", c.dst, c.v, d, c.quer)
		}
	}
}
