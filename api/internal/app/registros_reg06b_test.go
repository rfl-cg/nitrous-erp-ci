package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/rotas"
)

// REG-06B: gravações de vendas, cadastros, estoque, financeiro e fiscal que não deixavam linha no audit_log.

// registrosDe conta as linhas (entidade, ação) da empresa com autor, canal e código da operação, e devolve os dados delas.
func registrosDe(t *testing.T, h *harness, empresa, entidade, acao, canal string) (n int, dados string) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(string_agg(dados::text, ' '), '') FROM audit_log
		WHERE tenant_id = $1 AND entidade = $2 AND acao = $3 AND canal = $4 AND ator_id IS NOT NULL AND coalesce(ator_nome,'') <> '' AND operacao_id IS NOT NULL`,
		empresa, entidade, acao, canal).Scan(&n, &dados); err != nil {
		t.Fatal(err)
	}
	return n, dados
}

func TestRegistroDeOperacoesSemAuditoria(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Cobertura")
	emp := h.tenantDe(t, "Registro Cobertura")
	// o canal dos registros é o da sessão por token destes testes
	canal := "api"

	// pede faz a chamada e exige exatamente uma linha nova do par (entidade, ação)
	pede := func(entidade, acao, metodo, rota string, corpo any) resp {
		t.Helper()
		antes, _ := registrosDe(t, h, emp, entidade, acao, canal)
		r := c.do(metodo, rota, corpo)
		if r.Status >= 300 {
			t.Fatalf("%s %s: %d %s", metodo, rota, r.Status, r.Body)
		}
		if n, _ := registrosDe(t, h, emp, entidade, acao, canal); n != antes+1 {
			t.Fatalf("%s %s: esperava 1 registro novo %s/%s, veio %d", metodo, rota, entidade, acao, n-antes)
		}
		return r
	}
	novo := func(entidade, acao, rota string, corpo map[string]any) string {
		t.Helper()
		id, _ := pede(entidade, acao, "POST", rota, corpo).M()["id"].(string)
		return id
	}
	faz := func(entidade, acao, metodo, rota string, corpo any) {
		t.Helper()
		pede(entidade, acao, metodo, rota, corpo)
	}
	// cadastro auxiliar: criar, alterar e excluir
	ciclo := func(entidade, criada, atualizada, excluida, rota string, corpo map[string]any, novoNome string) {
		t.Helper()
		id := novo(entidade, criada, rota, corpo)
		alterado := map[string]any{}
		for k, v := range corpo {
			alterado[k] = v
		}
		alterado["nome"] = novoNome
		faz(entidade, atualizada, "PUT", rota+"/"+id, alterado)
		faz(entidade, excluida, "DELETE", rota+"/"+id, nil)
	}

	ciclo("campo_extra", "criado", "atualizado", "excluido", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Ramo", "tipo": "texto"}, "Segmento")
	ciclo("centro_custo", "criado", "atualizado", "excluido", "/v1/centros-custo", map[string]any{"nome": "Obra"}, "Obra nova")
	ciclo("motivo_perda_estoque", "criado", "atualizado", "excluido", "/v1/motivos-perda-estoque", map[string]any{"nome": "Chuva de teste"}, "Alagamento de teste")
	ciclo("motivo_perda", "criado", "atualizado", "excluido", "/v1/motivos-perda", map[string]any{"nome": "Frete de teste"}, "Frete caro de teste")
	ciclo("unidade", "criada", "atualizada", "excluida", "/v1/unidades", map[string]any{"nome": "Fardo de teste", "sigla": "FDT"}, "Fardo grande de teste")
	ciclo("canal_venda", "criado", "atualizado", "excluido", "/v1/canais-venda", map[string]any{"nome": "Feira de teste"}, "Feira livre de teste")
	ciclo("forma_pagamento", "criada", "atualizada", "excluida", "/v1/formas-pagamento", map[string]any{"nome": "Permuta de teste", "tipo": "outro"}, "Permuta de produtos de teste")

	grade := novo("grade", "criada", "/v1/grades", map[string]any{"nome": "Sabores", "valores": []string{"Coco"}})
	faz("grade", "atualizada", "PUT", "/v1/grades/"+grade, map[string]any{"nome": "Sabores 2", "valores": []string{"Coco", "Uva"}})
	faz("grade", "excluidas_em_massa", "POST", "/v1/grades/excluir", map[string]any{"ids": []string{grade}})

	grupo := novo("grupo_produto", "salvo", "/v1/grupos-produtos", map[string]any{"nome": "Bebidas"})
	faz("grupo_produto", "excluido", "DELETE", "/v1/grupos-produtos/"+grupo, nil)

	// mensagem: a primeira do modelo é a padrão (não se exclui); a segunda pode ser excluída
	novo("modelo_mensagem", "criado", "/v1/mensagens-venda", map[string]any{"modelo": "venda", "assunto": "Sua compra", "corpo_email": "Segue [link]"})

	v := montarVendas(t, c)
	tab := novo("tabela_preco", "criada", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "lojas": []string{v.b.loja}})
	faz("tabela_preco", "excluida", "DELETE", "/v1/tabelas-preco/"+tab, nil)

	// configurações da empresa
	faz("config_gerais", "alterada", "PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": false})
	faz("financeiro_config", "alterada", "PUT", "/v1/financeiro/configuracoes", map[string]any{"texto_fatura": "Pague em dia."})
	// só há registro quando algo muda: cada salvamento inverte uma chave
	for _, x := range []struct{ entidade, rota, chave string }{{"estoque_config", "/v1/estoque/configuracoes", "localizacao"},
		{"vendas_config", "/v1/vendas-config", "vender_sem_estoque"}, {"campo_config", "/v1/campo/config", "filtrar_estoque"}} {
		cfg := c.do("GET", x.rota, nil).M()
		delete(cfg, "$schema")
		atual, _ := cfg[x.chave].(bool)
		cfg[x.chave] = !atual
		faz(x.entidade, "alterada", "PUT", x.rota, cfg)
	}

	// painel e perfis de percentuais (do próprio usuário)
	itens := []map[string]any{itemLayout("k1", "kpi_faturamento", "S")}
	layout := novo("painel_layout", "criado", "/v1/painel/layouts", map[string]any{"nome": "Meu dia", "itens": itens})
	faz("painel_layout", "atualizado", "PUT", "/v1/painel/layouts/"+layout, map[string]any{"nome": "Meu dia 2", "itens": itens})
	faz("painel_layout", "padrao_definido", "POST", "/v1/painel/layouts/"+layout+"/padrao", nil)
	faz("painel_layout", "excluido", "DELETE", "/v1/painel/layouts/"+layout, nil)
	perfil := novo("perfil_percentuais", "salvo", "/v1/campo/perfis-percentuais", map[string]any{"nome": "Varejo", "itens": []map[string]any{{"nome": "ICMS", "percentual": "12"}}})
	faz("perfil_percentuais", "excluido", "DELETE", "/v1/campo/perfis-percentuais/"+perfil, nil)
	rel := novo("relatorio_personalizado", "criado", "/v1/relatorios-personalizados", entradaPers("Vendas do mês", "eu", defVendas(nil)))
	faz("relatorio_personalizado", "atualizado", "PUT", "/v1/relatorios-personalizados/"+rel, entradaPers("Vendas do ano", "eu", defVendas(nil)))
	faz("relatorio_personalizado", "excluido", "DELETE", "/v1/relatorios-personalizados/"+rel, nil)

	// comentário e revisão no orçamento: o texto do comentário não vai para o registro
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": v.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": v.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	faz("anotacao", "criada", "POST", "/v1/orcamentos/"+orc+"/anotacoes", map[string]any{"texto": "Ligar para a Maria 11 99999-0000"})
	if _, d := registrosDe(t, h, emp, "anotacao", "criada", canal); strings.Contains(d, "Maria") || strings.Contains(d, "99999") {
		t.Fatalf("o texto do comentário entrou no registro: %s", d)
	}
	faz("pedido_revisao", "criada", "POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{})

	// nada disso entra no histórico do documento (é o que decide quem ainda pode aprová-lo)
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade_id = $2 AND acao <> 'criado'`, emp, orc); n != 0 {
		t.Fatalf("o comentário ou a revisão entrou no histórico do orçamento: %d linhas", n)
	}

	// recusada não deixa registro: a auditoria vai na mesma transação
	novo("centro_custo", "criado", "/v1/centros-custo", map[string]any{"nome": "Único"})
	antes, _ := registrosDe(t, h, emp, "centro_custo", "criado", canal)
	expect(t, c.do("POST", "/v1/centros-custo", map[string]any{"nome": "Único"}), 422)
	if n, _ := registrosDe(t, h, emp, "centro_custo", "criado", canal); n != antes {
		t.Fatalf("pedido recusado deixou registro: %d → %d", antes, n)
	}
}

