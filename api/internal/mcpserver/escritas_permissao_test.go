package mcpserver

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/platform/perms"
)

// faltasDaPermissaoDoPedido é a regra do teste (QUAL-52), separada para o teste da regra poder plantar casos: as faltas, uma por linha.
// Cada permissão do pedido tem de (1) existir no perms.Catalogo, em toda alternativa, e (2) caber nos escopos do agente: em cada grupo de «&»
// ao menos uma alternativa de «|» no mcp:write ou no mcp:read (é o que a chave consegue ter; uma alternativa fora deles só vale para quem tem a
// permissão por outro caminho), e ao menos um grupo no mcp:write (SEG-51: o «ver» que o service também exige entra, mas pedido só de leitura não é escrita).
// A leitura do «&» é a de produção (gruposDoPedido); a do «|» é a de perms.Require.
func faltasDaPermissaoDoPedido(ferramenta, expr string, catalogo, escopoEscrita, escopoLeitura map[string]bool) []string {
	var faltas []string
	algumDeEscrita := false
	for _, grupo := range gruposDoPedido(expr) {
		noEscopo := false
		for _, alt := range strings.Split(grupo, "|") {
			if !catalogo[alt] {
				faltas = append(faltas, ferramenta+": a permissão «"+alt+"» (em «"+expr+"») não existe em perms.Catalogo (erro de digitação ou renomeada?): sem ela toda chave passa direto, sem pedido")
			}
			noEscopo = noEscopo || escopoEscrita[alt] || escopoLeitura[alt]
			algumDeEscrita = algumDeEscrita || escopoEscrita[alt]
		}
		if !noEscopo {
			faltas = append(faltas, ferramenta+": nenhuma alternativa de «"+grupo+"» (em «"+expr+"») está no escopo mcp:write nem no mcp:read: a chave nunca teria a permissão e a ferramenta seria impossível de executar")
		}
	}
	if !algumDeEscrita {
		faltas = append(faltas, ferramenta+": nenhum grupo de «"+expr+"» está no escopo mcp:write: a permissão do pedido de uma escrita tem de ter ao menos um")
	}
	return faltas
}

// escoposDoAgente devolve o que uma chave de agente consegue ter: os conjuntos do mcp:write e do mcp:read.
func escoposDoAgente() (escrita, leitura map[string]bool) {
	escrita, leitura = map[string]bool{}, map[string]bool{}
	for _, p := range perms.Escopos["mcp:write"] {
		escrita[p] = true
	}
	for _, p := range perms.Escopos["mcp:read"] {
		leitura[p] = true
	}
	return escrita, leitura
}

// QUAL-52: a permissão do pedido de toda escrita existe no catálogo e cabe nos escopos do agente. O teste da MCP-48/MCP-52 confere o valor esperado de
// cada ferramenta (escrito à mão); este confere que o valor existe e que a chave com mcp:write pode tê-lo. O escopo é lido em tempo de teste,
// depois dos init() de platform/perms/escopos_*.go que o completam. Quem autentica por OAuth usa o mesmo perms.Escopos (iam.permissoesDoEscopo).
func TestPermissaoDoPedidoExisteNoCatalogoENoEscopo(t *testing.T) {
	catalogo := map[string]bool{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			catalogo[p.Chave] = true
		}
	}
	escopo, leitura := escoposDoAgente()
	if len(catalogo) == 0 || len(escopo) == 0 || len(leitura) == 0 {
		t.Fatalf("catálogo (%d), escopo mcp:write (%d) ou mcp:read (%d) vazio: os init() de platform/perms não rodaram?", len(catalogo), len(escopo), len(leitura))
	}
	nomes := make([]string, 0, len(catalogoEscritas))
	for nome := range catalogoEscritas {
		nomes = append(nomes, nome)
	}
	sort.Strings(nomes)
	conferidas := 0
	for _, nome := range nomes {
		expr := catalogoEscritas[nome].PermissaoDoPedido
		if expr == "" {
			continue
		}
		conferidas++
		for _, f := range faltasDaPermissaoDoPedido(nome, expr, catalogo, escopo, leitura) {
			t.Error(f)
		}
	}
	if conferidas < 30 {
		t.Fatalf("esperava ao menos 30 escritas com PermissaoDoPedido, achei %d", conferidas)
	}
}

