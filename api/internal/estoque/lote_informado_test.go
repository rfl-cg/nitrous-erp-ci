package estoque

import (
	"strings"
	"testing"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/apperr"
)

var (
	loteLivre    = movimento.InfoLote{Controla: true}
	loteComValid = movimento.InfoLote{Controla: true, ValidadeObrigatoria: true}
)

// loteInformado lê o lote digitado numa linha de entrada. Cada caso devolve o campo → mensagem do que foi acusado.
func TestLoteInformado(t *testing.T) {
	casos := []struct {
		nome                         string
		il                           movimento.InfoLote
		exige                        bool
		codigo, validade, fabrica    string
		quer                         *movimento.NovoLote // nil: sem lote
		querErros                    map[string]string
		querCodigo, querVal, querFab string
	}{
		{nome: "produto sem controle de lote ignora tudo", il: movimento.InfoLote{}, exige: true, codigo: "L1", validade: "lixo", fabrica: "lixo"},
		{nome: "sem código e sem exigir: sem lote e sem erro", il: loteLivre},
		{nome: "sem código mas exigindo: pede o lote", il: loteLivre, exige: true,
			querErros: map[string]string{"itens.2.lote": "Informe o lote."}},
		{nome: "código só de espaços vale como vazio", il: loteLivre, exige: true, codigo: "   ",
			querErros: map[string]string{"itens.2.lote": "Informe o lote."}},
		{nome: "código sai em maiúsculas e sem espaços nas pontas", il: loteLivre, codigo: "  ab-12 ", querCodigo: "AB-12"},
		{nome: "código no limite de 40 caracteres", il: loteLivre, codigo: strings.Repeat("A", 40), querCodigo: strings.Repeat("A", 40)},
		{nome: "código com 41 caracteres acusa, mas ainda devolve o lote", il: loteLivre, codigo: strings.Repeat("A", 41), querCodigo: strings.Repeat("A", 41),
			querErros: map[string]string{"itens.2.lote": "O lote tem no máximo 40 caracteres."}},
		{nome: "validade obrigatória e exigida: falta a validade", il: loteComValid, exige: true, codigo: "L1", querCodigo: "L1",
			querErros: map[string]string{"itens.2.validade": "Informe a validade."}},
		{nome: "validade obrigatória, mas a entrada não exige (ajuste leve): não cobra", il: loteComValid, exige: false, codigo: "L1", querCodigo: "L1"},
		{nome: "exige, mas o produto não pede validade", il: loteLivre, exige: true, codigo: "L1", querCodigo: "L1"},
		{nome: "validade obrigatória e informada", il: loteComValid, exige: true, codigo: "L1", validade: "2027-03-01", querCodigo: "L1", querVal: "2027-03-01"},
		{nome: "validade e fabricação", il: loteLivre, codigo: "L1", validade: "2027-03-01", fabrica: "2026-03-01", querCodigo: "L1", querVal: "2027-03-01", querFab: "2026-03-01"},
		{nome: "validade antes da fabricação", il: loteLivre, codigo: "L1", validade: "2026-02-28", fabrica: "2026-03-01", querCodigo: "L1", querVal: "2026-02-28", querFab: "2026-03-01",
			querErros: map[string]string{"itens.2.validade": "A validade não pode ser antes da fabricação."}},
		{nome: "validade no mesmo dia da fabricação é aceita", il: loteLivre, codigo: "L1", validade: "2026-03-01", fabrica: "2026-03-01", querCodigo: "L1", querVal: "2026-03-01", querFab: "2026-03-01"},
		{nome: "só fabricação, sem validade: nada a comparar", il: loteLivre, codigo: "L1", fabrica: "2026-03-01", querCodigo: "L1", querFab: "2026-03-01"},
		{nome: "validade inválida: uma só mensagem, sem pedir a validade de novo", il: loteComValid, exige: true, codigo: "L1", validade: "31/12/2027", querCodigo: "L1",
			querErros: map[string]string{"itens.2.validade": "Data inválida (use AAAA-MM-DD)."}},
		{nome: "fabricação inválida", il: loteLivre, codigo: "L1", fabrica: "ontem", querCodigo: "L1",
			querErros: map[string]string{"itens.2.fabricacao": "Data inválida (use AAAA-MM-DD)."}},
		{nome: "data inválida acusa mesmo sem código e sem exigir (as datas são lidas antes)", il: loteLivre, validade: "2027-02-30",
			querErros: map[string]string{"itens.2.validade": "Data inválida (use AAAA-MM-DD)."}},
		{nome: "sem código e exigindo, com validade inválida: acusa as duas", il: loteComValid, exige: true, validade: "x",
			querErros: map[string]string{"itens.2.lote": "Informe o lote.", "itens.2.validade": "Data inválida (use AAAA-MM-DD)."}},
		{nome: "código longo e validade antes da fabricação: acusa os dois campos", il: loteLivre, codigo: strings.Repeat("B", 45), validade: "2026-01-01", fabrica: "2026-02-01",
			querCodigo: strings.Repeat("B", 45), querVal: "2026-01-01", querFab: "2026-02-01",
			querErros: map[string]string{"itens.2.lote": "O lote tem no máximo 40 caracteres.", "itens.2.validade": "A validade não pode ser antes da fabricação."}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := apperr.Fields{}
			got := loteInformado(f, "itens.2.", c.il, c.exige, c.codigo, c.validade, c.fabrica)
			if len(f) != len(c.querErros) {
				t.Fatalf("erros = %v; quer %v", map[string]string(f), c.querErros)
			}
			for k, v := range c.querErros {
				if f[k] != v {
					t.Fatalf("erro de %s = %q; quer %q (todos: %v)", k, f[k], v, map[string]string(f))
				}
			}
			if c.querCodigo == "" {
				if got != nil {
					t.Fatalf("quer sem lote; veio %+v", got)
				}
				return
			}
			if got == nil || got.Codigo != c.querCodigo {
				t.Fatalf("lote = %+v; quer código %q", got, c.querCodigo)
			}
			if d := dstr(got.Validade); d != c.querVal {
				t.Fatalf("validade = %q; quer %q", d, c.querVal)
			}
			if d := dstr(got.Fabricacao); d != c.querFab {
				t.Fatalf("fabricação = %q; quer %q", d, c.querFab)
			}
		})
	}
}

