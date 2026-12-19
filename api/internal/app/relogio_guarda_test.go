package app_test

import (
	"go/ast"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// TEST-06: guarda de relógio. Numa função de teste de api/internal, `time.Now()` junto de AddDate, Truncate, YearDay ou de
// um Format de data (AAAA-MM...) calcula uma data que pode cruzar a virada do dia (o preparo e o serviço enxergam dias
// diferentes). Use relogioFixo(t) (teste) ou diaRelogio(n)/relogioDia() (helper sem t). O teto abaixo é por arquivo (caminho
// relativo a api/internal, com «/») e só cai: passar dele reprova; ficar abaixo só registra no log (baixe o número). Arquivo
// fora da lista tem teto zero. Comentários e strings não contam: a análise é pela árvore do Go (arqtest.UsaDataDoRelogio).
// QUAL-26: a varredura cobre todo api/internal; cada arquivo fora de app entra com o motivo (instante, não data).
var tetoRelogioPorArquivo = map[string]int{
	"adquirentes/stone/contrato_test.go":          2, // subir: o dia do arquivo só marca o StoneCode como conhecido; nenhuma asserção depende dele
	"app/agenda_recorrencia_test.go":              2, // início do compromisso = agora + 1 h (instante: o aviso depende da hora real)
	"app/banco_api_itau_c6_test.go":               2, // instantes comparados com o agora real do simulador
	"app/banco_api_test.go":                       3,
	"app/canais_pedidos_test.go":                  1, // data no XML fiscal falso e instantes de pedido
	"app/eventos_tempo_test.go":                   8, // TEST-03
	"app/fiscal_emissao_test.go":                  1, // dhRecbto do servidor falso (instante)
	"app/fiscal_intermediador_test.go":            1,
	"app/fiscal_manifestacao_test.go":             1, // tempo decorrido
	"app/fiscal_vinculo_pagamento_test.go":        1,
	"app/painel_implantacao_test.go":              1, // validade de certificado daqui a 1 ano (instante)
	"app/roi_test.go":                             1, // instantes relativos ao agora real
	"app/rotas_visita_test.go":                    1, // checkin_em é instante comparado com o agora real
	"bancos/api/inter_test.go":                    1, // validade do certificado de teste daqui a 1 ano (instante)
	"canais/amazon/amazon_test.go":                3, // janelas e instantes de pedido, relativos ao agora real (instante, como a Shopee)
	"canais/shopee/shopee_test.go":                1, // janelas e instantes de pedido, relativos ao agora real (instante)
	"integracoes/mercadopago/mercadopago_test.go": 1, // intervalo de relatório (instante; o teste só confere o erro)
}

func TestGuardaRelogioFixoNosTestes(t *testing.T) {
	for _, f := range arqtest.Fontes(t, "..", arqtest.Opcoes{Testes: true}) {
		if !strings.HasSuffix(f.Rel, "_test.go") || f.Rel == "app/relogio_guarda_test.go" || f.Rel == "app/relogio_test.go" {
			continue
		}
		suspeitas := suspeitasDeRelogio(f)
		teto := tetoRelogioPorArquivo[f.Rel]
		switch {
		case len(suspeitas) > teto:
			t.Errorf("%s: %d função(ões) com time.Now() e conta de data (teto %d): %s. Use relogioFixo(t) ou diaRelogio(n)", f.Rel, len(suspeitas), teto, strings.Join(suspeitas, ", "))
		case len(suspeitas) < teto:
			t.Logf("%s: o teto %d pode cair para %d em tetoRelogioPorArquivo", f.Rel, teto, len(suspeitas))
		}
	}
}

// TestGuardaRelogioPlantada prova que a guarda reconhece o defeito num arquivo escrito no próprio teste.
func TestGuardaRelogioPlantada(t *testing.T) {
	casos := []struct {
		nome string
		src  string
		quer int
	}{
		{"conta de data com time.Now", "package x\nfunc TestX(t *testing.T) { _ = time.Now().AddDate(0, 0, 1).Format(\"2006-01-02\") }", 1},
		{"Truncate e YearDay", "package x\nfunc TestX(t *testing.T) { _ = time.Now().Truncate(time.Hour).YearDay() }", 1},
		{"Format com DateOnly", "package x\nfunc TestX(t *testing.T) { _ = time.Now().Format(time.DateOnly) }", 1},
		{"Format com literal de data", "package x\nfunc TestX(t *testing.T) { _ = time.Now().Format(\"2006-01-02\") }", 1},
		{"Format só de hora não é achado", "package x\nfunc TestX(t *testing.T) { _ = time.Now().Format(\"15:04\") }", 0},
		{"relogioFixo(t) não é achado", "package x\nfunc TestX(t *testing.T) { _ = relogioFixo(t).AddDate(0, 0, 1).Format(\"2006-01-02\") }", 0},
		{"instante sem conta de data não é achado", "package x\nfunc TestX(t *testing.T) { _ = time.Now().Add(time.Hour) }", 0},
		{"texto e comentário não contam", "package x\nfunc TestX(t *testing.T) {\n\t// time.Now().AddDate(0, 0, 1)\n\t_ = \"time.Now().AddDate(0, 0, 1).Format(\\\"2006-01-02\\\")\"\n}", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got := suspeitasDeRelogio(arqtest.Plantada(t, "x_test.go", c.src))
			if len(got) != c.quer {
				t.Fatalf("achou %d (%v), quer %d", len(got), got, c.quer)
			}
		})
	}
}

// suspeitasDeRelogio lista as funções de teste do arquivo que usam o relógio com conta de data.
func suspeitasDeRelogio(f arqtest.Fonte) []string {
	var out []string
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if arqtest.UsaDataDoRelogio(fn.Body) {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}
