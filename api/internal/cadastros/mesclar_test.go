package cadastros

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestChaveNomeIgnoraOrdemAcentoEPreposicao(t *testing.T) {
	if chaveNome("Maria da Silva Souza") != chaveNome("SOUZA, María  da Silva") {
		t.Fatalf("%q != %q", chaveNome("Maria da Silva Souza"), chaveNome("SOUZA, María  da Silva"))
	}
	if chaveNome("João de Deus") == chaveNome("João Deus Filho") {
		t.Fatal("nomes diferentes não podem bater")
	}
}

func TestChaveTelefone(t *testing.T) {
	if chaveTelefone("(75) 98888-7777") != chaveTelefone("+55 75 98888-7777") {
		t.Fatal("o código do país não pode contar")
	}
	for _, ruim := range []string{"", "12345", "000000000", "11111111111"} {
		if chaveTelefone(ruim) != "" {
			t.Fatalf("%q não é um telefone confiável", ruim)
		}
	}
}

func TestAgruparDuplicadosSemRepetirGrupoMaisFraco(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	grupos, _ := agruparDuplicados([]candidato{
		{id: a, tipo: "PF", doc: "52998224725", fones: []string{"7588887777"}, nomes: []string{chaveNome("Maria da Silva")}},
		{id: b, tipo: "PF", doc: "52998224725", fones: []string{"7588887777"}, nomes: []string{chaveNome("Maria da Silva")}},
		{id: c, tipo: "PF", fones: []string{"7599990000"}, nomes: []string{chaveNome("Outra Pessoa Qualquer")}},
	})
	if len(grupos) != 1 || grupos[0].motivo != MotivoDocumento || len(grupos[0].ids) != 2 {
		t.Fatalf("o par que já bate no documento não reaparece por telefone ou nome: %+v", grupos)
	}
}

func TestAgruparDuplicadosTelefoneDeCentralNaoVira(t *testing.T) {
	var cs []candidato
	for i := 0; i < maxPessoasPorTelefone+1; i++ {
		cs = append(cs, candidato{id: uuid.New(), tipo: "PJ", fones: []string{"7532210000"}})
	}
	if g, _ := agruparDuplicados(cs); len(g) != 0 {
		t.Fatalf("telefone repetido demais é de central, não de duplicado: %+v", g)
	}
}

func TestParesNomeParecido(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	g, truncado := paresNomeParecido([]candidato{
		{id: a, tipo: "PF", nomes: []string{chaveNome("Joaquim Pereira Lima")}},
		{id: b, tipo: "PF", nomes: []string{chaveNome("Joaquim Pereira Lina")}},
		{id: c, tipo: "PJ", nomes: []string{chaveNome("Joaquim Pereira Lins")}}, // outro tipo de pessoa
	})
	if len(g) != 1 || len(g[0].ids) != 2 || truncado {
		t.Fatalf("esperava só o par PF: %+v", g)
	}
	// erro na primeira palavra não é achado (o bloco é pela primeira palavra)
	if g, _ := paresNomeParecido([]candidato{
		{id: a, tipo: "PF", nomes: []string{"joaquim pereira lima"}},
		{id: b, tipo: "PF", nomes: []string{"joaqiim pereira lima"}},
	}); len(g) != 0 {
		t.Fatalf("primeira palavra diferente fica de fora: %+v", g)
	}
}

func pessoaTeste(cod int64, nome string, in PessoaInput) Pessoa {
	in.Nome = nome
	in.TipoPessoa = "PF"
	return Pessoa{PessoaInput: in, ID: uuid.New(), Codigo: cod}
}

func TestMesclarEntradaPadraoEEscolhas(t *testing.T) {
	d := pessoaTeste(1, "Destino", PessoaInput{Telefone: "111", Observacoes: "do destino"})
	o := pessoaTeste(2, "Origem", PessoaInput{Telefone: "222", Celular: "333", Email: "o@nitrous.test", Observacoes: "do origem"})
	f, r, err := mesclarEntrada(d, o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.Nome != "Destino" || f.Telefone != "111" {
		t.Fatalf("o valor do destino vale quando preenchido: %+v", f)
	}
	if f.Celular != "333" || f.Email != "o@nitrous.test" {
		t.Fatalf("o vazio do destino é preenchido pelo absorvido: %+v", f)
	}
	if !strings.Contains(f.Observacoes, "do destino") || !strings.Contains(f.Observacoes, "do origem") || !r.ObservacoesJuntas {
		t.Fatalf("as observações dos dois ficam: %q", f.Observacoes)
	}
	f, _, err = mesclarEntrada(d, o, map[string]string{"telefone": "origem", "observacoes": "destino", "nome": "origem"})
	if err != nil {
		t.Fatal(err)
	}
	if f.Telefone != "222" || f.Nome != "Origem" || f.Observacoes != "do destino" {
		t.Fatalf("as escolhas valem: %+v", f)
	}
	for _, ruim := range []map[string]string{{"naoexiste": "origem"}, {"nome": "talvez"}} {
		if _, _, err := mesclarEntrada(d, o, ruim); err == nil {
			t.Fatalf("escolha inválida deveria falhar: %v", ruim)
		}
	}
}

func TestJuntarContatosEEnderecosNaoRepetem(t *testing.T) {
	cs, n := juntarContatos(
		[]Contato{{Valor: "(75) 99999-0000"}},
		[]Contato{{Valor: "75999990000"}, {Valor: "Financeiro@Nitrous.test"}, {Valor: "financeiro@nitrous.test"}, {Valor: " "}})
	if len(cs) != 2 || n != 1 {
		t.Fatalf("contatos: %+v %d", cs, n)
	}
	es, n := juntarEnderecos(
		[]Endereco{{CEP: "44001-000", Logradouro: "Rua das Flores", Numero: "120"}},
		[]Endereco{{CEP: "44001000", Logradouro: "RUA DAS FLORES", Numero: "120", Principal: true}, {CEP: "44002-111", Logradouro: "Av. Getúlio Vargas", Numero: "9", Principal: true}})
	if len(es) != 2 || n != 1 || !es[0].Principal || es[1].Principal {
		t.Fatalf("endereços: %+v %d", es, n)
	}
}
