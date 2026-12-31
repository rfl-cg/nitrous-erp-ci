package mcpparidade

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// operacao é uma operação do OpenAPI, como a paridade MCP e a guarda de documentação (documentacao_test.go) a leem.
// Tag é a primeira etiqueta, ou semTag; Etiquetada diz se a operação declarou alguma; Protegida, se declarou security.
type operacao struct {
	Metodo, Caminho, ID, Tag, Resumo string
	Etiquetada, Protegida            bool
}

func operacoes(t testing.TB, api *huma.OpenAPI) []operacao {
	t.Helper()
	var ops []operacao
	for caminho, it := range api.Paths {
		for metodo, op := range map[string]*huma.Operation{"GET": it.Get, "POST": it.Post, "PUT": it.Put, "PATCH": it.Patch, "DELETE": it.Delete} {
			if op == nil {
				continue
			}
			tag := semTag
			if len(op.Tags) > 0 {
				tag = op.Tags[0]
			}
			ops = append(ops, operacao{Metodo: metodo, Caminho: caminho, ID: op.OperationID, Tag: tag, Resumo: op.Summary,
				Etiquetada: len(op.Tags) > 0, Protegida: len(op.Security) > 0})
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].Caminho != ops[j].Caminho {
			return ops[i].Caminho < ops[j].Caminho
		}
		return ops[i].Metodo < ops[j].Metodo
	})
	return ops
}

