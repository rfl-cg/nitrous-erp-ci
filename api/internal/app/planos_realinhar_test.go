package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// SAAS-01B: levar quem mantém condições anteriores às condições atuais do plano, e o registro do que cada empresa tinha.
func TestCatalogoRealinharCondicoes(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "condições do plano no teste"
	// auditado conta os registros da ação sobre o alvo que guardam as condições anteriores da empresa
	auditado := func(acao, alvo string, empresa uuid.UUID) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1 AND (alvo_nome = $2 OR empresa_id::text = $2)
			AND dados -> 'contratos' @> jsonb_build_array(jsonb_build_object('empresa_id', $3::text))`, acao, alvo, empresa).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	contratos := func(id uuid.UUID) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_contratos WHERE empresa_id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	put := func(cod string, corpo map[string]any) {
		t.Helper()
		expect(t, dono.do("PUT", "/v1/plataforma/planos/"+cod, corpo), 200)
	}
	var previa struct {
		Total            int    `json:"total"`
		ExigeConfirmacao bool   `json:"exige_confirmacao"`
		Versao           string `json:"versao"`
	}
	prever := func(cod string) {
		t.Helper()
		r := dono.do("POST", "/v1/plataforma/planos/"+cod+"/previa", map[string]any{"acao": "realinhar"})
		expect(t, r, 200)
		previa.Total, previa.ExigeConfirmacao, previa.Versao = 0, false, ""
		r.JSON(&previa)
	}
	realinhar := func(cod string, extra map[string]any) resp {
		corpo := map[string]any{"motivo": motivo}
		for k, v := range extra {
			corpo[k] = v
		}
		return dono.do("POST", "/v1/plataforma/planos/"+cod+"/realinhar", corpo)
	}

	// o preço informado depois de a empresa entrar deixa o contrato dela sem preço
	put("junto", planoCorpo("Junto", motivo, 9, "", nil))
	_, id := empresaNoPlano(t, h, "Empresa Sem Preco", "junto")
	expect(t, realinhar("junto", nil), 409) // ninguém com condições anteriores
	put("junto", planoCorpo("Junto", motivo, 9, "150", nil))
	if contratos(id) != 1 {
		t.Fatalf("contrato: %d", contratos(id))
	}
	var margem struct {
		Planos []struct {
			Plano    string `json:"plano"`
			Antigos  int    `json:"contratos_antigos"`
			SemPreco int    `json:"ativas_sem_preco"`
		} `json:"planos"`
	}
	dono.do("GET", "/v1/plataforma/custos", nil).JSON(&margem)
	achou := false
	for _, p := range margem.Planos {
		if p.Plano == "junto" {
			achou = p.Antigos == 1 && p.SemPreco == 1
		}
	}
	if !achou {
		t.Fatalf("custos não explica a receita: %+v", margem.Planos)
	}

	// passar a ter preço é piora: exige a prévia e a confirmação
	prever("junto")
	if previa.Total != 1 || !previa.ExigeConfirmacao || previa.Versao == "" {
		t.Fatalf("prévia: %+v", previa)
	}
	r := realinhar("junto", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "aceitar_reducao") {
		t.Fatalf("campo: %s", r.Body)
	}
	expect(t, realinhar("junto", map[string]any{"aceitar_reducao": true}), 409)
	expect(t, realinhar("junto", map[string]any{"aceitar_reducao": true, "versao": "antiga"}), 409)
	expect(t, dono.do("POST", "/v1/plataforma/planos/junto/realinhar", map[string]any{"motivo": "curto"}), 422)
	if contratos(id) != 1 {
		t.Fatal("recusa não pode apagar")
	}
	expect(t, realinhar("junto", map[string]any{"aceitar_reducao": true, "versao": previa.Versao}), 200)
	if contratos(id) != 0 || auditado("plano.realinhar", "junto", id) != 1 {
		t.Fatalf("contrato %d, auditoria %d", contratos(id), auditado("plano.realinhar", "junto", id))
	}

	// «todos» registra o que apagou
	put("junto", planoCorpo("Junto", motivo, 9, "180", nil))
	r = dono.do("POST", "/v1/plataforma/planos/junto/previa", map[string]any{"acao": "salvar", "max_usuarios": 9, "max_lojas": 5,
		"comercial": map[string]any{"preco_mensal": "200", "destaque": false, "visivel_cadastro": true, "todos_servicos": true}})
	expect(t, r, 200)
	r.JSON(&previa)
	todos := planoCorpo("Junto", motivo, 9, "200", nil)
	todos["aplicar"], todos["aceitar_reducao"], todos["versao"] = "todos", true, previa.Versao
	put("junto", todos)
	if contratos(id) != 0 || auditado("plano.salvar", "junto", id) != 1 {
		t.Fatalf("todos: contrato %d, auditoria %d", contratos(id), auditado("plano.salvar", "junto", id))
	}

	// trocar a empresa de plano também registra
	put("junto", planoCorpo("Junto", motivo, 9, "220", nil))
	expect(t, dono.do("POST", "/v1/plataforma/empresas/"+id.String()+"/acoes", map[string]any{"acao": "mudar_plano", "plano": "pro", "motivo": motivo}), 200)
	if contratos(id) != 0 || auditado("empresa.mudar_plano", id.String(), id) != 1 {
		t.Fatalf("mudar_plano: contrato %d, auditoria %d", contratos(id), auditado("empresa.mudar_plano", id.String(), id))
	}
}

// Uma tela antiga não grava por cima: toda escrita de plano e serviço leva o «atualizado_em» lido e recebe 409 se ele mudou.
func TestCatalogoTelaAntigaNaoDesfaz(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "condições do plano no teste"
	versao := func(rota, codigo string) string {
		t.Helper()
		var c struct {
			Itens []struct {
				Codigo       string `json:"codigo"`
				AtualizadoEm string `json:"atualizado_em"`
			} `json:"itens"`
		}
		r := dono.do("GET", "/v1/plataforma/"+rota, nil)
		expect(t, r, 200)
		r.JSON(&c)
		for _, p := range c.Itens {
			if p.Codigo == codigo {
				return p.AtualizadoEm
			}
		}
		t.Fatalf("sem %s em %s", codigo, rota)
		return ""
	}
	doPlano := func(preco, em string) map[string]any {
		m := planoCorpo("Aba", motivo, 9, preco, nil)
		m["aplicar"] = "novos"
		if em != "" {
			m["atualizado_em"] = em
		}
		return m
	}
	gravado := func() (v string) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT preco_mensal::text || ':' || ativo::text FROM plataforma_planos WHERE codigo = 'aba'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return
	}
	recusado := func(r resp) {
		t.Helper()
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "versao_desatualizada") {
			t.Fatalf("outro conflito: %s", r.Body)
		}
	}

	expect(t, dono.do("PUT", "/v1/plataforma/planos/aba", doPlano("100", "")), 200)
	aberta := versao("planos", "aba")
	// outra aba grava R$ 200 pelos «Custos»
	custos := func(preco float64, em string) resp {
		return dono.do("PUT", "/v1/plataforma/custos", map[string]any{"motivo": motivo, "versoes_planos": map[string]any{"aba": em},
			"config": map[string]any{"fixos": []any{}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0, "planos_brl": map[string]any{"aba": preco}}})
	}
	expect(t, custos(200, aberta), 200)
	recusado(dono.do("PUT", "/v1/plataforma/planos/aba", doPlano("100", aberta)))
	recusado(custos(100, aberta))
	recusado(dono.do("POST", "/v1/plataforma/planos/aba/previa", map[string]any{"acao": "salvar", "atualizado_em": aberta}))
	recusado(dono.do("POST", "/v1/plataforma/planos/aba/arquivar", map[string]any{"motivo": motivo, "atualizado_em": aberta}))
	recusado(dono.do("POST", "/v1/plataforma/planos/aba/excluir", map[string]any{"motivo": motivo, "codigo": "000000", "atualizado_em": aberta}))
	if v := gravado(); v != "200.00:true" && v != "200:true" {
		t.Fatalf("a tela antiga desfez o preço: %s", v)
	}
	// arquivado em outra aba: a tela antiga não reativa
	aberta = versao("planos", "aba")
	expect(t, dono.do("POST", "/v1/plataforma/planos/aba/arquivar", map[string]any{"motivo": motivo, "atualizado_em": aberta}), 200)
	recusado(dono.do("PUT", "/v1/plataforma/planos/aba", doPlano("200", aberta)))
	if v := gravado(); !strings.HasSuffix(v, ":false") {
		t.Fatalf("a tela antiga reativou o plano: %s", v)
	}
	novo := doPlano("1", "")
	novo["novo"] = true
	expect(t, dono.do("PUT", "/v1/plataforma/planos/aba", novo), 422)

	// serviço
	aberta = versao("servicos", "fiscal")
	servico := func(preco, em string) resp {
		return dono.do("PUT", "/v1/plataforma/servicos/fiscal", map[string]any{"nome": "Fiscal", "ativo": true, "ordem": 1, "descricao": "Emissão de NF-e, NFC-e e NFS-e.", "preco_mensal": preco, "motivo": motivo, "atualizado_em": em})
	}
	expect(t, servico("30", aberta), 200)
	recusado(servico("10", aberta))
	expect(t, servico("40", versao("servicos", "fiscal")), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/fiscal", map[string]any{"nome": "Outro", "ativo": true, "motivo": motivo, "novo": true}), 422)

	// plano ativo sem serviço nenhum e sem «todos» não é aceito
	r := dono.do("PUT", "/v1/plataforma/planos/vazio", planoCorpo("Vazio", motivo, 9, "10", map[string]any{"todos_servicos": false}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "modulos") {
		t.Fatalf("campo: %s", r.Body)
	}

	// só o dono aplica as condições atuais
	outro, _ := h.empresa("Empresa Sem Console")
	expect(t, outro.do("POST", "/v1/plataforma/planos/aba/realinhar", map[string]any{"motivo": motivo}), 404)
}

// A redução não exige confirmação, mas a prévia informa o preço anterior e o novo.
func TestCatalogoRealinharPrecoMenor(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "redução de preço no teste"
	put := func(preco string) {
		t.Helper()
		expect(t, dono.do("PUT", "/v1/plataforma/planos/menos", planoCorpo("Menos", motivo, 9, preco, nil)), 200)
	}
	put("200")
	empresaNoPlano(t, h, "Empresa Preco Menor", "menos")
	put("250") // o contrato fica em 200
	put("100")
	r := dono.do("POST", "/v1/plataforma/planos/menos/previa", map[string]any{"acao": "realinhar"})
	expect(t, r, 200)
	var previa struct {
		ExigeConfirmacao bool `json:"exige_confirmacao"`
		Empresas         []struct {
			Antes  string `json:"preco_mensal_antes"`
			Depois string `json:"preco_mensal_depois"`
		} `json:"empresas"`
	}
	r.JSON(&previa)
	if previa.ExigeConfirmacao || len(previa.Empresas) != 1 || previa.Empresas[0].Antes != "200.00" || previa.Empresas[0].Depois != "100.00" {
		t.Fatalf("prévia: %+v", previa)
	}
}