// A regra do teste acima, com casos plantados: erro de digitação, permissão fora dos dois escopos e pedido só de leitura reprovam; «a|b» e «a&b» válidos passam.
func TestFaltasDaPermissaoDoPedido(t *testing.T) {
	catalogo := map[string]bool{"financeiro.baixar": true, "financeiro.pagar.criar": true, "financeiro.receber.editar": true, "config.lojas": true, "so.leitura": true, "fora.dos.escopos": true}
	escopo := map[string]bool{"financeiro.baixar": true, "financeiro.pagar.criar": true, "config.lojas": true}
	leitura := map[string]bool{"so.leitura": true}
	for _, c := range []struct {
		nome   string
		expr   string
		faltas int
		trecho string
	}{
		{"simples válida", "financeiro.baixar", 0, ""},
		{"erro de digitação", "financeiro.baxar", 3, "não existe em perms.Catalogo"}, // some do catálogo e, por tabela, dos dois escopos
		{"só de leitura", "so.leitura", 1, "ao menos um"},
		{"fora dos dois escopos", "fora.dos.escopos", 2, "nem no mcp:read"},
		{"alternativa fora do escopo basta se a outra cabe", "financeiro.receber.editar|financeiro.pagar.criar", 0, ""},
		{"alternativa com erro de digitação mesmo com a outra boa", "financeiro.baxar|financeiro.pagar.criar", 1, "financeiro.baxar"},
		{"todas as alternativas fora dos escopos de escrita", "financeiro.receber.editar|so.leitura", 1, "ao menos um"},
		{"todas de, válidas", "financeiro.pagar.criar&financeiro.baixar&config.lojas", 0, ""},
		{"todas de, com o ver do mcp:read", "financeiro.baixar&so.leitura", 0, ""},
		{"todas de, só o segundo grupo de escrita", "so.leitura&financeiro.baixar", 0, ""},
		{"todas de, nenhum grupo de escrita", "so.leitura&so.leitura", 1, "ao menos um"},
		{"todas de, uma fora dos dois escopos", "financeiro.pagar.criar&fora.dos.escopos", 1, "«fora.dos.escopos»"},
		{"todas de, uma com erro de digitação", "financeiro.pagar.criar&financeiro.baxar", 2, "financeiro.baxar"},
	} {
		t.Run(c.nome, func(t *testing.T) {
			f := faltasDaPermissaoDoPedido("ferramenta_x", c.expr, catalogo, escopo, leitura)
			if len(f) != c.faltas {
				t.Fatalf("faltas = %d (%v), esperava %d", len(f), f, c.faltas)
			}
			if c.trecho != "" && !strings.Contains(strings.Join(f, "\n"), c.trecho) {
				t.Errorf("as faltas %v não citam %q", f, c.trecho)
			}
			for _, x := range f {
				if !strings.HasPrefix(x, "ferramenta_x:") {
					t.Errorf("a falta não diz a ferramenta: %s", x)
				}
			}
		})
	}
}

// QUAL-57: toda escrita, de qualquer risco, declara a permissão do pedido ou está numa das listas abaixo (é a guarda do SEG-53, que só olhava o
// risco alto). O grupo diz o motivo e, quando dá para conferir, a permissão que o service pede: o teste cobra que o motivo continue verdadeiro.
type tipoDeExcecao int

const (
	excecaoAFazer         tipoDeExcecao = iota // falta declarar a permissão do service
	excecaoForaDoEscopo                        // o service pede uma permissão que nenhuma chave de agente tem
	excecaoSoLeitura                           // o service só confere permissão do mcp:read
	excecaoPortalContador                      // ferramenta do portal do contador: a chave de agente é recusada
	excecaoSemConferencia                      // o service não confere permissão do catálogo
)