// Regra 1 («API e MCP desde o início»): todo serviço exposto por HTTP (tag do OpenAPI) tem ferramentas MCP, ou está na lista de
// exceções aceitas (com motivo), ou numa lacuna que já tem linha no BACKLOG. Ferramenta nova também precisa de domínio.
// Para gerar o relatório de docs/mcp-paridade.md: MCP_PARIDADE_RELATORIO=docs/mcp-paridade.tabela.md go test ./internal/mcpparidade -run Cobertura.
func TestCoberturaAPIxMCP(t *testing.T) {
	a, tools := montar(t)
	ops := operacoes(t, a.API.OpenAPI())

	donoDaTag := map[string]int{}
	for i, d := range dominios {
		if d.Nome == "" || (d.Tools == "") == (d.Aceito == "" && d.Lacuna == "") {
			t.Errorf("domínio %q: informe Tools (tem ferramentas) ou então Aceito/Lacuna (não tem)", d.Nome)
		}
		if d.Aceito != "" && d.Lacuna != "" {
			t.Errorf("domínio %q: Aceito e Lacuna juntos", d.Nome)
		}
		for _, tag := range d.Tags {
			if j, dup := donoDaTag[tag]; dup {
				t.Errorf("a tag %q está em dois domínios: %q e %q", tag, dominios[j].Nome, d.Nome)
			}
			donoDaTag[tag] = i
		}
	}

	tagsAPI := map[string]bool{}
	opsPorDominio := make([][]operacao, len(dominios))
	for _, o := range ops {
		tagsAPI[o.Tag] = true
		i, ok := donoDaTag[o.Tag]
		if !ok {
			continue
		}
		opsPorDominio[i] = append(opsPorDominio[i], o)
	}
	for tag := range tagsAPI {
		if _, ok := donoDaTag[tag]; !ok {
			t.Errorf("a tag %q do OpenAPI não está em nenhum domínio de dominios_test.go: dê ferramentas MCP, aceite a exceção com motivo ou registre a lacuna no BACKLOG", tag)
		}
	}
	for tag := range donoDaTag {
		if !tagsAPI[tag] {
			t.Errorf("a tag %q de dominios_test.go não existe mais no OpenAPI: remova", tag)
		}
	}

	res := make([]*regexp.Regexp, len(dominios))
	for i, d := range dominios {
		if d.Tools != "" {
			res[i] = regexp.MustCompile(d.Tools)
		}
	}
	ferrPorDominio := make([][]string, len(dominios))
	for _, tl := range tools {
		var donos []string
		for i, re := range res {
			if re != nil && re.MatchString(tl.Name) && (donoDaFerramenta[tl.Name] == "" || donoDaFerramenta[tl.Name] == dominios[i].Nome) {
				donos = append(donos, dominios[i].Nome)
				ferrPorDominio[i] = append(ferrPorDominio[i], tl.Name)
			}
		}
		switch len(donos) {
		case 0:
			t.Errorf("a ferramenta %s não pertence a nenhum domínio de dominios_test.go", tl.Name)
		case 1:
		default:
			t.Errorf("a ferramenta %s casa com mais de um domínio: %s", tl.Name, strings.Join(donos, " | "))
		}
	}
	for i, d := range dominios {
		if d.Tools != "" && len(ferrPorDominio[i]) == 0 {
			t.Errorf("o domínio %q diz ter ferramentas, mas a expressão não casa com nenhuma: mova para Aceito/Lacuna", d.Nome)
		}
	}

	totalOps, opsComTool := 0, 0
	for i, d := range dominios {
		totalOps += len(opsPorDominio[i])
		if d.Tools != "" {
			opsComTool += len(opsPorDominio[i])
		}
	}
	t.Logf("operações HTTP: %d; ferramentas MCP: %d; operações em domínios com ferramenta: %d (%d%%)", totalOps, len(tools), opsComTool, 100*opsComTool/max(totalOps, 1))

	if caminho := os.Getenv("MCP_PARIDADE_RELATORIO"); caminho != "" {
		if err := os.WriteFile(caminho, []byte(relatorio(opsPorDominio, ferrPorDominio)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func relatorio(opsPorDominio [][]operacao, ferrPorDominio [][]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "| Domínio | Estado | Operações HTTP | Ferramentas | Tags |\n|---|---|---:|---:|---|\n")
	for i, d := range dominios {
		estado := "com ferramentas"
		switch {
		case d.Aceito != "":
			estado = "exceção aceita"
		case d.Lacuna != "":
			estado = "lacuna (" + d.Lacuna + ")"
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %s |\n", d.Nome, estado, len(opsPorDominio[i]), len(ferrPorDominio[i]), strings.Join(d.Tags, "; "))
	}
	b.WriteString("\n")
	for i, d := range dominios {
		if d.Lacuna == "" {
			continue
		}
		fmt.Fprintf(&b, "### %s (%s)\n\n", d.Nome, d.Lacuna)
		for _, o := range opsPorDominio[i] {
			fmt.Fprintf(&b, "- `%s %s` (%s)\n", o.Metodo, o.Caminho, o.ID)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// MCP-07: nos domínios que saíram de «parcial» (dominiosPorOperacao), toda operação HTTP tem uma ferramenta MCP que existe de
// verdade, ou uma exceção aceita com motivo. Nenhuma entra nas duas listas, e nenhuma linha sobra para operação que não existe.
func TestCoberturaPorOperacao(t *testing.T) {
	a, tools := montar(t)
	existem := map[string]bool{}
	for _, tl := range tools {
		existem[tl.Name] = true
	}
	tagsDe := map[string]string{}
	for _, d := range dominios {
		for _, tag := range d.Tags {
			tagsDe[tag] = d.Nome
		}
	}
	nosDominios := map[string]bool{}
	for _, n := range dominiosPorOperacao {
		nosDominios[n] = true
		achou := false
		for _, d := range dominios {
			achou = achou || d.Nome == n
		}
		if !achou {
			t.Errorf("dominiosPorOperacao tem %q, que não é o Nome de nenhum domínio de dominios_test.go", n)
		}
	}
	vistas := map[string]bool{}
	porDominio := map[string]int{}
	for _, o := range operacoes(t, a.API.OpenAPI()) {
		if !nosDominios[tagsDe[o.Tag]] {
			continue
		}
		vistas[o.ID] = true
		porDominio[tagsDe[o.Tag]]++
		ferr, temTool := operacaoCoberta[o.ID]
		motivo, aceita := operacaoAceita[o.ID]
		switch {
		case temTool && aceita:
			t.Errorf("%s (%s %s) está na lista de cobertas e na de exceções", o.ID, o.Metodo, o.Caminho)
		case !temTool && !aceita:
			t.Errorf("%s (%s %s) não tem ferramenta MCP nem exceção aceita: acrescente em dominios_test.go", o.ID, o.Metodo, o.Caminho)
		case temTool && !existem[ferr]:
			t.Errorf("%s: a ferramenta %s não existe", o.ID, ferr)
		case aceita && len(strings.TrimSpace(motivo)) < 40:
			t.Errorf("%s: escreva o motivo da exceção por extenso", o.ID)
		}
	}
	for _, n := range dominiosPorOperacao {
		if porDominio[n] == 0 {
			t.Errorf("o domínio %q não tem nenhuma operação no OpenAPI: nome errado ou domínio vazio", n)
		}
	}
	for id := range operacaoCoberta {
		if !vistas[id] {
			t.Errorf("operacaoCoberta tem %q, que não existe mais no OpenAPI desses domínios", id)
		}
	}
	for id := range operacaoAceita {
		if !vistas[id] {
			t.Errorf("operacaoAceita tem %q, que não existe mais no OpenAPI desses domínios", id)
		}
	}
}

// MCP-07b: exceção aceita por credencial, arquivo, gasto ou apagar histórico não vira ferramenta sem rever o motivo.
func TestExcecoesSensiveisNaoViramFerramenta(t *testing.T) {
	_, tools := montar(t)
	existem := map[string]bool{}
	for _, tl := range tools {
		existem[tl.Name] = true
	}
	for _, proibida := range []string{"conectar_integracao", "desconectar_integracao", "trocar_credenciais_integracao", "testar_conexao_integracao",
		"salvar_conexao_gestaoclick", "remover_conexao_gestaoclick", "ler_envio_concorrente", "definir_teto_ia_concorrentes", "excluir_envio_concorrente",
		"confirmar_lote_migracao", "enviar_lote_migracao",
		"conciliar_repasse_cartao", "salvar_config_cartao", "sincronizar_cartoes",
		"salvar_canal_mensagem", "reenviar_mensagem_fila", "registrar_consentimento_mensagem", "trocar_empresa", "criar_empresa_no_grupo", "salvar_config_seguranca",
		"girar_segredo_webhook", "testar_webhook", "reenviar_entrega_webhook", "reenviar_canceladas_webhook", "enviar_agora_relatorio_agendado",
		"aprovar_aprovacao", "rejeitar_aprovacao", "definir_alcada", "remover_alcada",
		"marcar_notificacao_lida", "marcar_notificacoes_lidas", "restaurar_preferencias_notificacoes",
		"salvar_cobranca_config", "salvar_cobranca_passos", "salvar_cobranca_loja", "sair_cobranca_cliente", "duplicar_condicao_pagamento",
		"gerar_link_agenda_ical", "revogar_link_agenda_ical", "salvar_preferencias_agenda", "obter_preferencias_agenda", "baixar_pacote_contador", "salvar_config_pacote_contador", "ler_config_pacote_contador",
		"gerar_agenda_ical", "revogar_agenda_ical", "salvar_agenda_preferencias", "baixar_pacote",
		"salvar_config_rotas_visita", "salvar_ancora_cliente", "remover_ancora_cliente", "geocodificar_clientes_rota_visita", "geocodificar_clientes", "foto_visita_rota", "miniatura_foto_campo",
		"salvar_config_campo", "salvar_perfil_percentuais", "apagar_perfil_percentuais",
		"salvar_config_entregas", "sair_entrega", "chegou_parada_entrega", "entregar_parada_entrega", "nao_entregue_parada_entrega", "adiar_parada_entrega",
		"desfazer_parada_entrega", "reprocessar_parada_entrega", "imagem_foto_parada_entrega", "imagem_assinatura_parada_entrega",
		"reabrir_periodo", "reabrir_periodo_contador", "contador_reabrir_periodo", "contador_baixar_arquivo", "contador_baixar_pacote", "contador_abrir_empresa", "contador_sair", "contador_importar_depara", "contador_baixar_depara_csv",
		"saiu_entrega", "sair_para_entrega", "entregar_parada", "desfazer_entrega", "reprocessar_entrega", "adiar_parada", "chegou_parada",
		// MCP-49: Configurações da empresa (chave de API, grupo de acesso, 2FA, logo e o que a chave não tem permissão para gravar)
		"listar_chaves_api", "criar_chave_api", "revogar_chave_api", "listar_grupos_acesso", "obter_grupo_acesso", "criar_grupo_acesso", "atualizar_grupo_acesso",
		"redefinir_duas_etapas", "redefinir_2fa", "confirmar_acao_perigosa", "listar_acoes_perigosas", "salvar_acoes_perigosas", "obter_logo_loja", "enviar_logo_loja", "remover_logo_loja",
		"salvar_dados_empresa", "renomear_empresa", "salvar_config_gerais", "salvar_numeracoes", "definir_modo_numeracao", "encerrar_primeiro_acesso",
		"executar_avisos_email_teste", "executar_avisos_email",
		// PERM-04: equipes (quem alcança quem no escopo «equipe»: só a tela muda)
		"criar_equipe", "atualizar_equipe", "mover_equipe", "excluir_equipe", "adicionar_integrante_equipe", "remover_integrante_equipe",
		// MCP-51: Cadastros: pessoas (foto, exportação e importação em arquivo; funcionário e e-mail de acesso, que nenhuma chave tem permissão para gravar)
		"exportar_clientes", "exportar_fornecedores", "exportar_transportadoras", "exportar_emails_clientes", "foto_cliente", "foto_fornecedor", "foto_transportadora", "foto_funcionario",
		"enviar_foto_cliente", "enviar_foto_fornecedor", "enviar_foto_transportadora", "enviar_foto_funcionario",
		"iniciar_importacao_clientes", "iniciar_importacao_fornecedores", "modelo_importacao_clientes", "modelo_importacao_fornecedores", "historico_importacoes_clientes", "historico_importacoes_fornecedores",
		"criar_funcionario", "atualizar_funcionario", "excluir_funcionario", "eventos_funcionario", "reenviar_email_funcionario", "cancelar_email_funcionario",
		// MCP-53: Estoque (zerar a loja, aprovar diferença de contagem e a exportação do rastreio do lote em arquivo)
		// MCP-56: Itens (importação de planilha, foto em arquivo e exportações)
		"iniciar_importacao_produtos", "iniciar_importacao_servicos", "modelo_importacao_produtos", "modelo_importacao_servicos", "historico_importacoes_produtos", "historico_importacoes_servicos",
		"enviar_foto_produto", "enviar_foto_servico", "exportar_produtos", "exportar_servicos", "exportar_previa_reajuste_precos",
		// MCP-57: Vendas e orçamentos (assinatura presencial desenhada na tela, a imagem dela e a impressão)
		"assinar_presencial_orcamento", "assinar_presencial_venda", "imagem_assinatura_orcamento", "imagem_assinatura_venda", "imprimir_orcamento", "imprimir_venda",
		// MCP-59: Financeiro, bancos (credencial e certificado, arquivos, avisos de entrada e o que a chave nunca teria a permissão de fazer)
		"salvar_conexao_banco_api", "remover_conexao_banco_api", "registrar_webhook_banco_api", "salvar_config_mercado_pago", "sincronizar_repasses_mercado_pago",
		"arquivo_remessa_boleto", "pdf_boleto_banco_api", "importar_retorno_boleto", "importar_extrato_bancario", "previa_extrato_bancario",
		// MCP-61: cancelar, protestar, conferir, remessa e retorno de boleto passaram a ferramenta (só pela fila); o arquivo da remessa, o PDF e o upload seguem fora.
		// MCP-58: Canais de venda (OAuth, webhook, desconectar, arquivos, as três configurações e a LGPD)
		"iniciar_conexao_canal", "retorno_oauth_canal", "receber_aviso_canal", "desconectar_conta_canal", "baixar_etiquetas_canais", "lista_separacao_pdf_canais",
		"salvar_config_conta_canal", "salvar_config_pedidos_canal", "salvar_config_tarifas_canal", "listar_privacidade_canais", "obter_privacidade_canal", "entregar_privacidade_canal",
		// MCP-55: Financeiro (importação de contas por planilha, em arquivo)
		"iniciar_importacao_contas_a_pagar", "iniciar_importacao_contas_a_receber", "modelo_importacao_contas_a_pagar", "modelo_importacao_contas_a_receber", "historico_importacoes_contas_a_pagar", "historico_importacoes_contas_a_receber", "excluir_cheque",
		// MCP-62: NFS-e (ato fiscal irreversível, arquivo e exclusão de nota, que ficam na tela)
		"cancelar_nfse", "cancelar_nota_servico", "excluir_nfse", "excluir_nota_servico", "duplicar_nota_servico", "baixar_xml_nfse",
		"salvar_atividade_servico",
		// MCP-63: Fiscal, compras e lotes (arquivos, rotina de teste e o que o escopo da chave não leva)
		"rodar_consulta_automatica_compras", "importar_notas_compras", "baixar_xml_nota_compra", "excluir_nota_compra",
		// MCP-64: NF-e e NFC-e (ato fiscal irreversível, lote de emissão, arquivo, configuração com CSC e o que o escopo não leva)
		"inutilizar_nfe", "inutilizar_numeracao", "carta_correcao_nfe", "enviar_carta_correcao", "regularizar_nfe", "regularizar_nota_fiscal", "emitir_notas_selecionadas", "emitir_lote_nfe",
		"atualizar_nota_fiscal", "excluir_nota_fiscal", "excluir_notas_fiscais", "duplicar_nota_fiscal", "baixar_xml_nota_fiscal", "exportar_danfes", "importar_xml_nota_fiscal", "salvar_config_fiscal", "gerar_financeiro_da_nota",
		"zerar_estoque", "zerar_estoque_loja", "aprovar_diferenca_contagem", "aprovar_contagem", "exportar_rastreio_lote", "exportar_clientes_lote"} {
		if existem[proibida] {
			t.Errorf("%s é exceção aceita (credencial, arquivo, gasto ou exclusão) e não pode virar ferramenta sem rever o motivo", proibida)
		}
	}
}

// MCP-31: as operações de escrita do fechamento de período e da configuração de e-mails ficam fora do MCP, com o motivo escrito
// (operacaoForaDoMCPConfig); as duas leituras têm ferramenta de verdade, e a resposta delas nunca leva a senha.
func TestConfigForaDoMCP(t *testing.T) {
	a, tools := montar(t)
	existem := map[string]bool{}
	for _, tl := range tools {
		existem[tl.Name] = true
	}
	ids := map[string]bool{}
	for _, o := range operacoes(t, a.API.OpenAPI()) {
		ids[o.ID] = true
	}
	for id, motivo := range operacaoForaDoMCPConfig {
		if !ids[id] {
			t.Errorf("operacaoForaDoMCPConfig tem %q, que não existe mais no OpenAPI", id)
		}
		if len(strings.TrimSpace(motivo)) < 40 {
			t.Errorf("%s: escreva o motivo por extenso", id)
		}
		if existem[strings.ReplaceAll(id, "-", "_")] {
			t.Errorf("%s está fora do MCP de propósito e não pode virar ferramenta sem rever o motivo", id)
		}
	}
	for _, leitura := range []string{"consultar_fechamento_periodo", "obter_config_emails", "obter_transporte_emails"} {
		if !existem[leitura] {
			t.Errorf("a leitura %s deveria existir (MCP-31)", leitura)
		}
	}
	for _, proibida := range []string{"salvar_config_emails", "testar_config_emails", "escolher_transporte_emails", "testar_transporte_emails", "definir_fechamento_periodo", "abrir_excecao_fechamento", "revogar_excecao_fechamento"} {
		if existem[proibida] {
			t.Errorf("%s grava configuração sensível e fica com uma pessoa logada", proibida)
		}
	}
}