// O mesmo service pelo MCP: o registro sai com o canal do agente.
func TestRegistroDeCadastroAuxiliarPeloMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Agente")
	ag := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	if _, err := chamarMCP(ag, "salvar_centro_custo", map[string]any{"nome": "Obra MCP"}); err != nil {
		t.Fatal(err)
	}
	emp := h.tenantDe(t, "Registro Agente")
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'centro_custo' AND acao = 'criado' AND canal = 'mcp' AND operacao_id IS NOT NULL`, emp); n != 1 {
		t.Fatalf("centro de custo pelo MCP: esperava 1 registro no canal mcp, veio %d", n)
	}
}

// registroOp é uma linha da tabela: a chamada e o par (entidade, ação) que ela deixa. `linhas` é quantas linhas novas (0 = nada mudou).
type registroOp struct {
	entidade, acao, metodo, rota string
	corpo                        any
	linhas                       int
}

// confereRegistros faz cada chamada e conta as linhas novas do par, com autor, canal e operação.
func confereRegistros(t *testing.T, h *harness, c *client, empresa string, ops []registroOp) {
	t.Helper()
	for _, o := range ops {
		antes, _ := registrosDe(t, h, empresa, o.entidade, o.acao, "api")
		r := c.do(o.metodo, o.rota, o.corpo)
		if r.Status >= 300 {
			t.Fatalf("%s %s: %d %s", o.metodo, o.rota, r.Status, r.Body)
		}
		if n, _ := registrosDe(t, h, empresa, o.entidade, o.acao, "api"); n-antes != o.linhas {
			t.Errorf("%s %s: esperava %d registro(s) %s/%s, veio %d", o.metodo, o.rota, o.linhas, o.entidade, o.acao, n-antes)
		}
	}
}

// Tipos auxiliares, tags, ordem das listas e o que não muda nada.
func TestRegistroDeAuxiliaresTagsEOrdem(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Ordem")
	emp := h.tenantDe(t, "Registro Ordem")
	v := montarVendas(t, c)
	cria := func(rota string, corpo any) string {
		t.Helper()
		r := c.do("POST", rota, corpo)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	var ops []registroOp
	add := func(entidade, acao, metodo, rota string, corpo any, linhas int) {
		ops = append(ops, registroOp{entidade, acao, metodo, rota, corpo, linhas})
	}

	for entidade, rota := range map[string]string{"tipo_contato": "/v1/tipos-contato", "tipo_endereco": "/v1/tipos-endereco"} {
		add(entidade, "criado", "POST", rota, map[string]any{"nome": "Cobertura"}, 1)
		confereRegistros(t, h, c, emp, ops)
		ops = nil
		var id string
		var lista []map[string]any
		c.do("GET", rota+"?q=Cobertura", nil).JSON(&lista)
		id = lista[0]["id"].(string)
		add(entidade, "atualizado", "PUT", rota+"/"+id, map[string]any{"nome": "Cobertura 2"}, 1)
		add(entidade, "atualizado", "PUT", rota+"/"+id, map[string]any{"nome": "Cobertura 2"}, 0)
		add(entidade, "excluido", "DELETE", rota+"/"+id, nil, 1)
	}

	// salvar sem mudar nada não registra
	centro := cria("/v1/centros-custo", map[string]any{"nome": "Depósito"})
	add("centro_custo", "atualizado", "PUT", "/v1/centros-custo/"+centro, map[string]any{"nome": "Depósito"}, 0)
	canalV := cria("/v1/canais-venda", map[string]any{"nome": "Balcão de teste"})
	add("canal_venda", "atualizado", "PUT", "/v1/canais-venda/"+canalV, map[string]any{"nome": "Balcão de teste"}, 0)
	cfg := c.do("GET", "/v1/vendas-config", nil).M()
	delete(cfg, "$schema")
	expect(t, c.do("PUT", "/v1/vendas-config", cfg), 200)
	cfg = c.do("GET", "/v1/vendas-config", nil).M()
	delete(cfg, "$schema")
	add("vendas_config", "alterada", "PUT", "/v1/vendas-config", cfg, 0)
	add("config_gerais", "alterada", "PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 30, "bloquear_documento_repetido": false}, 1)
	add("config_gerais", "alterada", "PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 30, "bloquear_documento_repetido": false}, 0)
	add("grade", "excluidas_em_massa", "POST", "/v1/grades/excluir", map[string]any{"ids": []string{"018f0000-0000-7000-8000-000000000001"}}, 0)
	add("cotacao", "excluidas_em_massa", "POST", "/v1/cotacoes/excluir", map[string]any{"ids": []string{"018f0000-0000-7000-8000-000000000001"}}, 0)
	itens := []map[string]any{itemLayout("k1", "kpi_faturamento", "S")}
	layout := cria("/v1/painel/layouts", map[string]any{"nome": "Ordem", "itens": itens})
	add("painel_layout", "padrao_definido", "POST", "/v1/painel/layouts/"+layout+"/padrao", nil, 1)
	add("painel_layout", "padrao_definido", "POST", "/v1/painel/layouts/"+layout+"/padrao", nil, 0)
	add("painel_layout", "padrao_removido", "DELETE", "/v1/painel/layouts/"+layout+"/padrao", nil, 1)

	// tags do produto
	tag := "/v1/produtos/tags"
	add("tag_produto", "criada", "POST", tag, map[string]any{"nome": "Promo"}, 1)
	confereRegistros(t, h, c, emp, ops)
	ops = nil
	var tags struct{ Items []map[string]any }
	c.do("GET", tag, nil).JSON(&tags)
	tid := tags.Items[0]["id"].(string)
	add("tag_produto", "atualizada", "PUT", tag+"/"+tid, map[string]any{"nome": "Oferta"}, 1)
	add("produto", "tags_alteradas", "PUT", "/v1/produtos/"+v.arroz+"/tags", map[string]any{"tags": []string{tid}}, 1)
	add("produto", "tags_alteradas", "PUT", "/v1/produtos/"+v.arroz+"/tags", map[string]any{"tags": []string{tid}}, 0)
	add("tag_produto", "em_massa", "POST", tag+"/em-massa", map[string]any{"ids": []string{v.arroz}, "retirar": []string{tid}}, 1)
	add("tag_produto", "em_massa", "POST", tag+"/em-massa", map[string]any{"ids": []string{v.arroz}, "retirar": []string{tid}}, 0)
	add("tag_produto", "excluida", "DELETE", tag+"/"+tid, nil, 1)

	// preço do fornecedor e ordem das fotos
	forn := cria("/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Distribuidora de teste"})
	preco := "/v1/produtos/" + v.arroz + "/precos-fornecedor/" + forn
	add("produto", "preco_fornecedor_definido", "PUT", preco, map[string]any{"preco": "10"}, 1)
	add("produto", "preco_fornecedor_definido", "PUT", preco, map[string]any{"preco": "10"}, 0)
	var fotos []string
	for _, nome := range []string{"a.png", "b.png"} {
		r := c.upload("/v1/produtos/"+v.arroz+"/fotos", nome, fotoPNG(t, 200, 200))
		expect(t, r, 201)
		fotos = append(fotos, r.M()["id"].(string))
	}
	ordemFotos := "/v1/produtos/" + v.arroz + "/fotos/ordem"
	add("produto", "fotos_ordenadas", "PUT", ordemFotos, map[string]any{"ids": []string{fotos[1], fotos[0]}}, 1)
	add("produto", "fotos_ordenadas", "PUT", ordemFotos, map[string]any{"ids": []string{fotos[1], fotos[0]}}, 0)

	// financeiro: regras, cartões, rateio e comentário
	var regras []string
	for _, nome := range []string{"Tarifa", "Juros"} {
		regras = append(regras, cria("/v1/financeiro/conciliacao/regras", map[string]any{"nome": nome, "texto": nome, "acao": "baixar"}))
	}
	add("conciliacao_regra", "reordenadas", "POST", "/v1/financeiro/conciliacao/regras/ordem", map[string]any{"ids": []string{regras[1], regras[0]}}, 1)
	add("conciliacao_regra", "reordenadas", "POST", "/v1/financeiro/conciliacao/regras/ordem", map[string]any{"ids": []string{regras[1], regras[0]}}, 0)
	add("cartao_parcela", "reprocessadas", "POST", "/v1/financeiro/cartoes/adquirentes/stone/reprocessar", nil, 0) // nada a reprocessar
	fin := montarFin(t, c)
	conta := cria("/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"pessoa_id": v.cliente, "valor": "50", "vencimento": "2027-03-01"}))
	add("anotacao", "criada", "POST", "/v1/financeiro/contas-a-receber/"+conta+"/anotacoes", map[string]any{"texto": "Cobrar na sexta"}, 1)
	add("cobranca_contato", "registrado", "POST", "/v1/financeiro/cobranca/contas/"+conta+"/contatos", map[string]any{"canal": "manual"}, 1)
	add("pedido_envio", "link_enviado_whatsapp", "POST", "/v1/vendas/enviar", map[string]any{"ids": []string{criaVendaSimples(t, c, v)}, "canal": "whatsapp"}, 1)
	confereRegistros(t, h, c, emp, ops)
}

func criaVendaSimples(t *testing.T, c *client, v cenarioVenda) string {
	t.Helper()
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": v.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": v.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// Entregas, envio por WhatsApp, CRM de campo, prospecção e monitor de preços.
func TestRegistroDeEntregasECampo(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Registro Entregas")
	emp := h.tenantDe(t, "Registro Entregas")
	k.canalWhatsApp(t, h)
	v1, v2 := k.venda(t), k.venda(t)
	k.comTelefone(t, h, k.x.cliente, "75999990000")
	confereRegistros(t, h, k.c, emp, []registroOp{{"pedido_envio", "enviado_por_whatsapp", "POST", "/v1/vendas/" + v1 + "/enviar-whatsapp",
		map[string]any{"consentimento_confirmado": true}, 1}})

	carga, paradas := k.cargaComVendas(t, v1, v2)
	rota := "/v1/entregas/" + carga
	confereRegistros(t, h, k.c, emp, []registroOp{
		{"entrega", "reordenada", "PUT", rota + "/rota", map[string]any{"paradas": []string{paradas[1], paradas[0]}}, 1},
		{"entrega", "reordenada", "PUT", rota + "/rota", map[string]any{"paradas": []string{paradas[1], paradas[0]}}, 0},
		{"entrega", "chegada_registrada", "POST", rota + "/paradas/" + paradas[1] + "/chegou", map[string]any{}, 1},
		{"entrega", "parada_adiada", "POST", rota + "/paradas/" + paradas[1] + "/adiar", map[string]any{"motivo": "Fechado"}, 1},
	})
}

func TestRegistroDeCRMeCampo(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Registro CRM")
	emp := h.tenantDe(t, "Registro CRM")
	f := falso(t, h)
	f.Fixar("rua teste 1,", pontoBase)
	f.Fixar("rua teste 2,", rotas.Ponto{})
	// um localizado e um não localizado: a quantidade conta só o localizado
	confereRegistros(t, h, c.ger, emp, []registroOp{{"cliente_ancora", "geocodificados", "POST", "/v1/rotas-visita/ancoras/geocodificar",
		map[string]any{"cliente_ids": c.clientes[:2]}, 1}})
	if _, d := registrosDe(t, h, emp, "cliente_ancora", "geocodificados", "api"); !strings.Contains(d, `"quantidade": 1`) {
		t.Errorf("a quantidade deveria contar só os localizados: %s", d)
	}

	camp, it := campanhaExec(t, c)
	exec := uuid.NewString()
	expect(t, c.vend.do("POST", "/v1/campo/execucoes", map[string]any{"id": exec, "campanha_id": camp, "cliente_id": c.clientes[0], "status": "rascunho",
		"iniciada_em": "2026-11-09T12:00:00Z", "respostas": respostasExec(it, "")[:1]}), 200)
	foto := "/v1/campo/execucoes/" + exec + "/fotos/" + uuid.NewString()
	corpoFoto := map[string]any{"foto": jpegMini, "tirada_em": "2026-11-09T12:00:00Z"}
	confereRegistros(t, h, c.vend, emp, []registroOp{
		{"crm_execucoes", "foto_enviada", "POST", foto, corpoFoto, 1},
		{"crm_execucoes", "foto_enviada", "POST", foto, corpoFoto, 0}, // reenvio do app sem sinal
	})

	in := entradaProspeccao("Mercadinho de teste", -38.50)
	url := prospecURL + "/" + in["id"].(string)
	confereRegistros(t, h, c.x.admin, emp, []registroOp{
		{"prospeccao", "criada", "POST", prospecURL, in, 1},
		{"prospeccao", "encaminhada", "POST", url + "/encaminhar", map[string]any{"vendedor_id": c.vendID}, 1},
		{"prospeccao", "visita", "POST", url + "/situacao", map[string]any{"acao": "visita"}, 1},
		{"prospeccao", "convertida", "POST", url + "/cliente", map[string]any{"nome": "Mercadinho de teste", "tipo_pessoa": "PJ"}, 1},
	})
}

func TestRegistroDePaginaDoMonitor(t *testing.T) {
	h := setupConcorrentes(t, novaIAMonitor(t, encarteJSON), nil)
	c, _ := h.empresa("Registro Monitor")
	emp := h.tenantDe(t, "Registro Monitor")
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": empresaConc(t, c, "Atacado de teste"), "tipo": "foto", "valido_de": "2026-11-26", "valido_ate": "2026-11-30"})
	expect(t, r, 201)
	envio := r.M()["id"].(string)
	expect(t, c.upload("/v1/precos-concorrentes/envios/"+envio+"/paginas", "p.png", pngMinimo), 201)
	if n, _ := registrosDe(t, h, emp, "monitor_envio", "pagina_anexada", "api"); n != 1 {
		t.Fatalf("página anexada: %d registros", n)
	}
}

// E-mail com XML: o recebimento é do sistema (sem pessoa) e não conta como uso no console; confirmar e descartar têm autor.
func TestRegistroDeEmailComXML(t *testing.T) {
	h := setupEntradaXML(t)
	c, _ := h.empresa("Registro XML")
	emp := h.tenantDe(t, "Registro XML")
	montarFiscal(t, c)
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	end := enderecoDe(t, c)
	nfe := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8101, true)
	recebe := func(msg string) string {
		t.Helper()
		expect(t, enviarWorker(t, h, emailFalso{Para: end, De: "vendas@fornecedor.test", MensagemID: msg, Anexos: map[string][]byte{"n.xml": nfe}}, "", ""), 200)
		var id string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM entrada_xml_mensagens WHERE mensagem_id = $1`, msg).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	um, dois := recebe("<r1@x>"), recebe("<r2@x>")
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'entrada_xml' AND acao = 'recebida' AND ator_tipo = 'sistema'`, emp); n != 2 {
		t.Fatalf("recebidas: %d registros do sistema", n)
	}
	confereRegistros(t, h, c, emp, []registroOp{
		{"entrada_xml", "confirmada", "POST", "/v1/fiscal/entrada-xml/mensagens/" + um + "/confirmar", nil, 1},
		{"entrada_xml", "descartada", "POST", "/v1/fiscal/entrada-xml/mensagens/" + dois + "/descartar", nil, 1},
	})
	// o filtro do console: só as linhas de gente e de integração contam
	total := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND ator_tipo <> 'sistema'`, emp)
	if n := contar(t, h, `SELECT atual::int FROM app_console_uso_empresas(14) WHERE empresa_id = $1`, emp); n != total {
		t.Fatalf("o console contou %d, esperava %d (sem os registros do sistema)", n, total)
	}
	if n := contar(t, h, `SELECT coalesce(sum(eventos), 0)::int FROM app_console_uso_modulos(30) WHERE entidade = 'entrada_xml'`); n != 2 {
		t.Fatalf("o uso por módulo contou %d linhas do e-mail, esperava só as 2 de pessoa", n)
	}
}