type grupoDeExcecao struct {
	tipo      tipoDeExcecao
	motivo    string
	permissao string   // a que o service confere, nos grupos «fora do escopo» e «só leitura»
	nomes     []string // em ordem alfabética
}

// tetoSemPermissaoDoPedido é o total de nomes das listas. Só diminui: quem declara a permissão tira o nome e baixa o número. Escrita nova não entra
// em «a fazer»: declare com exigePermissaoParaPedir. Se ela não puder declarar (outro grupo), o número sobe à mão e a revisão confere o motivo.
const tetoSemPermissaoDoPedido = 230 // CON-07: +2 ferramentas do portal do contador (excecaoPortalContador)

var excecoesDaPermissaoDoPedido = []grupoDeExcecao{
	{tipo: excecaoForaDoEscopo, motivo: "fora do escopo: fechar e desfazer o fechamento de comissões não cabem em chave de agente", permissao: "vendas.comissoes.fechar",
		nomes: []string{"desfazer_fechamento_comissoes", "fechar_comissoes"}},
	{tipo: excecaoForaDoEscopo, motivo: "fora do escopo: regras de venda do funcionário mudam o que ele pode fazer", permissao: "cadastros.funcionarios.editar",
		nomes: []string{"definir_regras_venda_funcionario"}},
	{tipo: excecaoForaDoEscopo, motivo: "fora do escopo: webhook manda os dados da empresa para fora", permissao: "config.webhooks",
		nomes: []string{"criar_webhook", "desligar_webhook"}},
	{tipo: excecaoPortalContador, motivo: "fora do escopo: ferramentas do portal do contador; a chave de agente é recusada e não abre pedido",
		nomes: []string{
			"contador_criar_pendencia", "contador_fechar_periodo", "contador_gerar_efd_contribuicoes", "contador_gerar_exportacao", "contador_gerar_exportacao_layout", "contador_gerar_pacote", "contador_gerar_sped",
			"contador_marcar_sped_validado", "contador_resolver_pendencia", "contador_responder_pendencia", "contador_salvar_config_exportacao", "contador_salvar_depara",
		}},
	{tipo: excecaoSoLeitura, motivo: "só leitura no service: anotar pede só ver o lado do lançamento", permissao: "financeiro.pagar.ver|financeiro.receber.ver",
		nomes: []string{"anotar_lancamento"}},
	{tipo: excecaoSoLeitura, motivo: "só leitura no service: anotar pede só ver a etapa do pedido", permissao: "vendas.orcamentos.ver|vendas.vendas.ver",
		nomes: []string{"anotar_pedido"}},
	{tipo: excecaoSoLeitura, motivo: "só leitura no service: a pré-checagem não grava documento", permissao: "fiscal.notas.ver",
		nomes: []string{"checar_homologacao"}},
	{tipo: excecaoSoLeitura, motivo: "só leitura no service: marcar como lida pede só ver as perguntas", permissao: "canais.perguntas.ver",
		nomes: []string{"marcar_conversa_canal_lida"}},
	{tipo: excecaoSoLeitura, motivo: "só leitura no service: responder o próprio convite pede só ver a agenda", permissao: "agenda.ver",
		nomes: []string{"responder_convite_agenda"}},
	{tipo: excecaoSemConferencia, motivo: "sem permissão fixa no service: sugestão ao produto e preferência da própria pessoa (confere a de cada aviso citado)",
		nomes: []string{"registrar_sugestao_integracao", "salvar_preferencias_notificacao"}},
	{tipo: excecaoAFazer, motivo: "a fazer: o service confere permissão que o pedido ainda não declara",
		nomes: []string{
			"abrir_contagem", "aceitar_contagem_ciclica", "adiar_item_agenda", "agendar_retorno",
			"ajustar_lancamentos_em_massa", "alterar_item_agenda", "alterar_situacao_pedido", "anotar_lista_espera", "atribuir_item_agenda", "atualizar_cliente", "atualizar_compra",
			"atualizar_concorrente", "atualizar_cotacao", "atualizar_fornecedor", "atualizar_lote", "atualizar_orcamento", "atualizar_produto", "atualizar_promocao_email",
			"atualizar_repasses_canais", "atualizar_servico", "atualizar_situacao_prospeccao", "atualizar_transportadora", "atualizar_venda", "bloquear_emails_promocoes",
			"cadastrar_produto_da_nfe", "cancelar_contagem", "cancelar_entrega", "cancelar_lista_espera", "cancelar_lote_notas", "cancelar_migracao_gestaoclick_api",
			"cancelar_promocao_email", "cancelar_rota_visita", "cancelar_transferencia", "concluir_item_agenda", "conferir_vinculo_pagamento_nota", "consultar_cobranca_bb",
			"consultar_cobranca_bradesco", "consultar_cobranca_c6", "consultar_cobranca_inter", "consultar_cobranca_itau", "consultar_cobranca_sicoob", "consultar_cobranca_sicredi",
			"consultar_compras_sefaz", "consultar_nfe", "consultar_nfse", "converter_prospeccao_em_cliente", "criar_cargas", "criar_cliente", "criar_compromisso",
			"criar_concorrente", "criar_cotacao", "criar_entrega", "criar_fornecedor", "criar_intermediador", "criar_regra_ncm", "criar_lancamento", "criar_lembrete", "criar_nota_servico",
			"criar_orcamento", "criar_produto", "criar_rascunho_promocao", "criar_revisao_orcamento", "criar_servico", "criar_tarefa", "criar_transacao_pagamento",
			"criar_transportadora", "criar_veiculo_entrega", "criar_venda", "definir_orcamento_despesas", "definir_preco_fornecedor_item", "definir_situacao_venda_cliente",
			"depositar_cheque", "descartar_envio_concorrente", "duplicar_lancamento", "duplicar_promocao_email", "editar_rota_visita", "editar_veiculo_entrega",
			"emitir_nfse_de_recebimento", "excluir_alternativo_item", "excluir_canal_venda", "excluir_categoria_dre", "excluir_centro_custo", "excluir_conta_bancaria",
			"excluir_conta_plano", "excluir_cotacoes", "excluir_cupom", "excluir_embalagem_produto", "excluir_etiqueta_cliente", "excluir_forma_financeiro", "excluir_grades",
			"excluir_item_agenda", "excluir_mensagem_venda", "excluir_modelo_etiqueta", "excluir_modelo_pedido", "excluir_motivo_perda", "excluir_motivo_perda_estoque",
			"excluir_promocao", "excluir_promocao_email", "excluir_regra_frete", "excluir_regra_preco", "excluir_relatorio_personalizado", "excluir_situacao_compra",
			"excluir_situacao_financeiro", "excluir_tabela_rateio", "excluir_tipo_contato", "excluir_tipo_endereco", "excluir_unidade", "fazer_ajuste_estoque",
			"gerar_compras_da_cotacao", "gerar_compras_reposicao", "gerar_etiquetas_canais", "gerar_nfe_devolucao", "gerar_pacote_contador", "gerar_venda", "importar_extrato_bb",
			"importar_extrato_bradesco", "importar_extrato_c6", "importar_extrato_inter", "importar_extrato_itau", "importar_extrato_sicoob", "importar_extrato_sicredi",
			"importar_pedidos_canais", "importar_xml_nfse", "julgar_visita_contestada", "lancar_compra", "liberar_bloqueio_promocoes", "ligar_produto_concorrente",
			"manifestar_nota_compra", "marcar_avisado_lista_espera", "marcar_etiquetas_impressas_canais", "marcar_tags_item", "montar_rota_visita", "ordenar_categorias_dre",
			"ordenar_fotos_item", "ordenar_situacoes_compra", "ordenar_situacoes_financeiro", "ordenar_situacoes_pedido", "otimizar_rota_entrega", "pausar_promocao_email",
			"pedir_recontagem", "reabrir_item_agenda", "receber_transferencia", "receber_xml_nota_compra", "recompra_venda", "registrar_consentimento_email",
			"registrar_contato_cobranca", "registrar_devolucao", "registrar_devolucao_compra", "registrar_leitura_contagem", "registrar_perda_estoque",
			"registrar_precos_concorrente", "registrar_previsao_compra", "registrar_recebimento_compra", "registrar_visita", "remover_veiculo_entrega", "reordenar_entrega",
			"salvar_alternativo_item", "salvar_avisos_email", "salvar_avisos_entregas", "salvar_campanha_marketing", "salvar_campo_extra", "salvar_canal_venda",
			"salvar_categoria_dre", "salvar_centro_custo", "salvar_condicao_pagamento", "salvar_config_contagem_ciclica", "salvar_config_estoque", "salvar_config_financeiro",
			"salvar_config_vendas", "salvar_conta_plano", "salvar_cupom", "salvar_embalagem_produto", "salvar_etiqueta_cliente", "salvar_forma_pagamento", "salvar_grade",
			"salvar_grupo_produtos", "salvar_mapa_migracao_gestaoclick", "salvar_mensagem_venda", "salvar_modelo_email_compra", "salvar_modelo_email_financeiro", "salvar_modelo_email_fiscal",
			"salvar_modelo_etiqueta", "salvar_modelo_pedido", "salvar_motivo_perda", "salvar_motivo_perda_estoque", "salvar_numeracao_estoque", "salvar_numeracao_financeiro",
			"salvar_numeracao_vendas", "salvar_promocao", "salvar_publico_promocao", "salvar_regra_frete", "salvar_regra_preco", "salvar_relatorio_personalizado",
			"salvar_separacao_entrega", "salvar_situacao_compra", "salvar_tabela_preco", "salvar_tabela_rateio", "salvar_tag_item", "salvar_tipo_contato", "salvar_tipo_endereco",
			"salvar_unidade", "servico_uso_consumo", "sincronizar_anuncio_canal", "testar_conexao_migracao_gestaoclick", "transferir_estoque", "trocar_situacao_compra",
			"vincular_anuncio_canal", "vincular_etiquetas_cliente",
		}},
}

