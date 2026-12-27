package mcpserver

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"nitrous/api/internal/aprovacaomcp"
)

// MCP-68: o que a tela de aprovação precisa saber de cada ferramenta que grava por cima de um registro. Ferramenta nova
// atualizar_, salvar_, editar_ ou definir_ entra aqui (ou em semGravacao, com o motivo): o teste TestGravacoesDeclaradas cobra.

// gravacao é a Gravacao (envelope, o que o omitido vira) e de onde sai o estado atual: a ferramenta de leitura, pelo mesmo
// service e com as permissões de quem revisa.
type gravacao struct {
	aprovacaomcp.Gravacao
	ler   string            // ferramenta de leitura
	args  []string          // campos do pedido repassados à leitura («destino=origem» quando o nome difere)
	chave string            // campo que acha o registro numa lista (no pedido e na leitura); vazio = a leitura devolve o próprio registro
	de    string            // nome da chave no pedido, quando difere do da leitura
	falta map[string]string // argumento da leitura quando o pedido não o traz
	em    string            // lista da resposta em que o registro está, quando outra lista também leva a chave
}

var gravacoes = map[string]gravacao{}

// semGravacao: grava por cima, mas não há o que comparar. O motivo é obrigatório.
var semGravacao = map[string]string{
	"definir_frequencia_visita":        "troca só a frequência e o dia; a lista é paginada e não acha um cliente pelo id",
	"salvar_preferencias_notificacao":  "somente desativa o e-mail dos avisos citados: nada é substituído",
	"salvar_separacao_entrega":         "anota o que foi separado, linha a linha: a linha não citada continua como está",
	"salvar_mapa_migracao_gestaoclick": "vincula lojas do GestãoClick às do Nitrous: não há leitura do mapa atual",
	"atualizar_repasses_canais":        "consulta o canal e grava o que ele responder: o pedido não leva dado do registro",
	"atualizar_situacao_prospeccao":    "é uma ação (acao) sobre a prospecção: não substitui campo e a ficha não tem «acao» para comparar",
	"salvar_simples_rtc":               "o service mantém o que não vem (resolverSimplesRTC e coalesce): nada se perde",
	"salvar_numeracao_producao":        "modelo, série e número omitidos ficam como estão, e baixar o número exige confirmar_reducao: nada se perde sem pedido",
	"salvar_publico_promocao":          "cria sempre um público novo (INSERT): não grava por cima",
	"salvar_avisos_email":              "o tipo ausente fica como está e a lista casa pelo tipo, não pela posição: nada se perde",
}

