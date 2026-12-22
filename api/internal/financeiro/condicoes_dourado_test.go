package financeiro

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/dourado"
)

// DUP-196: o laço `add := func(cond, v)` à mão saiu dos filtros do financeiro e foi para db.Condicoes. testdata/condicoes_dourado.txt é a
// saída (texto do WHERE e argumentos) de condicoesBoleto e condicoesCheque no integracao/lote-35 (11b64ad6d), antes da troca: o SQL tem de
// continuar byte a byte o mesmo (regra 11). Cada linha: caso|where|args. Os mapas de filtro (`for col, v := range map`) têm uma entrada
// só por caso, porque a ordem do mapa muda o número do `$n` (comportamento antigo, preservado).
var (
	douradoIDA = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	douradoIDB = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

func douradoBoletos() ([]string, map[string]FiltroBoletos) {
	ordem := []string{"vazio", "lancamento", "pessoa", "plano", "centro", "numero", "nosso", "descricao", "nfe", "nfse", "q_texto", "q_numero", "de", "competencia", "valores", "pendente", "pago", "combo"}
	return ordem, map[string]FiltroBoletos{
		"vazio":       {},
		"lancamento":  {LancamentoID: douradoIDA.String()},
		"pessoa":      {PessoaID: douradoIDB.String()},
		"plano":       {PlanoContaID: douradoIDA.String()},
		"centro":      {CentroCustoID: douradoIDB.String()},
		"numero":      {Numero: 42},
		"nosso":       {NossoNumero: "000123"},
		"descricao":   {Descricao: "Aluguel Março"},
		"nfe":         {NFe: "99"},
		"nfse":        {NFSe: "77"},
		"q_texto":     {Q: "Ação Ltda"},
		"q_numero":    {Q: "123"},
		"de":          {De: "2026-01-02"},
		"competencia": {CompetenciaAte: "2026-03-31"},
		"valores":     {ValorDe: "10,50", ValorAte: "99,90"},
		"pendente":    {Situacao: "pendente_remessa"},
		"pago":        {Situacao: "pago"},
		"combo":       {LancamentoID: douradoIDA.String(), Q: "abc 7", De: "2026-01-01", ValorDe: "1", Situacao: "enviado", Numero: 5, NFe: "1"},
	}
}

func douradoCheques() ([]string, map[string]FiltroCheques) {
	ordem := []string{"vazio", "cliente", "lanc", "status", "de", "ate", "valores", "q", "combo"}
	return ordem, map[string]FiltroCheques{
		"vazio":   {},
		"cliente": {ClienteID: douradoIDA.String()},
		"lanc":    {Lancamento: douradoIDB.String()},
		"status":  {Status: "devolvido"},
		"de":      {De: "2026-02-01"},
		"ate":     {Ate: "2026-02-28"},
		"valores": {ValorDe: "5", ValorAte: "50,25"},
		"q":       {Q: "João Ação"},
		"combo":   {ClienteID: douradoIDA.String(), Status: "em_carteira", De: "2026-01-01", ValorAte: "9", Q: "x"},
	}
}

func TestCondicoesFinanceiroMesmoSQLDeAntes(t *testing.T) {
	lojas := []uuid.UUID{douradoIDA, douradoIDB}
	var obtido []string
	ordem, boletos := douradoBoletos()
	for _, nome := range ordem {
		for _, filtrar := range []bool{false, true} {
			for _, sem := range []bool{false, true} {
				w, a := condicoesBoleto(boletos[nome], apperr.Fields{}, sem, lojas, filtrar)
				obtido = append(obtido, fmt.Sprintf("boleto/%s/%v/%v|%q|%v", nome, filtrar, sem, w, a))
			}
		}
	}
	ordem, cheques := douradoCheques()
	for _, nome := range ordem {
		for _, filtrar := range []bool{false, true} {
			for _, com := range []bool{false, true} {
				w, a := condicoesCheque(cheques[nome], apperr.Fields{}, com, lojas, filtrar)
				obtido = append(obtido, fmt.Sprintf("cheque/%s/%v/%v|%q|%v", nome, filtrar, com, w, a))
			}
		}
	}
	dourado.Confere(t, "testdata/condicoes_dourado.txt", obtido)
}