// faltasDasExcecoesDaPermissao é a regra do QUAL-57, separada para o teste da regra poder plantar casos. «catalogo» são as escritas do catálogo e
// «ferramentas», os nomes das ferramentas que gravam e existem no servidor.
func faltasDasExcecoesDaPermissao(catalogo map[string]aprovacaomcp.Escrita, ferramentas map[string]bool, grupos []grupoDeExcecao, teto int, escopoEscrita, escopoLeitura map[string]bool) []string {
	var faltas []string
	falta := func(f string, a ...any) { faltas = append(faltas, fmt.Sprintf(f, a...)) }
	listada := map[string]bool{}
	for _, g := range grupos {
		if g.motivo == "" || len(g.nomes) == 0 {
			falta("grupo de exceção sem motivo ou sem nomes (%q, %v)", g.motivo, g.nomes)
		}
		if !sort.StringsAreSorted(g.nomes) {
			falta("a lista de «%s» está fora de ordem", g.motivo)
		}
		alternativas := strings.Split(g.permissao, "|")
		switch g.tipo {
		case excecaoForaDoEscopo:
			for _, p := range alternativas {
				if p == "" || escopoEscrita[p] || escopoLeitura[p] {
					falta("«%s»: a permissão «%s» falta no grupo ou está num escopo do agente: declare a permissão do pedido", g.motivo, p)
				}
			}
		case excecaoSoLeitura:
			for _, p := range alternativas {
				if escopoEscrita[p] || !escopoLeitura[p] {
					falta("«%s»: a permissão «%s» não é só do mcp:read: declare a permissão do pedido ou mude de grupo", g.motivo, p)
				}
			}
		}
		for _, nome := range g.nomes {
			if g.tipo == excecaoPortalContador && !strings.HasPrefix(nome, "contador_") {
				falta("%s não é do portal do contador: mude de grupo", nome)
			}
			if listada[nome] {
				falta("%s está duas vezes nas listas de exceção", nome)
			}
			listada[nome] = true
			e := catalogo[nome]
			switch {
			case !ferramentas[nome]:
				falta("%s está nas listas de exceção e não existe mais como ferramenta que grava: tire da lista", nome)
			case e.PermissaoDoPedido != "":
				falta("%s tem PermissaoDoPedido: tire da lista e baixe o teto", nome)
			// risco alto ou aprovação obrigatória só fica sem permissão se a chave de agente não tiver como tê-la (como no SEG-53)
			case g.tipo != excecaoForaDoEscopo && g.tipo != excecaoPortalContador && (e.ExigeAprovacao || e.Risco == aprovacaomcp.RiscoAlto):
				falta("%s exige aprovação ou é de risco alto: só cabe nos grupos «fora do escopo», declare a permissão do service", nome)
			}
		}
	}
	for nome, e := range catalogo {
		if e.PermissaoDoPedido == "" && !listada[nome] {
			falta("%s grava e não tem PermissaoDoPedido: declare com exigePermissaoParaPedir (a do perms.Require do service)", nome)
		}
	}
	switch {
	case len(listada) > teto:
		falta("as listas de exceção têm %d nomes e o teto é %d: elas só diminuem", len(listada), teto)
	case len(listada) < teto:
		falta("as listas de exceção têm %d nomes e o teto é %d: baixe o teto para %d", len(listada), teto, len(listada))
	}
	sort.Strings(faltas)
	return faltas
}