// O catálogo: substitui = o omitido se perde (ou vira o padrão); parcial = só muda o que vem, e a leitura serve ao «antes».
func init() {
	substitui := func(nome, envelope string, g gravacao) {
		g.Envelope, g.Substitui = envelope, true
		gravacoes[nome] = g
	}
	parcial := func(nome, envelope string, g gravacao) {
		g.Envelope = envelope
		gravacoes[nome] = g
	}
	ver := func(ler string, args ...string) gravacao {
		if len(args) == 0 {
			args = []string{"id"}
		}
		return gravacao{ler: ler, args: args}
	}
	lista := func(ler string, args ...string) gravacao { return gravacao{ler: ler, args: args, chave: "id"} }
	config := func(ler string, args ...string) gravacao { return gravacao{ler: ler, args: args} }
	com := func(g gravacao, mantem []string, padrao map[string]string) gravacao {
		g.Mantem, g.Padrao = mantem, padrao
		return g
	}
	sim := func(campos ...string) map[string]string {
		m := map[string]string{}
		for _, c := range campos {
			m[c] = "sim"
		}
		return m
	}

	// Cadastros
	for _, papel := range []string{"cliente", "fornecedor", "transportadora"} {
		g := com(ver("ver_"+papel), []string{"aviso_venda", "condicao_pagamento_id", "matriz_id", "orgao_publico", "venda_situacao", "compra_situacao"},
			map[string]string{"ativo": "sim", "pais": "Brasil"})
		// o motivo e a data só se perdem quando a situação vem sem eles
		g.Junto = map[string]string{"venda_motivo": "venda_situacao", "venda_libera_em": "venda_situacao", "compra_motivo": "compra_situacao", "compra_libera_em": "compra_situacao"}
		substitui("atualizar_"+papel, "campos", g)
	}
	for tipo, movimenta := range map[string]string{"produto": "sim", "servico": "não"} {
		p := sim("ativo", "emite_nota", "vendido_separado")
		p["movimenta_estoque"], p["produto_especifico"], p["fator_compra"] = movimenta, "nao", "1"
		p["precos"] = "recalculados pela margem de cada tabela"
		substitui("atualizar_"+tipo, "campos", com(ver("ver_"+tipo), []string{"controle_lote", "aviso_venda", "garantia_meses", "garantia_fornecedor_meses", "codigo"}, p))
	}
	sv := ver("ver_cliente")
	sv.De = map[string]string{"situacao": "venda_situacao", "motivo": "venda_motivo", "libera_em": "venda_libera_em"}
	substitui("definir_situacao_venda_cliente", "", sv)
	substitui("definir_regras_venda_funcionario", "", ver("obter_regras_venda_funcionario"))
	substitui("definir_preco_fornecedor_item", "", com(gravacao{ler: "listar_precos_fornecedor_item", args: []string{"produto_id"}, chave: "fornecedor_id",
		em: "fornecedores"}, []string{"qtd_minima", "prazo_dias"}, nil)) // o histórico também leva o fornecedor_id
	for _, t := range []string{"tipo_contato", "tipo_endereco"} {
		substitui("salvar_"+t, "", lista("listar_tipos_"+strings.TrimPrefix(t, "tipo_")))
	}
	substitui("salvar_campo_extra", "", com(lista("listar_campos_extras"), nil, map[string]string{"impressao": "preenchido"}))
	substitui("salvar_unidade", "", lista("listar_unidades"))
	parcial("atualizar_oportunidade", "", ver("ver_oportunidade")) // campo-54: CRM de campo
	parcial("salvar_etapa_oportunidade", "", lista("listar_etapas_oportunidade"))
	substitui("salvar_campanha_execucao", "", com(lista("listar_campanhas_execucao"), nil, map[string]string{"ativa": "sim"}))
	substitui("salvar_regiao_carteira", "", com(lista("listar_regioes_carteira"), nil, map[string]string{"ativa": "sim", "ordem": "0"})) // CRM-G02
	substitui("salvar_grupo_produtos", "", com(lista("listar_grupos_produtos"), nil, map[string]string{"slug": "gerado pelo nome"}))
	substitui("salvar_tabela_preco", "", com(lista("listar_tabelas_preco"), []string{"lucro_pct"},
		map[string]string{"ativo": "sim", "forma_utilizacao": "ilimitada"}))
	substitui("salvar_grade", "", lista("listar_grades"))
	substitui("salvar_modelo_etiqueta", "", lista("listar_modelos_etiqueta"))
	substitui("salvar_cupom", "", com(lista("listar_cupons"), nil, sim("ativo")))
	substitui("salvar_promocao", "", com(lista("listar_promocoes"), nil, sim("ativo")))
	substitui("salvar_regra_preco", "", com(gravacao{ler: "regras_de_preco", args: []string{"id=tabela_id"}, chave: "id"}, nil, sim("ativo")))
	substitui("salvar_alternativo_item", "", gravacao{ler: "listar_alternativos_item", args: []string{"produto_id"}, chave: "id", de: "vinculo_id"})
	substitui("salvar_embalagem_produto", "", gravacao{ler: "listar_embalagens_produto", args: []string{"produto_id"}, chave: "id", de: "embalagem_id"})
	parcial("salvar_tag_item", "", lista("listar_tags_item"))
	parcial("salvar_etiqueta_cliente", "", lista("listar_etiquetas_clientes"))

	// CRM de campo: a meta de valor e a loja omitidas ficam; o resto omitido é limpo
	substitui("definir_metas_vendedor", "", com(ver("ver_metas_vendedor", "vendedor_id", "mes"), []string{"valor", "loja_id"}, nil))

	// Vendas e compras
	for _, etapa := range []string{"orcamento", "venda"} {
		p := map[string]string{"canal_id": "canal padrão", "desconto_tipo": "valor", "condicao": "avista", "exibir_total": "sim", "parcelas": "geradas novamente"}
		g := com(ver("ver_"+etapa), []string{"tipo", "situacao_id", "campanha_roi_id", "cupom_codigo", "validade_ate", "numero"}, p)
		g.De = map[string]string{"data": "data_" + etapa, "situacao_id": "situacao.id"}
		// travarCampos (vendas): na situação que trava, o que vier nesses campos é ignorado e o omitido fica
		g.SeTravado = []string{"tipo", "itens", "transportadora_id", "frete", "endereco_entrega", "entrega_na_nfe", "desconto", "desconto_tipo", "condicao",
			"condicao_pagamento_id", "parcelas"}
		substitui("atualizar_"+etapa, "campos", g)
	}
	compra := com(ver("ver_compra"), []string{"numero", "cotacao_id"},
		map[string]string{"situacao_id": "situação padrão", "desconto_tipo": "valor", "forma_pagamento": "avista", "frete_soma": "sim", "parcelas": "geradas novamente"})
	compra.De = map[string]string{"situacao_id": "situacao.id"}
	substitui("atualizar_compra", "compra", compra)
	substitui("atualizar_cotacao", "cotacao", ver("ver_cotacao"))
	substitui("salvar_modelo_pedido", "", gravacao{ler: "listar_modelos_pedido", args: []string{"etapa"}, chave: "id"})
	substitui("atualizar_meta_venda", "", gravacao{ler: "listar_metas_venda", args: []string{"mes"}, chave: "id"})
	// ROB-147: nas salvar_situacao_*, o omitido é mantido pela própria ferramenta (manter.go) e não aparece como mudança
	substitui("salvar_situacao_pedido", "", com(gravacao{ler: "listar_situacoes_pedido", args: []string{"etapa"}, chave: "id"},
		[]string{"padrao", "permite_edicao", "exibir_listagem", "exibir_link", "lanca_estoque", "lanca_financeiro", "reserva_estoque", "cancela",
			"nota_produto", "nota_servico", "enviar_mensagem", "mensagem_id", "assinatura", "sugere_venda_id", "grupos_bloqueados"}, nil))
	substitui("salvar_canal_venda", "", lista("listar_canais_venda"))
	substitui("salvar_forma_pagamento", "", com(lista("listar_formas_pagamento"), nil, sim("ativo")))
	substitui("salvar_mensagem_venda", "", com(gravacao{ler: "listar_mensagens_venda", args: []string{"modelo"}, chave: "id"}, []string{"padrao"}, nil))
	substitui("salvar_motivo_perda", "", lista("listar_motivos_perda"))
	substitui("salvar_config_vendas", "config", com(config("obter_config_vendas"), []string{"retomar_ativo", "retomar_dias_sem_resposta", "retomar_antecedencia_dias"},
		map[string]string{"formato_a4": "pdf", "abaixo_custo": "nao"}))
	substitui("salvar_numeracao_vendas", "", config("obter_numeracao_vendas"))
	substitui("salvar_regra_frete", "", com(lista("listar_regras_frete"), nil, sim("ativo")))
	substitui("salvar_avisos_entregas", "", config("obter_avisos_entregas"))
	substitui("editar_veiculo_entrega", "", com(lista("listar_veiculos_entrega"), nil, sim("ativo")))
	substitui("editar_rota_visita", "", ver("ver_rota_visita"))

	// Estoque
	substitui("atualizar_lote", "", gravacao{ler: "listar_lotes", chave: "id"})
	substitui("salvar_motivo_perda_estoque", "", lista("listar_motivos_perda_estoque"))
	substitui("salvar_config_contagem_ciclica", "", com(config("ver_config_contagem_ciclica", "loja_id"), []string{"dia_semana", "loja_id"}, nil))
	substitui("salvar_situacao_compra", "", com(lista("listar_situacoes_compra"),
		[]string{"padrao", "exibir_listagem", "permite_edicao", "grupos_bloqueados"}, nil))
	substitui("salvar_centro_custo", "", com(lista("listar_centros_custo"), nil, sim("ativo")))
	substitui("salvar_modelo_email_compra", "", gravacao{ler: "listar_modelos_email_compra", chave: "modelo"})
	substitui("salvar_config_estoque", "config", com(config("obter_config_estoque"), []string{"transferencia_transito"}, map[string]string{"compra_ratear": "nao"}))
	substitui("salvar_numeracao_estoque", "", config("obter_numeracao_estoque"))

	// Financeiro
	lanc := com(ver("ver_lancamento", "id", "tipo"), []string{"situacao_id"}, map[string]string{"competencia": "hoje"})
	lanc.De = map[string]string{"valor": "valor_base"} // o «valor» do estado é o total (com juros e desconto)
	rateio := aprovacaomcp.Herdado{Com: "rateio", Vira: "o do rateio"}
	lanc.Herda = map[string]aprovacaomcp.Herdado{"plano_conta_id": rateio, "centro_custo_id": rateio}
	substitui("atualizar_lancamento", "campos", lanc)
	substitui("salvar_condicao_pagamento", "condicao", com(gravacao{ler: "ver_condicao_pagamento", args: []string{"condicao_id=id"}}, []string{"ativa"}, nil))
	fixa := com(ver("ver_conta_fixa"), nil,
		map[string]string{"competencia": "o vencimento de cada fatura", "intervalo": "1", "unidade": "mes", "repeticao": "sempre", "gerar_dias_antes": "5"})
	fixa.Herda = map[string]aprovacaomcp.Herdado{"plano_conta_id": rateio, "centro_custo_id": rateio}
	substitui("salvar_conta_fixa", "conta", fixa)
	substitui("salvar_conta_plano", "", com(lista("listar_plano_contas"), []string{"conta_mae_id"}, sim("ativo")))
	dre := com(lista("listar_categorias_dre"), nil, sim("ativo"))
	dre.De = map[string]string{"conta_ids": "contas"}
	substitui("salvar_categoria_dre", "", dre)
	substitui("salvar_conta_bancaria", "conta", com(ver("ver_conta_bancaria"), nil, map[string]string{"ativo": "sim", "modalidade": "pj", "integracao": "ofx",
		"regra_cpf_cnpj": "sim", "regra_exata": "sim", "regra_aproximada": "sim", "loja_ids": "todas as lojas"}))
	substitui("salvar_situacao_financeiro", "", com(lista("listar_situacoes_financeiro"),
		[]string{"quitado", "padrao", "permite_edicao", "exibir_listagem", "grupos_bloqueados"}, nil))
	substitui("salvar_forma_financeiro", "forma", com(lista("listar_formas_financeiro"), nil, map[string]string{"ativo": "sim",
		"disponivel_em": "pagar_receber", "confirmacao_automatica": "nunca", "max_parcelas": "12", "intervalo_dias": "30"}))
	substitui("salvar_tabela_rateio", "tabela", com(lista("listar_tabelas_rateio"), nil, sim("ativo")))
	substitui("salvar_modelo_email_financeiro", "", gravacao{ler: "listar_modelos_email_financeiro", chave: "modelo"})
	substitui("salvar_config_financeiro", "config", config("obter_config_financeiro"))
	substitui("salvar_numeracao_financeiro", "", config("obter_numeracao_financeiro"))
	substitui("salvar_config_boleto", "", com(config("ver_config_boleto", "forma_pagamento_id"), nil, map[string]string{"especie": "DM"}))
	substitui("salvar_regra_conciliacao", "", com(lista("listar_regras_conciliacao"), []string{"ativa"}, nil))
	substitui("definir_orcamento_despesas", "campos", gravacao{ler: "consultar_orcamento_despesas", args: []string{"ano", "loja_id"}, chave: "categoria_id",
		falta: map[string]string{"loja_id": "geral"}})

	// Fiscal
	// emissão omitida vira a hora da gravação; o que a atividade e o cadastro do tomador preenchem não se perde em branco
	nota := com(ver("ver_nota_servico"), []string{"loja_id", "numero"}, map[string]string{"descontar_impostos": "sim", "emissao": "agora",
		"natureza": "a da configuração", "competencia": "a data de emissão", "municipio_incidencia": "o da loja", "municipio_incidencia_nome": "o da loja"})
	nota.Herda = map[string]aprovacaomcp.Herdado{}
	for _, c := range []string{"aliquota_iss", "codigo_tributacao", "codigo_municipal", "nbs", "cnae", "atividade_descricao", "ibscbs_ind_op", "ibscbs_class_trib"} {
		nota.Herda[c] = aprovacaomcp.Herdado{Com: "atividade_id", Vira: "o da atividade"}
	}
	for _, c := range []string{"nome", "documento", "im", "email", "telefone", "cep", "logradouro", "numero", "complemento", "bairro", "cidade", "uf", "codigo_municipio"} {
		nota.Herda["tomador."+c] = aprovacaomcp.Herdado{Com: "tomador.pessoa_id", Vira: "o do cadastro do cliente"}
	}
	substitui("atualizar_nota_servico", "nota", nota)
	substitui("atualizar_atividade_servico", "", com(ver("ver_atividade_servico"), nil, sim("ativa")))
	substitui("atualizar_intermediador", "", ver("ver_intermediador"))
	substitui("atualizar_regra_ncm", "", ver("ver_regra_ncm"))
	substitui("salvar_modelo_email_fiscal", "", gravacao{ler: "listar_modelos_email_fiscal", chave: "modelo"})
	substitui("salvar_tributacao", "grupo", ver("ver_tributacao"))
	substitui("salvar_natureza", "natureza", com(ver("ver_natureza"), []string{"padroes_por_loja"}, nil))
	substitui("salvar_config_emissao_servicos", "config", com(config("obter_config_emissao_servicos", "loja_id"), []string{"ibscbs_modo"}, nil))

	// Sistema e marketing
	substitui("atualizar_loja", "campos", com(gravacao{ler: "listar_lojas_gestao", chave: "id"}, []string{"cnpj", "ativo"}, nil))
	substitui("atualizar_concorrente", "", com(gravacao{ler: "listar_concorrentes", chave: "id"}, []string{"ativo"}, nil))
	substitui("atualizar_promocao_email", "", com(ver("ver_promocao_email"), nil, map[string]string{"loja_id": "loja atual"}))
	substitui("salvar_campanha_marketing", "", ver("ver_campanha_marketing"))
	substitui("salvar_jornada_email", "", ver("ver_jornada_email")) // CRM-G13
	substitui("salvar_resposta_rapida_canal", "", lista("listar_respostas_rapidas_canais"))
	parcial("salvar_regras_anuncio_canal", "", gravacao{ler: "ver_anuncio_canal", args: []string{"anuncio_id"}})
	substitui("salvar_relatorio_personalizado", "", ver("obter_relatorio_personalizado"))
}