// O prefixo do campo vai em todas as mensagens (a tela marca a linha certa) e o campo vazio não troca nada.
func TestLoteInformadoUsaOPrefixoDoCampo(t *testing.T) {
	f := apperr.Fields{}
	loteInformado(f, "", loteComValid, true, "", "", "")
	if f["lote"] != "Informe o lote." {
		t.Fatalf("sem prefixo: %v", map[string]string(f))
	}
}

// Quem já acusou o campo primeiro mantém a mensagem (apperr.Fields.Add não sobrescreve).
func TestLoteInformadoNaoSobrescreveErroDoCampo(t *testing.T) {
	f := apperr.Fields{"itens.0.lote": "Outra coisa."}
	loteInformado(f, "itens.0.", loteLivre, true, "", "", "")
	if f["itens.0.lote"] != "Outra coisa." {
		t.Fatalf("a mensagem anterior foi trocada: %v", map[string]string(f))
	}
}

// ROB-114: o limite de 40 caracteres do lote conta caracteres (runas), como o CHECK (length(codigo) BETWEEN 1 AND 40) da migration
// 0094, e não bytes. Antes, 21 letras acentuadas (42 bytes) eram recusadas, embora o banco as aceite.
func TestLoteInformadoLimiteContaCaracteres(t *testing.T) {
	casos := []struct {
		nome   string
		codigo string
		erro   bool
	}{
		{"20 acentuadas (40 bytes)", strings.Repeat("Ç", 20), false},
		{"21 acentuadas (42 bytes)", strings.Repeat("Ç", 21), false},
		{"40 acentuadas (80 bytes)", strings.Repeat("Ã", 40), false},
		{"41 acentuadas", strings.Repeat("Ã", 41), true},
		{"40 ASCII", strings.Repeat("A", 40), false},
		{"41 ASCII", strings.Repeat("A", 41), true},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		loteInformado(f, "", loteLivre, false, c.codigo, "", "")
		if c.erro && f["lote"] != "O lote tem no máximo 40 caracteres." {
			t.Errorf("%s: deveria recusar, veio %v", c.nome, map[string]string(f))
		}
		if !c.erro && len(f) != 0 {
			t.Errorf("%s: deveria passar, veio %v", c.nome, map[string]string(f))
		}
	}
}

// tipoRastro: o tipo, o rótulo e o sentido (tras = de onde veio; frente = para onde foi) de cada origem de movimento.
func TestTipoRastro(t *testing.T) {
	casos := []struct {
		origem, mov, tipo, rotulo, sentido string
	}{
		{"compra", "entrada", "compra", "Compra", "tras"},
		{"compra", "saida", "compra", "Compra", "tras"}, // o sentido não olha a direção
		{"migracao", "entrada", "saldo_inicial", "Saldo inicial", "tras"},
		{"venda", "saida", "venda", "Venda", "frente"},
		{"estorno_venda", "entrada", "estorno_venda", "Estorno de venda", "frente"},
		{"devolucao", "entrada", "devolucao", "Devolução de cliente", "frente"},
		{"perda", "saida", "perda", "Perda", "frente"},
		{"devolucao_compra", "saida", "devolucao_compra", "Devolução ao fornecedor", "frente"},
		{"estorno_compra", "saida", "estorno_compra", "Estorno de compra", "frente"},
		{"transferencia", "entrada", "transferencia_entrada", "Transferência (entrada)", "frente"},
		{"transferencia", "saida", "transferencia_saida", "Transferência (saída)", "frente"},
		{"transferencia", "", "transferencia_saida", "Transferência (saída)", "frente"}, // direção vazia vale saída
		{"ajuste", "entrada", "ajuste_entrada", "Ajuste de entrada", "tras"},
		{"ajuste", "saida", "ajuste_saida", "Ajuste de saída", "frente"},
		{"contagem", "entrada", "ajuste_entrada", "Ajuste de entrada", "tras"},
		{"contagem", "saida", "ajuste_saida", "Ajuste de saída", "frente"},
		{"contagem", "qualquer", "ajuste_saida", "Ajuste de saída", "frente"},
		{"origem_nova", "entrada", "outro", "Entrada", "tras"},
		{"origem_nova", "saida", "outro", "Saída", "frente"},
		{"", "", "outro", "Saída", "frente"},
		{"Compra", "entrada", "outro", "Entrada", "tras"}, // a origem é comparada exatamente: maiúscula é desconhecida
	}
	for _, c := range casos {
		tipo, rotulo, sentido := tipoRastro(c.origem, c.mov)
		if tipo != c.tipo || rotulo != c.rotulo || sentido != c.sentido {
			t.Errorf("tipoRastro(%q, %q) = (%q, %q, %q); quer (%q, %q, %q)", c.origem, c.mov, tipo, rotulo, sentido, c.tipo, c.rotulo, c.sentido)
		}
	}
}