func TestEscritasTemPermissaoDoPedido(t *testing.T) {
	escopo, leitura := escoposDoAgente()
	_, defs := Build(depsComTudo())
	ferramentas := map[string]bool{}
	for _, d := range defs {
		if !d.ReadOnly && !isentasDeAprovacao[d.Tool.Name] {
			ferramentas[d.Tool.Name] = true
		}
	}
	for _, f := range faltasDasExcecoesDaPermissao(catalogoEscritas, ferramentas, excecoesDaPermissaoDoPedido, tetoSemPermissaoDoPedido, escopo, leitura) {
		t.Error(f)
	}
	// O risco que sobe pelo argumento (o «excluir» em massa) não aparece no catálogo: ferramenta desse tipo declara a permissão.
	for nome := range riscoPorArgs {
		if catalogoEscritas[nome].PermissaoDoPedido == "" {
			t.Errorf("%s tem risco por argumento e não tem PermissaoDoPedido: declare com exigePermissaoParaPedir ou permissaoPorArgs", nome)
		}
	}
	for nome := range catalogoEscritas { // contador_* é do portal: chave de agente não abre pedido que ninguém executaria (SEG-53)
		if strings.HasPrefix(nome, "contador_") && !chegaDireto(nome, "cadastros.auxiliares.criar") {
			t.Errorf("%s: a chave de agente deve passar direto (a ferramenta recusa), sem abrir pedido", nome)
		}
	}
}

