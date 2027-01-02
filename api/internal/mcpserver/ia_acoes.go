package mcpserver

import (
	"strings"

	"nitrous/api/internal/platform/acesso"
)

// acaoDaFerramenta é o ÚNICO lugar que decide a ação (permissão que o service confere) de uma ferramenta no catálogo da IA. A mesma ferramenta
// pode estar declarada em três lugares e vale, nesta ordem:
//  1. a opção exigeAcao do próprio def (server.go): a declaração de quem escreve a ferramenta nova;
//  2. a tabela gerada pela varredura TestAcessoFerramentasAcoes (platform/acesso/ferramentas_acoes.go), com as correções à mão das escritas
//     que a sonda não alcança até a permissão de gravar;
//  3. acoesDeclaradas, logo abaixo: as que nenhuma sonda alcança (o service só confere depois de achar o registro) e o portal do contador.
//
// Ferramenta nova prefere 1. TestAcessoFerramentasAcoes reprova a tabela que ficou para trás do que a sonda produz; TestIAEscritasTemAcaoDeEscrita,
// a escrita que declarou só «ver».
func acaoDaFerramenta(nome, exigida string) string {
	if exigida != "" {
		return exigida
	}
	if a, ok := acesso.AcaoDaFerramenta(nome); ok && a != "" {
		return a
	}
	return acaoDeclarada(nome)
}

