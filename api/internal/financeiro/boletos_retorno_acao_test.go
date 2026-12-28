package financeiro

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TEST-106: `acaoDoItem` decide o que a confirmação do retorno de boleto faz com cada linha. Um erro aqui baixa dinheiro
// que não devia ser baixado (ou deixa de baixar). Sem banco: a função só olha o item e três valores.

func decRetorno(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestAcaoDoItem(t *testing.T) {
	id := uuid.New()
	// liquidada limpa: boleto achado, ainda não pago, saldo = valor do boleto = valor do título
	limpo := BoletoRetornoItem{Resultado: "pendente", BoletoID: &id, Tipo: "liquidada", BoletoSituacao: "enviado"}
	com := func(f func(*BoletoRetornoItem)) BoletoRetornoItem {
		it := limpo
		f(&it)
		return it
	}
	casos := []struct {
		nome                            string
		it                              BoletoRetornoItem
		cancelado                       bool
		saldo, valorBoleto, valorTitulo string
		querAcao, querAviso             string
	}{
		{"caso limpo baixa", limpo, false, "100.00", "100.00", "100.00", "baixar", ""},
		{"valor do título zero não compara com o boleto", limpo, false, "100.00", "100.00", "0", "baixar", ""},
		{"resultado já baixado", com(func(i *BoletoRetornoItem) { i.Resultado = "baixado" }), false, "100.00", "100.00", "100.00", "nenhuma", ""},
		{"resultado atualizado", com(func(i *BoletoRetornoItem) { i.Resultado = "atualizado" }), false, "100.00", "100.00", "100.00", "nenhuma", ""},
		{"resultado erro", com(func(i *BoletoRetornoItem) { i.Resultado = "erro" }), false, "100.00", "100.00", "100.00", "nenhuma", ""},
		{"resultado vazio não é pendente", com(func(i *BoletoRetornoItem) { i.Resultado = "" }), false, "100.00", "100.00", "100.00", "nenhuma", ""},
		{"não pendente vence boleto não encontrado", BoletoRetornoItem{Resultado: "ignorado"}, false, "0", "0", "0", "nenhuma", ""},
		{"boleto não encontrado", BoletoRetornoItem{Resultado: "pendente", Tipo: "liquidada"}, false, "100.00", "100.00", "100.00", "nenhuma", "Boleto não encontrado."},
		{"boleto não encontrado vale para qualquer tipo", BoletoRetornoItem{Resultado: "pendente", Tipo: "confirmada"}, false, "0", "0", "0", "nenhuma", "Boleto não encontrado."},
		{"liquidada com boleto já pago", com(func(i *BoletoRetornoItem) { i.BoletoSituacao = BoletoPago }), false, "100.00", "100.00", "100.00", "nenhuma", "Este boleto já foi baixado."},
		{"boleto já pago vence lançamento cancelado", com(func(i *BoletoRetornoItem) { i.BoletoSituacao = BoletoPago }), true, "100.00", "100.00", "100.00", "nenhuma", "Este boleto já foi baixado."},
		{"lançamento cancelado", limpo, true, "100.00", "100.00", "100.00", "nenhuma", "O lançamento foi cancelado: não é possível registrar a baixa."},
		{"cancelado vence saldo zero", limpo, true, "0", "100.00", "100.00", "nenhuma", "O lançamento foi cancelado: não é possível registrar a baixa."},
		{"saldo zero só atualiza o boleto", limpo, false, "0", "100.00", "100.00", "atualizar", "O lançamento já estava quitado: apenas marca o boleto como pago."},
		{"saldo negativo também atualiza", limpo, false, "-1.00", "100.00", "100.00", "atualizar", "O lançamento já estava quitado: apenas marca o boleto como pago."},
		{"saldo zero vence valor diferente", limpo, false, "0", "100.00", "90.00", "atualizar", "O lançamento já estava quitado: apenas marca o boleto como pago."},
		{"valor do banco diferente do boleto", limpo, false, "100.00", "100.00", "95.50", "baixar", "O banco informou valor 95.50, e o boleto foi emitido com 100.00."},
		{"valor do banco diferente vence saldo mudado", limpo, false, "70.00", "100.00", "95.50", "baixar", "O banco informou valor 95.50, e o boleto foi emitido com 100.00."},
		{"saldo mudado depois da emissão", limpo, false, "70.00", "100.00", "100.00", "baixar", "O saldo do lançamento (70.00) foi alterado após a emissão do boleto (100.00)."},
		{"saldo mudado com título zero", limpo, false, "70.00", "100.00", "0", "baixar", "O saldo do lançamento (70.00) foi alterado após a emissão do boleto (100.00)."},
		{"mesmo valor em escalas diferentes é igual", limpo, false, "100", "100.00", "100.0", "baixar", ""},
		{"tipo outra não faz nada", com(func(i *BoletoRetornoItem) { i.Tipo = "outra" }), false, "100.00", "100.00", "100.00", "nenhuma", ""},
		{"tipo outra não olha cancelado nem boleto pago", com(func(i *BoletoRetornoItem) { i.Tipo = "outra"; i.BoletoSituacao = BoletoPago }), true, "0", "100.00", "95.00", "nenhuma", ""},
		{"tipo confirmada só atualiza", com(func(i *BoletoRetornoItem) { i.Tipo = "confirmada" }), false, "100.00", "100.00", "100.00", "atualizar", ""},
		{"tipo rejeitada só atualiza", com(func(i *BoletoRetornoItem) { i.Tipo = "rejeitada" }), false, "100.00", "100.00", "100.00", "atualizar", ""},
		{"tipo baixada só atualiza", com(func(i *BoletoRetornoItem) { i.Tipo = "baixada" }), false, "100.00", "100.00", "100.00", "atualizar", ""},
		{"tipo protestada só atualiza", com(func(i *BoletoRetornoItem) { i.Tipo = "protestada" }), false, "100.00", "100.00", "100.00", "atualizar", ""},
		{"não liquidada ignora cancelado e saldo", com(func(i *BoletoRetornoItem) { i.Tipo = "baixada" }), true, "0", "100.00", "50.00", "atualizar", ""},
		{"tipo vazio cai em atualizar", com(func(i *BoletoRetornoItem) { i.Tipo = "" }), false, "100.00", "100.00", "100.00", "atualizar", ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			acao, aviso := acaoDoItem(c.it, c.cancelado, decRetorno(c.saldo), decRetorno(c.valorBoleto), decRetorno(c.valorTitulo))
			if acao != c.querAcao || aviso != c.querAviso {
				t.Errorf("acaoDoItem = (%q, %q), quer (%q, %q)", acao, aviso, c.querAcao, c.querAviso)
			}
		})
	}
}

// A ação só vale uma das três palavras do enum do OpenAPI («baixar», «atualizar», «nenhuma»), e só «baixar» pede o
// cálculo da diferença no chamador.
func TestAcaoDoItemSoDevolveAcoesDoEnum(t *testing.T) {
	id := uuid.New()
	validas := map[string]bool{"baixar": true, "atualizar": true, "nenhuma": true}
	for _, res := range []string{"pendente", "baixado", ""} {
		for _, tipo := range []string{"liquidada", "outra", "confirmada", ""} {
			for _, sit := range []string{"enviado", BoletoPago, ""} {
				for _, canc := range []bool{false, true} {
					for _, saldo := range []string{"0", "50", "100"} {
						it := BoletoRetornoItem{Resultado: res, Tipo: tipo, BoletoSituacao: sit, BoletoID: &id}
						acao, _ := acaoDoItem(it, canc, decRetorno(saldo), decRetorno("100"), decRetorno("100"))
						if !validas[acao] {
							t.Fatalf("acaoDoItem(%+v, canc=%v, saldo=%s) = %q, fora do enum", it, canc, saldo, acao)
						}
					}
				}
			}
		}
	}
}