// Ordem das situações e das categorias da DRE (só a mudança registra) e exclusão de tabela de rateio.
func TestRegistroDeOrdemDasSituacoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Situacoes")
	emp := h.tenantDe(t, "Registro Situacoes")
	type linha struct {
		ID           string `json:"id"`
		Etapa        string `json:"etapa"`
		Ordem        int    `json:"ordem"`
		AtualizadoEm string `json:"atualizado_em"`
	}
	for _, x := range []struct{ entidade, lista, ordem, etapa string }{
		{"situacao_pedido", "/v1/situacoes-pedido", "/v1/situacoes-pedido/venda/ordem", "venda"},
		{"situacao_compra", "/v1/situacoes-compra", "/v1/situacoes-compra/ordem", ""},
		{"situacao_financeiro", "/v1/financeiro/situacoes", "/v1/financeiro/situacoes/ordem", ""},
		{"categoria_dre", "/v1/financeiro/categorias-dre", "/v1/financeiro/categorias-dre/ordem", ""},
	} {
		// grava a lista invertida (inverter = true) ou como está, com a precondição recém-carregada
		grava := func(inverter bool, linhas int) {
			t.Helper()
			var todas []linha
			c.do("GET", x.lista, nil).JSON(&todas)
			// a tela da DRE agrupa as linhas: «como está» é a ordem gravada
			slices.SortStableFunc(todas, func(a, b linha) int { return a.Ordem - b.Ordem })
			ids, ordens, versoes := []string{}, map[string]int{}, map[string]string{}
			for _, l := range todas {
				if x.etapa != "" && l.Etapa != x.etapa {
					continue
				}
				ids, ordens[l.ID], versoes[l.ID] = append(ids, l.ID), l.Ordem, l.AtualizadoEm
			}
			if len(ids) < 2 {
				t.Fatalf("%s: a lista precisa de duas linhas, veio %d", x.lista, len(ids))
			}
			if inverter {
				slices.Reverse(ids)
			}
			confereRegistros(t, h, c, emp, []registroOp{{x.entidade, "reordenadas", "PUT", x.ordem, map[string]any{"ids": ids, "ordens": ordens, "versoes": versoes}, linhas}})
		}
		grava(true, 1)
		grava(false, 0)
	}
	b := montarFin(t, c)
	r := c.do("POST", "/v1/financeiro/tabelas-rateio", map[string]any{"nome": "Rateio de teste", "disponivel_em": "pagar",
		"itens": []map[string]any{{"plano_conta_id": b.despesa, "percentual": "100"}}})
	expect(t, r, 201)
	confereRegistros(t, h, c, emp, []registroOp{{"tabela_rateio", "excluida", "DELETE", "/v1/financeiro/tabelas-rateio/" + r.M()["id"].(string), nil, 1}})
}