// campos são os campos que a ferramenta aceita, do esquema de entrada (dentro do envelope).
func campos(s *jsonschema.Schema) []aprovacaomcp.CampoAceito {
	nomes := make([]string, 0, len(s.Properties))
	for n := range s.Properties {
		nomes = append(nomes, n)
	}
	slices.Sort(nomes)
	out := make([]aprovacaomcp.CampoAceito, 0, len(nomes))
	for _, n := range nomes {
		out = append(out, aprovacaomcp.CampoAceito{Nome: n, Filhos: campos(s.Properties[n])})
	}
	return out
}

// camposDoRegistro: os campos do envelope; sem envelope, os do topo (menos a justificativa do pedido).
func camposDoRegistro(entrada *jsonschema.Schema, envelope string) []aprovacaomcp.CampoAceito {
	if envelope != "" {
		if entrada = entrada.Properties[envelope]; entrada == nil {
			return nil
		}
	}
	return slices.DeleteFunc(campos(entrada), func(c aprovacaomcp.CampoAceito) bool { return c.Nome == campoJustificativa })
}

// Antes lê o registro que o pedido altera (ver_x ou a lista do mesmo assunto, com as permissões de quem revisa).
func (b *builder) Antes(ctx context.Context, nome string, args json.RawMessage) (json.RawMessage, *aprovacaomcp.Gravacao) {
	g, ok := gravacoes[nome]
	if !ok || g.ler == "" {
		return nil, nil
	}
	esc := b.escritas[nome]
	g.Campos = camposDoRegistro(esc.entrada, g.Envelope)
	var pedido map[string]any
	if json.Unmarshal(args, &pedido) != nil {
		return nil, nil
	}
	// a chave e os argumentos da leitura podem vir dentro do envelope
	if m, ok := pedido[g.Envelope].(map[string]any); ok {
		for k, v := range m {
			if _, ja := pedido[k]; !ja {
				pedido[k] = v
			}
		}
	}
	alvo, exigeID := map[string]any{}, false
	for _, a := range g.args {
		destino, origem, tem := strings.Cut(a, "=")
		if !tem {
			origem = destino
		}
		exigeID = exigeID || origem == "id"
		if v, ok := pedido[origem]; ok && v != "" {
			alvo[destino] = v
		} else if v, ok := g.falta[destino]; ok {
			alvo[destino] = v
		}
	}
	// sem o id do registro o pedido cria (salvar_x): não há «antes»
	chavePedido := g.chave
	if g.de != "" {
		chavePedido = g.de
	}
	var procura any
	if g.chave != "" {
		if procura = pedido[chavePedido]; procura == nil || procura == "" {
			return nil, nil
		}
	} else if exigeID && (pedido["id"] == nil || pedido["id"] == "") {
		return nil, nil
	}
	for _, d := range b.defs {
		if d.Tool.Name != g.ler || !d.ReadOnly {
			continue
		}
		// a lista paginada é percorrida até achar o registro
		for pagina := 1; pagina <= maxPaginasDoAntes; pagina++ {
			if pagina > 1 {
				alvo["pagina"] = pagina
			}
			in, _ := json.Marshal(alvo)
			r, err := d.Run(ctx, in)
			if err != nil {
				return nil, nil
			}
			raw, _ := json.Marshal(r)
			if g.chave == "" {
				return raw, &g.Gravacao
			}
			var v any
			if json.Unmarshal(raw, &v) != nil {
				return nil, nil
			}
			resposta, _ := v.(map[string]any)
			if g.em != "" {
				v = resposta[g.em]
			}
			if m := acha(v, g.chave, procura); m != nil {
				raw, _ = json.Marshal(m)
				return raw, &g.Gravacao
			}
			total, _ := resposta["total"].(float64)
			porPagina, _ := resposta["per_page"].(float64)
			if porPagina <= 0 || float64(pagina)*porPagina >= total {
				break
			}
		}
		return nil, nil
	}
	return nil, nil
}

// maxPaginasDoAntes segura a busca do registro numa lista muito grande (quem aprova espera a resposta).
const maxPaginasDoAntes = 40

// acha procura, em qualquer nível da resposta, o objeto cuja chave tem o valor pedido.
func acha(v any, chave string, valor any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		if x[chave] == valor {
			return x
		}
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if m := acha(x[k], chave, valor); m != nil {
				return m
			}
		}
	case []any:
		for _, e := range x {
			if m := acha(e, chave, valor); m != nil {
				return m
			}
		}
	}
	return nil
}
