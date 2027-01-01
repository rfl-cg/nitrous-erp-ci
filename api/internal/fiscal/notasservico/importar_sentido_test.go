package notasservico

// TEST-125: de que lado da NFS-e importada a empresa está e que natureza a nota recebe. Sem banco; CNPJs fictícios.

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal/nfse"
)

func TestDecidirSentidoDaNFSeImportada(t *testing.T) {
	const cnpjA, cnpjB, fora = "11222333000181", "11444777000161", "99888777000100"
	a, a2, b, semDoc := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	lojas := []lojaCNPJ{{ID: semDoc}, {ID: a, CNPJ: cnpjA}, {ID: a2, CNPJ: cnpjA}, {ID: b, CNPJ: cnpjB}}
	nota := func(prest, toma string) *nfse.Lida {
		l := &nfse.Lida{Prestador: nfse.Pessoa{CNPJ: prest}}
		if toma != "-" { // "-": nota sem tomador
			l.Tomador = &nfse.Pessoa{CNPJ: toma}
		}
		return l
	}
	notaCPF := func(prest string) *nfse.Lida { return &nfse.Lida{Prestador: nfse.Pessoa{CPF: prest}} }
	for _, c := range []struct {
		nome           string
		l              *nfse.Lida
		lojas          []lojaCNPJ
		ativa          uuid.UUID
		pedido         string
		sentido        string
		loja           uuid.UUID
		trechoDaRecusa string
	}{
		{"sem loja com CNPJ", nota(cnpjA, fora), nil, a, "auto", "", uuid.Nil, "Nenhuma loja da empresa tem CNPJ"},
		{"prestadora é emitida", nota(cnpjB, fora), lojas, a, "auto", SentidoEmitida, b, ""},
		{"tomadora é tomada", nota(fora, cnpjB), lojas, a, "auto", SentidoTomada, b, ""},
		{"nas duas pontas, a emissão pesa mais", nota(cnpjA, cnpjB), lojas, b, "auto", SentidoEmitida, a, ""},
		{"nas duas pontas, pedindo tomada", nota(cnpjA, cnpjB), lojas, a, SentidoTomada, SentidoTomada, b, ""},
		{"mesmo CNPJ em duas lojas vale a ativa", nota(cnpjA, fora), lojas, a2, "auto", SentidoEmitida, a2, ""},
		{"mesmo CNPJ e ativa de outro, vale a primeira", nota(cnpjA, fora), lojas, b, "auto", SentidoEmitida, a, ""},
		{"CNPJ formatado no XML", nota("11.444.777/0001-61", ""), lojas, a, SentidoEmitida, SentidoEmitida, b, ""},
		{"sem tomador", nota(cnpjB, "-"), lojas, a, "", SentidoEmitida, b, ""},
		{"documento vazio não casa com loja sem CNPJ", nota("", ""), lojas, semDoc, "auto", "", uuid.Nil, "Nem o prestador nem o tomador"},
		{"de outra empresa", nota(fora, "-"), lojas, a, "auto", "", uuid.Nil, "(CPF/CNPJ): a nota é de outra empresa"},
		{"pede emitida sem ser prestadora", nota(fora, cnpjA), lojas, a, SentidoEmitida, "", uuid.Nil, "(CNPJ 99.888.777/0001-00) não é uma loja"},
		{"recusa com CNPJ alfanumérico", nota("12abc34501de35", "-"), lojas, a, SentidoEmitida, "", uuid.Nil, "(CNPJ 12.ABC.345/01DE-35) não é uma loja"},
		{"recusa com CPF", notaCPF("52998224725"), lojas, a, SentidoEmitida, "", uuid.Nil, "(CPF 529.982.247-25) não é uma loja"},
		{"recusa sem documento do prestador", nota("", "-"), lojas, a, SentidoEmitida, "", uuid.Nil, "O XML não contém o documento do prestador."},
		{"documento de outro tamanho não vira CPF nem CNPJ", nota("123", "-"), lojas, a, SentidoEmitida, "", uuid.Nil, "(documento 123) não é uma loja"},
		{"pede tomada sem ser tomadora", nota(cnpjA, fora), lojas, a, SentidoTomada, "", uuid.Nil, "O tomador desta NFS-e não é uma loja"},
		{"pede tomada sem tomador", nota(cnpjA, "-"), lojas, a, SentidoTomada, "", uuid.Nil, "O tomador desta NFS-e não é uma loja"},
	} {
		sentido, loja, msg := decidirSentido(c.l, c.lojas, c.ativa, c.pedido)
		if sentido != c.sentido || loja != c.loja {
			t.Errorf("%s: %q %s, quer %q %s (%s)", c.nome, sentido, loja, c.sentido, c.loja, msg)
		}
		if (c.trechoDaRecusa == "") != (msg == "") || !strings.Contains(msg, c.trechoDaRecusa) {
			t.Errorf("%s: recusa %q, quer %q", c.nome, msg, c.trechoDaRecusa)
		}
	}
}

// A natureza é o caminho de volta do que a emissão põe na DPS: tribISSQN 2 é imunidade, exigSusp 1 é judicial e 2 é administrativa.
// No leiaute nacional 3 é exportação e 4 é não incidência; a tela não tem essas opções e usa as mais próximas.
func TestNaturezaDaNotaPeloXML(t *testing.T) {
	const aqui, ali = "3550308", "3304557"
	nota := func(muda func(*nfse.Lida)) *nfse.Lida {
		l := &nfse.Lida{Prestador: nfse.Pessoa{CodMun: aqui}, CodMunPrest: aqui, CodMunIncid: aqui, TribISSQN: 1}
		if muda != nil {
			muda(l)
		}
		return l
	}
	for _, c := range []struct {
		nome string
		l    *nfse.Lida
		quer string
	}{
		{"tributada aqui", nota(nil), "tributacao_municipio"},
		{"imunidade", nota(func(l *nfse.Lida) { l.TribISSQN = 2 }), "imune"},
		{"não incidência", nota(func(l *nfse.Lida) { l.TribISSQN = 4 }), "imune"},
		{"exportação", nota(func(l *nfse.Lida) { l.TribISSQN = 3 }), "tributacao_fora"},
		{"suspensão judicial vence a imunidade", nota(func(l *nfse.Lida) { l.TpSusp, l.TribISSQN = 1, 2 }), "susp_judicial"},
		{"suspensão administrativa", nota(func(l *nfse.Lida) { l.TpSusp = 2 }), "susp_procedimento"},
		{"redução de base", nota(func(l *nfse.Lida) { l.ReducaoBM = true }), "trbc"},
		{"incide noutro município", nota(func(l *nfse.Lida) { l.CodMunPrest, l.CodMunIncid = ali, ali }), "tributacao_fora"},
		{"prestado fora, incide no do prestador", nota(func(l *nfse.Lida) { l.CodMunPrest = ali }), "tributacao_municipio"},
		{"sem município de incidência", nota(func(l *nfse.Lida) { l.CodMunIncid = "" }), "tributacao_municipio"},
		{"sem município de prestação", nota(func(l *nfse.Lida) { l.CodMunPrest, l.CodMunIncid = "", ali }), "tributacao_municipio"},
		{"XML sem os campos", &nfse.Lida{}, "tributacao_municipio"},
	} {
		got := naturezaDoXML(c.l)
		if got != c.quer {
			t.Errorf("%s: %q, quer %q", c.nome, got, c.quer)
		}
		if naturezas[got] == "" {
			t.Errorf("%s: %q não é uma natureza da tela", c.nome, got)
		}
	}
}
