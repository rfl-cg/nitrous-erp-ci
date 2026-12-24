package app_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// configNFSe é a configuração de NFS-e de uma loja do Simples (apuração 1) em homologação.
func configNFSe(extra map[string]any) map[string]any {
	m := map[string]any{"ambiente": 2, "serie": 1, "ultimo": 0, "regime": "sn", "regime_especial": 0, "apuracao": 1, "natureza": "tributacao_municipio",
		"info_complementar": "Documento emitido por ME ou EPP optante pelo Simples Nacional.", "im": "123456"}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func montarNFSe(t *testing.T, c *client) cenarioFiscal {
	t.Helper()
	x := montarFiscal(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	return x
}

func notaServicoBody(x cenarioFiscal, extra map[string]any) map[string]any {
	m := map[string]any{"descricao": "Instalação de equipamento", "codigo_tributacao": "010101", "valor_servicos": "1000.00", "aliquota_iss": "5.00",
		"tomador": map[string]any{"pessoa_id": x.cliente}}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestNFSeConfigEAtividades(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Config")
	x := montarFiscal(t, c)

	// Padrão nacional fixo, simulado nos testes e com as pendências à vista
	var cfg map[string]any
	r := c.do("GET", "/v1/fiscal/nfse/config", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	if cfg["layout"] != "nacional" || cfg["emissor"] != "simulado" || cfg["serie"].(float64) != 1 || cfg["ultimo"].(float64) != 0 {
		t.Fatalf("config inicial: %s", r.Body)
	}
	if cfg["empresa"].(map[string]any)["cnpj"] == "" || cfg["empresa"].(map[string]any)["codigo_municipio"] != "3550308" {
		t.Fatalf("dados da empresa: %s", r.Body)
	}
	// regime do Simples sem apuração escolhida
	bad := configNFSe(map[string]any{"apuracao": 0})
	r = c.do("PUT", "/v1/fiscal/nfse/config", bad)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "apuracao") {
		t.Fatalf("apuração obrigatória: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"regime": "sn_excesso", "apuracao": 1})), 422)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"natureza": "inventada"})), 422)
	r = c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"regime": "normal", "apuracao": 3, "serie": 7, "ultimo": 41}))
	expect(t, r, 200)
	if r.M()["regime"] != "normal" || r.M()["apuracao"].(float64) != 0 || r.M()["im"] != "123456" || r.M()["serie"].(float64) != 7 {
		t.Fatalf("regime normal não tem apuração: %s", r.Body)
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)

	// Atividades de serviço
	r = c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Instalação de redes", "codigo_tributacao": "010101", "nbs": "115021000", "cnae": "4321500", "descricao": "Instalação", "aliquota_iss": "3.50"})
	expect(t, r, 201)
	ativ := r.M()["id"].(string)
	if r.M()["ativa"] != true || r.M()["aliquota_iss"] != "3.50" {
		t.Fatalf("atividade: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Instalação de redes", "codigo_tributacao": "010101"}), 422) // nome repetido
	expect(t, c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Sem código", "codigo_tributacao": "12"}), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "NBS ruim", "codigo_tributacao": "010101", "nbs": "123"}), 422)
	var pg struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfse/atividades?q=redes", nil).JSON(&pg)
	if pg.Total != 1 {
		t.Fatalf("busca de atividades: %d", pg.Total)
	}

	// A atividade preenche o que a nota deixar em branco
	r = c.do("POST", "/v1/fiscal/nfse", map[string]any{"descricao": "Rede do escritório", "valor_servicos": "200.00", "atividade_id": ativ, "tomador": map[string]any{"pessoa_id": x.cliente}})
	expect(t, r, 201)
	n := r.M()
	if n["codigo_tributacao"] != "010101" || n["nbs"] != "115021000" || n["aliquota_iss"] != "3.50" || n["totais"].(map[string]any)["iss"] != "7.00" {
		t.Fatalf("atividade na nota: %s", r.Body)
	}
	// atividade em uso não sai: desative
	expect(t, c.do("DELETE", "/v1/fiscal/nfse/atividades/"+ativ, nil), 409)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/atividades/"+ativ, map[string]any{"nome": "Instalação de redes", "codigo_tributacao": "010101", "ativa": false}), 200)
	r = c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Descartável", "codigo_tributacao": "020202"})
	expect(t, r, 201)
	expect(t, c.do("DELETE", "/v1/fiscal/nfse/atividades/"+r.M()["id"].(string), nil), 204)
}

func TestNFSeCalculoERascunho(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Calculo")
	x := montarNFSe(t, c)

	// Cálculo sem gravar: ISS sobre (serviços − deduções − descontos); líquido desconta o que o tomador retém
	// competência fixa: de 01/2027 em diante a NFS-e não leva PIS nem COFINS (V27-04)
	body := notaServicoBody(x, map[string]any{"deducoes": "100.00", "descontos": "100.00", "iss_retido": true, "competencia": "2026-11-01",
		"impostos": map[string]any{"ir": map[string]any{"aliquota": "1.50"}, "pis": map[string]any{"aliquota": "0.65"}, "cofins": map[string]any{"aliquota": "3.00"}}})
	r := c.do("POST", "/v1/fiscal/nfse/calcular", body)
	expect(t, r, 200)
	tot := r.M()["totais"].(map[string]any)
	// base 800; ISS 40; IR 1,5% de 900 = 13,50; PIS 5,85; COFINS 27,00
	if tot["base"] != "800.00" || tot["iss"] != "40.00" || tot["ir"] != "13.50" || tot["pis"] != "5.85" || tot["cofins"] != "27.00" {
		t.Fatalf("totais: %v", tot)
	}
	// retido = ISS + PIS + COFINS + IR = 86,35; líquido = 900 − IR − (PIS + COFINS + ISS retido) = 900 − 13,50 − 72,85
	if tot["retido"] != "86.35" || tot["liquido"] != "813.65" {
		t.Fatalf("retido/líquido: %v", tot)
	}
	var l struct{ Total int }
	c.do("GET", "/v1/fiscal/nfse", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("calcular não pode gravar")
	}

	// Sem "Descontar impostos do valor total", só IR, CSLL e INSS saem do líquido
	body["descontar_impostos"] = false
	r = c.do("POST", "/v1/fiscal/nfse/calcular", body)
	expect(t, r, 200)
	if r.M()["totais"].(map[string]any)["liquido"] != "886.50" {
		t.Fatalf("líquido sem descontar: %s", r.Body)
	}
	// o total retido é o que sai do líquido: sem "Descontar impostos", só o IR (900 − 886,50)
	if r.M()["totais"].(map[string]any)["retido"] != "13.50" {
		t.Fatalf("retido sem descontar: %s", r.Body)
	}

	// Rascunho: numeração a partir da configuração, DPS única por série
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	n1 := r.M()
	if n1["status"] != "aberta" || n1["numero"].(float64) != 1 || n1["serie"].(float64) != 1 || n1["editavel"] != true || n1["pode_emitir"] != true || n1["ambiente"].(float64) != 2 {
		t.Fatalf("rascunho: %s", r.Body)
	}
	if n1["tomador"].(map[string]any)["nome"] != "Comercial Serra Ltda" || n1["tomador"].(map[string]any)["documento"] != "11444777000161" || n1["natureza_nome"] != "Tributação no município" {
		t.Fatalf("tomador do cadastro: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	if r.M()["numero"].(float64) != 2 {
		t.Fatalf("próximo número: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"numero": 2}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "numero") {
		t.Fatalf("número repetido: %s", r.Body)
	}
	// a configuração não volta o contador abaixo do que já existe
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 1})), 422)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 2})), 200)

	// Validações: valor, alíquota, natureza e pendências que travam o Emitir (não o rascunho)
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"valor_servicos": "abc"})), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"aliquota_iss": "150"})), 422)
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"natureza": "outra"})), 422)
	r = c.do("POST", "/v1/fiscal/nfse", map[string]any{"valor_servicos": "50.00"})
	expect(t, r, 201)
	if len(r.M()["avisos"].([]any)) != 2 {
		t.Fatalf("rascunho incompleto deve vir com avisos: %s", r.Body)
	}
	incompleta := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+incompleta+"/emitir", nil), 422)
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"natureza": "imune"}))
	expect(t, r, 201)
	if !strings.Contains(strings.Join(anyStrings(r.M()["avisos"]), "|"), "imunidade") {
		t.Fatalf("imune exige o tipo: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"natureza": "imune", "tipo_imunidade": 1}))
	expect(t, r, 201)
	if len(r.M()["avisos"].([]any)) != 0 || r.M()["pode_emitir"] != true {
		t.Fatalf("imune com tipo emite: %s", r.Body)
	}

	// Editar e duplicar
	id := n1["id"].(string)
	r = c.do("PUT", "/v1/fiscal/nfse/"+id, notaServicoBody(x, map[string]any{"valor_servicos": "1500.00"}))
	expect(t, r, 200)
	if r.M()["totais"].(map[string]any)["iss"] != "75.00" || r.M()["numero"].(float64) != 1 {
		t.Fatalf("edição: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/duplicar", nil)
	expect(t, r, 201)
	if r.M()["id"] == id || r.M()["status"] != "aberta" || r.M()["numero"].(float64) == 1 || r.M()["totais"].(map[string]any)["servicos"] != "1500.00" {
		t.Fatalf("duplicar: %s", r.Body)
	}
	// Lista: busca, situação, paginação e soma
	var lista struct {
		Items []map[string]any
		Total int
		Soma  string
	}
	c.do("GET", "/v1/fiscal/nfse?q=Serra&situacao=aberta", nil).JSON(&lista)
	if lista.Total != 5 || lista.Soma == "" {
		t.Fatalf("lista: %+v", lista)
	}
	c.do("GET", "/v1/fiscal/nfse?documento=11444777000161&rps=1", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["numero"].(float64) != 1 || lista.Items[0]["tomador_nome"] != "Comercial Serra Ltda" {
		t.Fatalf("filtro por RPS e documento: %+v", lista)
	}
	c.do("GET", "/v1/fiscal/nfse?situacao=aprovada", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("nenhuma aprovada ainda")
	}
	// Excluir rascunhos
	r = c.do("POST", "/v1/fiscal/nfse/excluir", map[string]any{"ids": []string{incompleta}})
	expect(t, r, 200)
	if r.M()["afetadas"].(float64) != 1 {
		t.Fatalf("excluir: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+incompleta, nil), 404)
	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/eventos", nil)
	expect(t, r, 200)
}

func anyStrings(v any) []string {
	var out []string
	for _, s := range v.([]any) {
		out = append(out, s.(string))
	}
	return out
}

func TestNFSeEmissaoConsultaECancelamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Emissao")
	x := montarNFSe(t, c)

	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil), 409) // ainda não há o que baixar
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Teste de cancelamento ok"}), 409) // rascunho não cancela

	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	n := r.M()
	if v, ok := n["verificacao_xml"].(map[string]any); !ok || v["status"] != "sem_assinatura" {
		t.Fatalf("verificação do XML simulado da Sefin: %s", r.Body)
	}
	if n["status"] != "aprovada" || len(n["chave"].(string)) != 50 || n["numero_nfse"] == "" || n["simulada"] != true || n["editavel"] != false || n["pode_cancelar"] != true || n["pode_emitir"] != false {
		t.Fatalf("emitida: %s", r.Body)
	}
	if n["autorizada_em"] == nil || n["id_dps"] == "" {
		t.Fatalf("emitida: %s", r.Body)
	}
	// nota aprovada: não edita, não exclui, não emite de novo
	expect(t, c.do("PUT", "/v1/fiscal/nfse/"+id, notaServicoBody(x, nil)), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfse/excluir", map[string]any{"ids": []string{id}}), 409) // nota enviada não sai
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 409)

	// XML e DANFSe local
	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
	expect(t, r, 200)
	if !strings.Contains(r.Header.Get("Content-Type"), "xml") || !strings.Contains(string(r.Body), "<") {
		t.Fatalf("xml: %s", r.Body)
	}
	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil)
	expect(t, r, 200)
	d := string(r.Body)
	if !strings.Contains(r.Header.Get("Content-Type"), "text/html") || !strings.Contains(d, "DANFSe") || !strings.Contains(d, "Comercial Serra Ltda") || !strings.Contains(d, n["chave"].(string)) ||
		!strings.Contains(d, "11.444.777/0001-61") || !strings.Contains(d, "SEM VALIDADE FISCAL") {
		t.Fatalf("danfse: %.600s", d)
	}
	if strings.Contains(d, "<script") {
		t.Fatal("o DANFSe não pode ter script")
	}
	// A CSP do app (herdada pelo blob: do DANFSe) bloqueia atributo on*=: o clique de Imprimir é ligado pelo app, que abre a aba.
	if m := regexp.MustCompile(`(?i)\son\w+\s*=`).FindString(d); m != "" {
		t.Fatalf("o DANFSe não pode ter manipulador inline (%q)", m)
	}

	// Consultar uma nota aprovada traz a situação da Sefin
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("consulta: %s", r.Body)
	}

	// Cancelar exige motivo; depois a nota fica cancelada e continua visível
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "curto"}), 422)
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"})
	expect(t, r, 200)
	if r.M()["status"] != "cancelada" || r.M()["cancelada_em"] == nil || r.M()["pode_cancelar"] != false || r.M()["motivo_cancelamento"] != "Serviço não prestado ao tomador" {
		t.Fatalf("cancelada: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 409)
	var lista struct{ Total int }
	c.do("GET", "/v1/fiscal/nfse?situacao=cancelada", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("lista de canceladas: %d", lista.Total)
	}
	// O histórico guarda emissão e cancelamento
	var ev []map[string]any
	c.do("GET", "/v1/fiscal/nfse/"+id+"/eventos", nil).JSON(&ev)
	if len(ev) < 3 {
		t.Fatalf("eventos: %v", ev)
	}
	// O número da DPS não se reaproveita: a próxima nota segue a contagem
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	if r.M()["numero"].(float64) != 2 {
		t.Fatalf("número depois do cancelamento: %s", r.Body)
	}
	// Pendências da loja travam a emissão (apuração do Simples fora do padrão)
	r = c.do("POST", "/v1/fiscal/nfse/calcular", notaServicoBody(x, map[string]any{"valor_servicos": "0"}))
	expect(t, r, 200)
	if !strings.Contains(strings.Join(anyStrings(r.M()["avisos"]), "|"), "Valor dos serviços") {
		t.Fatalf("valor zero não emite: %s", r.Body)
	}
}

func TestNFSeDeVendaEAutomacaoDaSituacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Vendas")
	x := montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)

	// Serviço com os dados fiscais da NFS-e
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Manutenção mensal", "custo": "50", "valor_venda": "300,00", "lojas": []map[string]any{{"loja_id": x.b.loja}},
		"fiscal_servico": map[string]any{"codigo_tributacao": "010101", "iss": "5", "cnae": "6209100"}})
	expect(t, r, 201)
	manut := r.M()["id"].(string)

	venda := func(itens ...map[string]any) string {
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": itens})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	semServico := venda(map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": semServico}), 422)

	v1 := venda(map[string]any{"item_id": manut, "quantidade": "2"}, map[string]any{"item_id": x.arroz, "quantidade": "1"})
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": v1})
	expect(t, r, 201)
	n := r.M()
	if n["origem"] != "venda" || n["pedido_id"] != v1 || n["totais"].(map[string]any)["servicos"] != "600.00" || n["codigo_tributacao"] != "010101" || n["aliquota_iss"] != "5" && n["aliquota_iss"] != "5.00" ||
		!strings.Contains(n["descricao"].(string), "Manutenção mensal") || n["tomador"].(map[string]any)["documento"] != "11222333000181" || n["cnae"] != "6209100" {
		t.Fatalf("nota da venda: %s", r.Body)
	}
	// Uma venda, uma NFS-e ativa: pedir de novo devolve a mesma
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": v1})
	expect(t, r, 201)
	if r.M()["id"] != n["id"] {
		t.Fatalf("a venda tem uma nota ativa só: %s", r.Body)
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/fiscal/nfse", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("notas da venda: %d", lista.Total)
	}

	// Situação com "Nota de serviço: gerar e emitir": trocar a situação da venda emite a nota
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Faturada", "cor": "verde", "nota_servico": "emitir"})
	expect(t, r, 201)
	if r.M()["nota_servico"] != "emitir" {
		t.Fatalf("situação: %s", r.Body)
	}
	emitir := r.M()["id"].(string)
	r = c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Preparada", "cor": "azul", "nota_servico": "gerar"})
	expect(t, r, 201)
	gerar := r.M()["id"].(string)

	v2 := venda(map[string]any{"item_id": manut, "quantidade": "1"})
	expect(t, c.do("PUT", "/v1/vendas/"+v2+"/situacao", map[string]any{"situacao_id": emitir}), 200)
	var l struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfse?situacao=aprovada", nil).JSON(&l)
	if l.Total != 1 || l.Items[0]["pedido_numero"] == nil || l.Items[0]["valor"] != "300.00" {
		t.Fatalf("a situação deveria ter emitido a nota: %+v", l)
	}
	v3 := venda(map[string]any{"item_id": manut, "quantidade": "1"})
	expect(t, c.do("PUT", "/v1/vendas/"+v3+"/situacao", map[string]any{"situacao_id": gerar}), 200)
	c.do("GET", "/v1/fiscal/nfse?situacao=aberta", nil).JSON(&l)
	if l.Total != 2 { // a da v1 e a da v3
		t.Fatalf("a situação deveria ter gerado só o rascunho: %+v", l)
	}
	// Mudar de novo para a mesma situação não duplica a nota
	expect(t, c.do("PUT", "/v1/vendas/"+v3+"/situacao", map[string]any{"situacao_id": x.sitVen["Em aberto"]}), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+v3+"/situacao", map[string]any{"situacao_id": gerar}), 200)
	c.do("GET", "/v1/fiscal/nfse?situacao=aberta", nil).JSON(&l)
	if l.Total != 2 {
		t.Fatalf("a venda tem uma nota ativa só: %+v", l)
	}
	// Venda sem serviço: a troca de situação funciona e a falha vai para o histórico da venda
	v4 := venda(map[string]any{"item_id": x.arroz, "quantidade": "1"})
	expect(t, c.do("PUT", "/v1/vendas/"+v4+"/situacao", map[string]any{"situacao_id": gerar}), 200)
	var falhas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'nota_servico_falhou'`, v4).Scan(&falhas); err != nil || falhas != 1 {
		t.Fatalf("falha da automação no histórico: %d, %v", falhas, err)
	}
}

func TestNFSePermissoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Perm")
	x := montarNFSe(t, c)
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	usuario := func(nome string, perms []string) *client {
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, r, 201)
		email := nome + "@nitrous.test"
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{x.b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "atendente-123"}}), 201)
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "atendente-123"})
		expect(t, l, 200)
		return &client{h: h, token: l.M()["access_token"].(string)}
	}
	sem := usuario("semfiscal", []string{"vendas.vendas.ver"})
	for _, p := range [][2]string{{"GET", "/v1/fiscal/nfse"}, {"GET", "/v1/fiscal/nfse/" + id}, {"GET", "/v1/fiscal/nfse/config"}, {"GET", "/v1/fiscal/nfse/atividades"}} {
		expect(t, sem.do(p[0], p[1], nil), 403)
	}
	expect(t, sem.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil)), 403)
	expect(t, sem.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 403)

	leitor := usuario("leitor", []string{"fiscal.nfse.ver"})
	expect(t, leitor.do("GET", "/v1/fiscal/nfse/"+id, nil), 200)
	expect(t, leitor.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil)), 403)
	expect(t, leitor.do("PUT", "/v1/fiscal/nfse/"+id, notaServicoBody(x, nil)), 403)
	expect(t, leitor.do("POST", "/v1/fiscal/nfse/excluir", map[string]any{"ids": []string{id}}), 403)
	expect(t, leitor.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 403)
	expect(t, leitor.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 403)

	// quem cria e edita ainda não emite: emitir, consultar e cancelar têm a permissão própria
	editor := usuario("editor", []string{"fiscal.nfse.ver", "fiscal.nfse.criar", "fiscal.nfse.editar", "fiscal.nfse.excluir"})
	expect(t, editor.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil)), 201)
	expect(t, editor.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 403)
	emissor := usuario("emissor", []string{"fiscal.nfse.ver", "fiscal.nfse.emitir"})
	expect(t, emissor.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	expect(t, emissor.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil), 200)
	expect(t, editor.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 403)
	expect(t, emissor.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 200)
}

func TestMCPNFSe(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado MCP NFSe")
	x := montarNFSe(t, c)
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"}) // P-01b: o padrão fiscal é bloquear; aqui a empresa libera para testar a ferramenta
	leitura := h.sessaoMCP(t, c)
	escrita := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	ctx := context.Background()

	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "listar_notas_servico", Arguments: map[string]any{"situacao": "aberta"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"total":1`) || !strings.Contains(textoMCP(res), "Comercial Serra Ltda") {
		t.Fatalf("listar_notas_servico: %s", textoMCP(res))
	}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "ver_nota_servico", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"servicos":"1000.00"`) || !strings.Contains(textoMCP(res), `"status":"aberta"`) {
		t.Fatalf("ver_nota_servico: %s", textoMCP(res))
	}
	// a chave só de leitura não cria, emite nem consulta
	for _, nome := range []string{"emitir_nfse", "consultar_nfse"} {
		res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: map[string]any{"id": id}})
		if !res.IsError {
			t.Fatalf("%s sem mcp:write deveria falhar: %s", nome, textoMCP(res))
		}
	}
	res, _ = leitura.CallTool(ctx, &mcp.CallToolParams{Name: "criar_nota_servico", Arguments: map[string]any{"valor_servicos": "10.00"}})
	if !res.IsError {
		t.Fatal("criar_nota_servico sem mcp:write deveria falhar")
	}

	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "criar_nota_servico", Arguments: map[string]any{"descricao": "Consultoria", "codigo_tributacao": "170101", "valor_servicos": "500.00", "aliquota_iss": "2.00"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"iss":"10.00"`) || !strings.Contains(textoMCP(res), `"status":"aberta"`) {
		t.Fatalf("criar_nota_servico: %s", textoMCP(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_nfse", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"aprovada"`) || !strings.Contains(textoMCP(res), `"simulada":true`) {
		t.Fatalf("emitir_nfse: %s", textoMCP(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_nfse", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"aprovada"`) {
		t.Fatalf("consultar_nfse: %s", textoMCP(res))
	}
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "emitir_nfse", Arguments: map[string]any{"id": "nao-e-uuid"}})
	if !res.IsError {
		t.Fatal("id inválido deveria falhar")
	}
}

func TestIsolamentoNFSe(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("NFSe A")
	bc, _ := h.empresa("NFSe B")
	xa := montarNFSe(t, a)
	xb := montarNFSe(t, bc)
	r := a.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Atividade da A", "codigo_tributacao": "010101"})
	expect(t, r, 201)
	ativA := r.M()["id"].(string)
	r = a.do("POST", "/v1/fiscal/nfse", notaServicoBody(xa, nil))
	expect(t, r, 201)
	na := r.M()["id"].(string)

	var l struct{ Total int }
	bc.do("GET", "/v1/fiscal/nfse", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu notas de serviço da A")
	}
	bc.do("GET", "/v1/fiscal/nfse/atividades", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu atividades da A")
	}
	for _, p := range [][2]string{{"GET", "/v1/fiscal/nfse/" + na}, {"GET", "/v1/fiscal/nfse/" + na + "/xml"}, {"GET", "/v1/fiscal/nfse/" + na + "/danfse"}, {"GET", "/v1/fiscal/nfse/" + na + "/eventos"},
		{"POST", "/v1/fiscal/nfse/" + na + "/emitir"}, {"POST", "/v1/fiscal/nfse/" + na + "/consultar"}, {"POST", "/v1/fiscal/nfse/" + na + "/duplicar"}, {"GET", "/v1/fiscal/nfse/atividades/" + ativA}} {
		expect(t, bc.do(p[0], p[1], nil), 404)
	}
	expect(t, bc.do("PUT", "/v1/fiscal/nfse/"+na, notaServicoBody(xb, nil)), 404)
	expect(t, bc.do("POST", "/v1/fiscal/nfse/"+na+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Tentativa de cancelar a nota alheia"}), 404)
	expect(t, bc.do("PUT", "/v1/fiscal/nfse/atividades/"+ativA, map[string]any{"nome": "X", "codigo_tributacao": "010101"}), 404)
	expect(t, bc.do("DELETE", "/v1/fiscal/nfse/atividades/"+ativA, nil), 404)
	// B não usa atividade, cliente nem loja da A
	expect(t, bc.do("POST", "/v1/fiscal/nfse", notaServicoBody(xb, map[string]any{"atividade_id": ativA})), 422)
	expect(t, bc.do("POST", "/v1/fiscal/nfse", notaServicoBody(xa, nil)), 422)
	expect(t, bc.do("POST", "/v1/fiscal/nfse", notaServicoBody(xb, map[string]any{"loja_id": xa.b.loja})), 422)
	expect(t, bc.do("GET", "/v1/fiscal/nfse/config?loja_id="+xa.b.loja, nil), 404)
	expect(t, bc.do("PUT", "/v1/fiscal/nfse/config?loja_id="+xa.b.loja, configNFSe(nil)), 404)
	expect(t, bc.do("POST", "/v1/fiscal/nfse/excluir", map[string]any{"ids": []string{na}}), 404)
	expect(t, a.do("GET", "/v1/fiscal/nfse/"+na, nil), 200)

	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'NFSe B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// FK composta: uma linha da B não pode apontar para registro da A
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, token, atividade_id) VALUES (gen_random_uuid(), $1, $2, 99, 'tok-iso-nfse1', $3)`, tenantB, lojaB, ativA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da atividade deveria barrar: %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, token, tomador_id) VALUES (gen_random_uuid(), $1, $2, 98, 'tok-iso-nfse2', $3)`, tenantB, lojaB, xa.cliente)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do tomador deveria barrar: %v", err)
	}
	var lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT l.id::text FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'NFSe A'`).Scan(&lojaA)
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, token) VALUES (gen_random_uuid(), $1, $2, 97, 'tok-iso-nfse3')`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta da loja deveria barrar: %v", err)
	}
	for _, tabela := range []string{"nfse_lojas", "nfse_atividades", "notas_servico"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
}