// A regra do QUAL-57 com casos plantados: cada um parte de um estado válido e estraga uma coisa só.
func TestFaltasDasExcecoesDaPermissao(t *testing.T) {
	escopo := map[string]bool{"w": true}
	leitura := map[string]bool{"r": true}
	for _, c := range []struct {
		nome    string
		estraga func(catalogo map[string]aprovacaomcp.Escrita, ferramentas map[string]bool, grupos []grupoDeExcecao)
		teto    int
		trecho  string // vazio = sem faltas
	}{
		{"estado válido", nil, 4, ""},
		{"escrita nova sem permissão", func(cat map[string]aprovacaomcp.Escrita, f map[string]bool, _ []grupoDeExcecao) {
			cat["nova"], f["nova"] = aprovacaomcp.Escrita{Risco: aprovacaomcp.RiscoBaixo}, true
		}, 4, "nova grava e não tem PermissaoDoPedido"},
		{"listada que já declara", func(cat map[string]aprovacaomcp.Escrita, _ map[string]bool, _ []grupoDeExcecao) {
			cat["a"] = aprovacaomcp.Escrita{PermissaoDoPedido: "w"}
		}, 4, "a tem PermissaoDoPedido"},
		{"listada que não existe", func(_ map[string]aprovacaomcp.Escrita, f map[string]bool, _ []grupoDeExcecao) {
			delete(f, "a")
		}, 4, "a está nas listas de exceção e não existe mais"},
		{"a fazer de risco alto", func(cat map[string]aprovacaomcp.Escrita, _ map[string]bool, _ []grupoDeExcecao) {
			cat["a"] = aprovacaomcp.Escrita{Risco: aprovacaomcp.RiscoAlto}
		}, 4, "só cabe nos grupos «fora do escopo»"},
		{"a fazer que exige aprovação", func(cat map[string]aprovacaomcp.Escrita, _ map[string]bool, _ []grupoDeExcecao) {
			cat["a"] = aprovacaomcp.Escrita{ExigeAprovacao: true}
		}, 4, "só cabe nos grupos «fora do escopo»"},
		{"só leitura de risco alto", func(cat map[string]aprovacaomcp.Escrita, _ map[string]bool, _ []grupoDeExcecao) {
			cat["d"] = aprovacaomcp.Escrita{Risco: aprovacaomcp.RiscoAlto}
		}, 4, "d exige aprovação ou é de risco alto"},
		{"sem conferência que exige aprovação", func(cat map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[2].tipo, cat["d"] = excecaoSemConferencia, aprovacaomcp.Escrita{ExigeAprovacao: true}
		}, 4, "d exige aprovação ou é de risco alto"},
		{"fora do portal no grupo do portal", func(_ map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[2].tipo = excecaoPortalContador
		}, 4, "d não é do portal do contador"},
		{"permissão entrou no escopo", func(_ map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[1].permissao = "w"
		}, 4, "está num escopo do agente"},
		{"só leitura que grava", func(_ map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[2].permissao = "r|w"
		}, 4, "não é só do mcp:read"},
		{"lista fora de ordem", func(_ map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[0].nomes[0], g[0].nomes[1] = g[0].nomes[1], g[0].nomes[0]
		}, 4, "fora de ordem"},
		{"nome repetido", func(_ map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[2].nomes = []string{"a"}
		}, 4, "a está duas vezes"},
		{"grupo sem motivo", func(_ map[string]aprovacaomcp.Escrita, _ map[string]bool, g []grupoDeExcecao) {
			g[0].motivo = ""
		}, 4, "sem motivo ou sem nomes"},
		{"lista cresceu", nil, 3, "elas só diminuem"},
		{"teto frouxo", nil, 5, "baixe o teto para 4"},
	} {
		t.Run(c.nome, func(t *testing.T) {
			catalogo := map[string]aprovacaomcp.Escrita{"a": {}, "b": {}, "c": {Risco: aprovacaomcp.RiscoAlto}, "d": {}, "ok": {PermissaoDoPedido: "w"}}
			ferramentas := map[string]bool{"a": true, "b": true, "c": true, "d": true, "ok": true}
			grupos := []grupoDeExcecao{
				{tipo: excecaoAFazer, motivo: "a fazer", nomes: []string{"a", "b"}},
				{tipo: excecaoForaDoEscopo, motivo: "fora", permissao: "x", nomes: []string{"c"}},
				{tipo: excecaoSoLeitura, motivo: "leitura", permissao: "r", nomes: []string{"d"}},
			}
			if c.estraga != nil {
				c.estraga(catalogo, ferramentas, grupos)
			}
			f := faltasDasExcecoesDaPermissao(catalogo, ferramentas, grupos, c.teto, escopo, leitura)
			switch {
			case c.trecho == "" && len(f) != 0:
				t.Errorf("esperava sem faltas, veio %v", f)
			case c.trecho != "" && !strings.Contains(strings.Join(f, "\n"), c.trecho):
				t.Errorf("as faltas %v não citam %q", f, c.trecho)
			}
		})
	}
}