// acoesDeclaradas é a ação das ferramentas que o gerador de TestAcessoFerramentasAcoes não alcança: o service só consulta a permissão depois
// de achar o registro (o tipo, pagar ou receber, vem dele) ou o `{}` de teste não passa da validação. Valem a mesma ação da rota HTTP irmã
// (platform/acesso/rotas_acoes.go) ou o perms.Require do service; «a|b» = qualquer uma, «a&b» = todas, «*» = sem permissão própria. A
// precedência entre esta lista, a tabela gerada e exigeAcao está em acaoDaFerramenta.
var acoesDeclaradas = map[string]string{
	// LINK-01: o tipo do argumento escolhe o módulo
	"apagar_arquivos_sem_cadastro":      "conversas.responder",
	"ver_link_publico":                  "vendas.orcamentos.ver|vendas.vendas.ver|fiscal.notas.ver|estoque.cotacoes.ver|fiscal.pacote_contador|fiscal.pacote_contador.ver|marketing.promocoes.ver|marketing.promocoes.enviar",
	"gerar_link_publico":                "vendas.orcamentos.editar|vendas.vendas.editar|fiscal.notas.emitir|fiscal.notas.editar|estoque.cotacoes.editar|fiscal.pacote_contador|marketing.promocoes.enviar",
	"cancelar_link_publico":             "vendas.orcamentos.editar|vendas.vendas.editar|fiscal.notas.emitir|fiscal.notas.editar|estoque.cotacoes.editar|fiscal.pacote_contador|marketing.promocoes.enviar",
	"acao_em_massa_cadastros":           "cadastros.clientes.editar|cadastros.fornecedores.editar|cadastros.transportadoras.editar",
	"acao_em_massa_produtos":            "itens.produtos.editar|itens.produtos.excluir",
	"acao_em_massa_servicos":            "itens.servicos.editar|itens.servicos.excluir",
	"aging_financeiro":                  "financeiro.receber.ver|financeiro.pagar.ver",
	"agrupar_orcamentos":                "vendas.orcamentos.criar",
	"agrupar_vendas":                    "vendas.vendas.criar",
	"ajustar_lancamentos_em_massa":      "financeiro.pagar.editar|financeiro.receber.editar",
	"anotar_lancamento":                 "financeiro.pagar.ver|financeiro.receber.ver",
	"anotar_pedido":                     "vendas.orcamentos.ver|vendas.vendas.ver",
	"aplicar_retorno_boleto":            "financeiro.boletos.importar",
	"ativar_jornada_email":              "marketing.promocoes.enviar",
	"atualizar_lancamento":              "financeiro.pagar.editar|financeiro.receber.editar",
	"atualizar_meta_venda":              "vendas.metas.editar",
	"baixar_danfe_pdf":                  "fiscal.notas.ver",
	"baixar_lancamento":                 "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
	"baixar_lancamentos_em_massa":       "financeiro.baixar",
	"cancelar_boleto":                   "financeiro.boletos.editar",
	"cancelar_confirmacao_lancamento":   "financeiro.baixar",
	"cancelar_lancamento":               "financeiro.pagar.editar|financeiro.receber.editar",
	"cancelar_vale_compra":              "vendas.vales.editar",
	"conciliar_repasse_canal":           "canais.repasses.conciliar",
	"conferir_emissao_boleto_banco_api": "financeiro.boletos.editar",
	"consultar_municipio":               "*", // dado público do IBGE
	"consultar_ncm":                     "*", // tabela pública de NCM
	"consultar_cfop":                    "*", // tabela pública de CFOP (Portal da NF-e)
	"consultar_cest":                    "*", // tabela pública de CEST (Convênio ICMS 142/18)
	"consultar_pedido_aprovacao":        "mcp.aprovacoes.ver",
	"consultar_roi":                     "marketing.campanhas.ver|marketing.campanhas.editar",
	"contar_notificacoes_nao_lidas":     "*", // da própria pessoa
	"copiar_metas_venda":                "vendas.metas.editar",
	"copiar_pedido":                     "vendas.orcamentos.criar|vendas.vendas.criar",
	"criar_compromisso":                 "agenda.editar",
	"criar_lancamento":                  "financeiro.pagar.criar|financeiro.receber.criar",
	"criar_link_pagamento":              "integracoes.mercadopago.cobrar",
	"criar_meta_venda":                  "vendas.metas.editar",
	"criar_vale_compra":                 "vendas.vales.criar",
	"definir_metas_vendedor":            "vendas.metas.editar",
	"descartar_retorno_boleto":          "financeiro.boletos.importar",
	"desfazer_fechamento_comissoes":     "vendas.comissoes.fechar",
	"desfazer_linha_extrato":            "financeiro.baixar",
	"desfazer_lote_conciliacao":         "financeiro.baixar",
	"desfazer_reajuste_preco":           "itens.produtos.editar",
	"documento_recibo":                  "financeiro.pagar.ver|financeiro.receber.ver",
	"duplicar_lancamento":               "financeiro.pagar.criar|financeiro.receber.criar",
	"emitir_boleto_bb":                  "financeiro.boletos.criar",
	"emitir_boleto_bradesco":            "financeiro.boletos.criar",
	"emitir_boleto_c6":                  "financeiro.boletos.criar",
	"emitir_boleto_inter":               "financeiro.boletos.criar",
	"emitir_boleto_itau":                "financeiro.boletos.criar",
	"emitir_boleto_sicoob":              "financeiro.boletos.criar",
	"emitir_boleto_sicredi":             "financeiro.boletos.criar",
	"enviar_documento_lancamento":       "financeiro.pagar.editar|financeiro.receber.editar&financeiro.pagar.ver|financeiro.receber.ver",
	"enviar_pedido_whatsapp":            "vendas.orcamentos.editar|vendas.vendas.editar",
	"enviar_pedidos":                    "vendas.orcamentos.editar|vendas.vendas.editar",
	"enviar_pedidos_para_assinatura":    "vendas.orcamentos.editar|vendas.vendas.editar",
	"enviar_pix_conta_a_receber":        "financeiro.receber.cobrar|financeiro.receber.editar",
	"enviar_link_pagamento_email":       "financeiro.receber.cobrar|financeiro.receber.editar",
	"enviar_portal_cliente":             "cadastros.clientes.editar|financeiro.receber.editar",
	"enviar_promocao":                   "marketing.promocoes.enviar",
	"enviar_teste_promocao_email":       "marketing.promocoes.editar|marketing.promocoes.enviar",
	"envios_lancamento":                 "financeiro.pagar.ver|financeiro.receber.ver",
	"eventos_cadastro":                  "cadastros.clientes.ver|cadastros.fornecedores.ver|cadastros.transportadoras.ver",
	"eventos_item":                      "itens.produtos.ver|itens.servicos.ver",
	"eventos_lancamento":                "financeiro.pagar.ver|financeiro.receber.ver",
	"eventos_pedido":                    "vendas.orcamentos.ver|vendas.vendas.ver",
	"excluir_atividade_servico":         "fiscal.auxiliares.editar",
	"excluir_campo_extra":               "cadastros.auxiliares.excluir",
	"excluir_extrato_bancario":          "financeiro.baixar",
	"excluir_intermediador":             "fiscal.auxiliares.excluir",
	"excluir_regra_ncm":                 "fiscal.auxiliares.excluir",
	"excluir_lancamentos":               "financeiro.pagar.excluir|financeiro.receber.excluir",
	"excluir_meta_venda":                "vendas.metas.editar",
	"excluir_pedidos":                   "vendas.orcamentos.excluir|vendas.vendas.excluir",
	"excluir_produto":                   "itens.produtos.excluir",
	"excluir_servico":                   "itens.servicos.excluir",
	"excluir_transacao_pagamento":       "fiscal.auxiliares.excluir",
	"faturar_pedido_canal":              "canais.pedidos.faturar",
	"gerar_etiquetas_canais":            "canais.pedidos.etiquetar",
	"gerar_nfe_devolucao":               "fiscal.notas.criar",
	"gerar_notas_em_lote":               "fiscal.notas.criar&vendas.vendas.ver&fiscal.notas.emitir",
	"gerar_relatorio":                   "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver|relatorios.fiscal.ver",
	"gerar_relatorio_personalizado":     "relatorios.personalizados.editar",
	"gerar_remessa_boleto":              "financeiro.boletos.exportar",
	"grupos_compartilhar_relatorio":     "relatorios.personalizados.editar",
	"historico_agendamento_relatorio":   "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver|relatorios.fiscal.ver|relatorios.logs.ver|relatorios.personalizados.editar",
	"ia_resumo_ultimo":                  "ia.usar|ia.ver",
	"ler_pedido_de_arquivo":             "vendas.orcamentos.criar&ia.usar",
	"ler_preferencias_notificacao":      "*", // da própria pessoa
	"lista_separacao_canais":            "canais.pedidos.ver",
	"meus_limites":                      "*", // só os limites de quem pergunta; não exige permissão
	"meus_campos_protegidos":            "*", // só as restrições de campo de quem pergunta
	"meu_historico_acesso":              "*", // só o histórico de quem pergunta (PERM-27)
	"explicar_meu_acesso":               "*", // só o acesso de quem pergunta
	"simular_acesso":                    "config.grupos",
	"relatorio_piloto_acesso":           "config.grupos",
	"listar_anotacoes_lancamento":       "financeiro.pagar.ver|financeiro.receber.ver",
	"listar_anotacoes_pedido":           "vendas.orcamentos.ver|vendas.vendas.ver",
	"listar_campos_extras":              "cadastros.auxiliares.ver",
	"listar_comunicados":                "comunicados.ver_todos|comunicados.publicar",
	"listar_duplicados_cadastro":        "cadastros.clientes.ver|cadastros.fornecedores.ver|cadastros.transportadoras.ver",
	"listar_empresas_do_grupo":          "*", // as empresas do próprio grupo da pessoa
	"listar_envios_pedido":              "vendas.orcamentos.ver|vendas.vendas.ver",
	"listar_lojas":                      "*", // as lojas que a pessoa enxerga
	"listar_minhas_sessoes":             "*", // da própria pessoa
	"listar_notificacoes":               "*", // da própria pessoa
	"listar_permissoes":                 "*", // o catálogo de permissões, sem dado de negócio
	"listar_provedores_ia":              "ia.usar|ia.ver",
	"listar_relatorios_personalizados":  "relatorios.personalizados.editar",
	"listar_tipos_contato":              "cadastros.auxiliares.ver",
	"listar_tipos_endereco":             "cadastros.auxiliares.ver",
	"lote_anuncios_canais":              "canais.anuncios.editar",
	"mesclar_cadastros":                 "cadastros.mesclar",
	"montar_pedido_de_modelo":           "vendas.orcamentos.ver|vendas.vendas.ver",
	"montar_rota_visita":                "rotas.editar",
	"obter_agendamento_relatorio":       "relatorios.cadastros.ver|relatorios.vendas.ver|relatorios.estoque.ver|relatorios.financeiro.ver|relatorios.fiscal.ver|relatorios.logs.ver|relatorios.personalizados.editar",
	"obter_item_para_operacao_estoque":  "estoque.compras.criar|estoque.compras.editar",
	"obter_relatorio_personalizado":     "relatorios.personalizados.editar",
	"onboarding_status":                 "*", // a implantação da própria empresa
	"ordenar_fotos_item":                "itens.produtos.editar|itens.servicos.editar",
	"previa_migracao_gestaoclick":       "migracao.executar",
	"previa_relatorio_personalizado":    "relatorios.personalizados.editar",
	"protestar_boleto":                  "financeiro.boletos.editar",
	"rascunho_lancamento":               "financeiro.pagar.criar|financeiro.receber.criar",
	"rastrear_lote":                     "estoque.movimentacoes.ver|relatorios.estoque.ver|estoque.ajustes.ver",
	"registrar_sugestao_integracao":     "*", // «não exige permissão nenhuma»
	"repetir_lote_notas":                "fiscal.notas.criar",
	"resgatar_pontos_fidelidade":        "marketing.fidelidade.resgatar",
	"responder_conversa":                "conversas.responder",
	"resumo_cadastros":                  "cadastros.clientes.ver|cadastros.fornecedores.ver|cadastros.transportadoras.ver",
	"resumo_itens":                      "itens.produtos.ver|itens.servicos.ver",
	"retomar_promocao_email":            "marketing.promocoes.enviar",
	"salvar_preferencias_notificacao":   "*", // da própria pessoa
	"sincronizar_anuncio_canal":         "canais.anuncios.editar",
	"solicitar_aprovacao":               "alcada.solicitar",
	"sugerir_ordem_rota_visita":         "rotas.editar",
	"texto_whatsapp_venda":              "vendas.vendas.ver",
	"ver_config_conta_canal":            "canais.ver",
	"ver_lancamento":                    "financeiro.pagar.ver|financeiro.receber.ver",
	"ver_plano_da_empresa":              "*", // o plano da própria empresa
	"consultar_servicos_do_plano":       "*", // os serviços do plano da própria empresa
}

// acaoDeclarada devolve a ação declarada à mão. O portal do contador (contador_*) entra por um tipo de principal próprio, não por permissão
// de pessoa: «*».
func acaoDeclarada(nome string) string {
	if a, ok := acoesDeclaradas[nome]; ok {
		return a
	}
	if strings.HasPrefix(nome, "contador_") {
		return "*"
	}
	return ""
}
