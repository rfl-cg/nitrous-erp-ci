package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/avisos"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/cobranca"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/consultas"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/migracao"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/painel"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/vendas"
	"nitrous/api/internal/webhooks"
)

// depsVazias monta o Deps com todos os services zerados: dá para registrar as ferramentas e chamar as que recusam a entrada antes de
// tocar no banco (um id malformado, por exemplo). Quem chega a um service quebra, e o teste só chama o que não chega.
func depsVazias() Deps {
	return Deps{Avisos: &avisos.Service{}, IAM: &iam.Service{}, Cadastros: &cadastros.Service{}, Consultas: &consultas.Service{}, Itens: &itens.Service{},
		Estoque: &estoque.Service{}, Vendas: &vendas.Service{}, Financeiro: &financeiro.Service{}, Fiscal: &notas.Service{}, NotasServico: &notasservico.Service{}, Pacote: &pacote.Service{},
		Migracao: &migracao.Service{}, Relatorios: &relatorios.Service{}, Painel: &painel.Service{}, Numeracao: &numeracao.Service{}, Eventos: &eventos.Service{},
		Cobranca: &cobranca.Service{}, Condicoes: &condicoes.Service{}, Aprovacao: &aprovacao.Service{}, Notificacoes: &notificacoes.Service{}, Webhooks: &webhooks.Service{},
		AprovacaoMCP: aprovacaomcp.NewService(nil, ""), Agenda: &agenda.Service{}}
}

// Toda ferramenta que grava tem classe, risco e título na lista da aprovação (P-01b): ferramenta nova sem entrada reprova aqui,
// para alguém decidir de que tipo de ação ela é antes de o agente poder usá-la.
func TestEscritasCatalogadas(t *testing.T) {
	_, defs := Build(depsComTudo()) // com todos os services opcionais (marketing, canais, portal…)
	escritas := 0
	for _, d := range defs {
		if d.ReadOnly || isentasDeAprovacao[d.Tool.Name] {
			continue
		}
		escritas++
		e, ok := catalogoEscritas[d.Tool.Name]
		if !ok {
			t.Errorf("a ferramenta %s grava e não está em catalogoEscritas (classe, risco e título)", d.Tool.Name)
			continue
		}
		if !classeExiste(e.Classe) || e.Risco == "" || e.Titulo == "" {
			t.Errorf("entrada incompleta de %s: %+v", d.Tool.Name, e)
		}
	}
	if escritas < 30 {
		t.Fatalf("esperava ao menos 30 ferramentas que gravam, achei %d", escritas)
	}
}

func classeExiste(c string) bool {
	for _, k := range aprovacaomcp.Classes {
		if k.Chave == c && !k.Fixa {
			return true
		}
	}
	return false
}

// SEG-38 (regra 9): toda escrita que manda algo para fora (enviar_, reenviar_, responder_, publicar_) espera uma pessoa, mesmo com a classe em
// «liberar». Ferramenta nova com esse nome reprova aqui até alguém decidir: marcar com exigeAprovacao ou listar em «internas», com o motivo.
func TestEscritasQueMandamAlgoParaForaExigemAprovacao(t *testing.T) {
	internas := map[string]string{
		"responder_convite_agenda": "interno: responde a um convite entre pessoas da mesma empresa, nada sai para fora",
	}
	achou := 0
	for nome, e := range catalogoEscritas {
		if !strings.HasPrefix(nome, "enviar_") && !strings.HasPrefix(nome, "reenviar_") && !strings.HasPrefix(nome, "responder_") && !strings.HasPrefix(nome, "publicar_") {
			continue
		}
		achou++
		if _, ok := internas[nome]; ok {
			if e.ExigeAprovacao {
				t.Errorf("%s está em «internas» mas exige aprovação: tire da lista", nome)
			}
			continue
		}
		if !e.ExigeAprovacao {
			t.Errorf("%s manda algo para fora e não exige aprovação: use exigeAprovacao(...) ou, se for interno, liste em «internas» com o motivo", nome)
		}
	}
	if achou < 10 {
		t.Fatalf("esperava ao menos 10 escritas com esses prefixos, achei %d", achou)
	}
}

// A permissão declarada por cada escrita é a que o service confere, e só a escrita que exige aprovação (ou está em permissaoSemExigirAprovacao) a
// declara (DUP-239, MCP-48). Quem não declara é cobrado por TestEscritasTemPermissaoDoPedido (escritas_permissao_test.go).
func TestEscritasQueExigemAprovacaoTemPermissaoDoPedido(t *testing.T) {
	// Escritas que seguem a regra da classe (não exigem aprovação) mas, quando a classe manda pedir, abrem um pedido que quem aprova executaria:
	// a permissão também vale para elas (atualizar_loja, MCP-50).
	permissaoSemExigirAprovacao := map[string]bool{"atualizar_loja": true}
	// MIG-02: a conferência da migração não altera dado migrado (só guarda o relatório); segue a regra da classe, mas a chave sem migracao.executar não abre pedido.
	permissaoSemExigirAprovacao["iniciar_conferencia_migracao"] = true
	// MCP-55: as escritas novas do Financeiro seguem a regra da classe, mas a chave sem a permissão do service não abre pedido (quem aprova executa com a dele).
	for _, n := range []string{"atualizar_lancamento", "cancelar_lancamento", "cancelar_confirmacao_lancamento", "excluir_lancamentos", "baixar_lancamentos_em_massa",
		"excluir_orcamento_despesas", "estornar_adiantamento_fornecedor", "abater_adiantamento_fornecedor", "registrar_cheque", "compensar_cheque", "reapresentar_cheque", "repassar_cheque",
		"lancar_conta_pagar_nfse_recebida"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// MCP-56: as tags de produto seguem a regra da classe, mas a chave sem editar produtos não abre pedido.
	permissaoSemExigirAprovacao["excluir_tag_item"], permissaoSemExigirAprovacao["marcar_tags_em_massa_produtos"] = true, true
	// MCP-57: copiar, restaurar revisão e motivo de perda seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	for _, n := range []string{"copiar_pedido", "registrar_motivo_perda_orcamento", "restaurar_revisao_orcamento"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// VALE-03: prorrogar vale segue a regra da classe, mas a chave sem a permissão do service (vendas.vales.editar) não abre pedido.
	permissaoSemExigirAprovacao["prorrogar_vale"] = true
	// CRM-G13: salvar e desativar uma jornada seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	permissaoSemExigirAprovacao["salvar_jornada_email"], permissaoSemExigirAprovacao["desativar_jornada_email"] = true, true
	// CRM-G10: criar lead segue a regra da classe, mas a chave sem prospeccao.editar não abre pedido.
	permissaoSemExigirAprovacao["criar_lead"] = true
	// nota-55: o texto de e-mail das notas segue a regra da classe, mas a chave sem fiscal.auxiliares.editar não abre pedido.
	permissaoSemExigirAprovacao["salvar_modelo_email_fiscal"] = true
	// SEG-47: gerar código de item gasta um número da sequência; segue a regra da classe, mas a chave sem criar/editar item não abre pedido.
	permissaoSemExigirAprovacao["gerar_codigo_item"] = true
	// CT-10: o serviço «Ativo imobilizado» segue a regra da classe, mas a chave sem poder importar ou lançar compra não abre pedido.
	permissaoSemExigirAprovacao["servico_ativo_imobilizado"] = true
	// LINK-01: gerar e cancelar o link público seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	permissaoSemExigirAprovacao["gerar_link_publico"], permissaoSemExigirAprovacao["cancelar_link_publico"] = true, true
	// MCP-58: as escritas de Canais que seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	for _, n := range []string{"pausar_anuncio_canal", "salvar_regras_anuncio_canal", "lote_anuncios_canais", "importar_anuncios_canais", "sincronizar_conta_canal",
		"salvar_resposta_rapida_canal", "excluir_resposta_rapida_canal", "importar_liberacoes_canais"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// MCP-62: os rascunhos de NFS-e seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	permissaoSemExigirAprovacao["gerar_nfse_de_venda"], permissaoSemExigirAprovacao["atualizar_nota_servico"] = true, true
	// MCP-64: os rascunhos de NF-e/NFC-e seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	for _, n := range []string{"criar_nota_fiscal", "gerar_nota_fiscal_de_venda", "gerar_nfe_de_transferencia"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// SEG-52: baixa e emissão de nota seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	for _, n := range []string{"baixar_lancamento", "emitir_nfe", "emitir_nfe_contingencia_svc", "gerar_notas_em_lote", "emitir_mdfe", "consultar_mdfe"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// SEG-54: as ações em massa seguem a regra da classe (o «excluir» de itens espera pela trava de excluirSoPelaFila); a permissão do pedido segue a «acao».
	for _, n := range []string{"acao_em_massa_produtos", "acao_em_massa_servicos", "acao_em_massa_cadastros"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// CRM de campo: as escritas seguem a regra da classe, mas a chave sem a permissão do service não abre pedido.
	for _, n := range []string{"registrar_resultado_visita", "gerar_roteiro_semana", "criar_oportunidade", "mover_oportunidade", "salvar_regiao_carteira", "excluir_regiao_carteira", // CRM-G02: regiões da carteira
		"definir_frequencia_visita", "remover_frequencia_visita", "aplicar_sugestoes_frequencia_visita", "criar_etapa_oportunidade", "salvar_etapa_oportunidade",
		"excluir_etapa_oportunidade", "atualizar_oportunidade", "excluir_oportunidade", "vincular_pedido_oportunidade", "criar_campanha_execucao", // campo-54
		"salvar_campanha_execucao", "excluir_campanha_execucao", "adicionar_visita_roteiro", "reordenar_visitas_roteiro", "otimizar_roteiro_dia"} {
		permissaoSemExigirAprovacao[n] = true
	}
	// A permissão que cada service confere (o perms.Require do método que a ferramenta chama), à mão, para o teste não repetir o catálogo.
	esperadas := map[string]string{
		"registrar_resultado_visita": "rotas.visitar",
		"gerar_roteiro_semana":       "rotas.visitar|rotas.editar",
		"criar_oportunidade":         "rotas.visitar|rotas.editar",
		"mover_oportunidade":         "rotas.visitar|rotas.editar",
		// campo-54: o que faltava no CRM de campo
		"definir_frequencia_visita":           "rotas.editar",
		"remover_frequencia_visita":           "rotas.editar",
		"aplicar_sugestoes_frequencia_visita": "rotas.editar",
		"criar_etapa_oportunidade":            "rotas.editar",
		"salvar_etapa_oportunidade":           "rotas.editar",
		"excluir_etapa_oportunidade":          "rotas.editar",
		"criar_campanha_execucao":             "rotas.editar",
		"salvar_campanha_execucao":            "rotas.editar",
		"excluir_campanha_execucao":           "rotas.editar",
		"atualizar_oportunidade":              "rotas.visitar|rotas.editar",
		"excluir_oportunidade":                "rotas.visitar|rotas.editar",
		"vincular_pedido_oportunidade":        "rotas.visitar|rotas.editar",
		"adicionar_visita_roteiro":            "rotas.visitar|rotas.editar",
		"reordenar_visitas_roteiro":           "rotas.visitar|rotas.editar",
		"otimizar_roteiro_dia":                "rotas.visitar|rotas.editar",
		"inscrever_em_cadencia":               "rotas.visitar|rotas.editar",
		"definir_metas_vendedor":              "vendas.metas.editar",
		"baixar_lancamento":                   "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver", // SEG-52
		"acao_em_massa_produtos":              "itens.produtos.editar|itens.produtos.excluir",                  // SEG-54: forma geral; na chamada vale permissaoPorArgs
		"acao_em_massa_servicos":              "itens.servicos.editar|itens.servicos.excluir",
		"acao_em_massa_cadastros":             "cadastros.clientes.editar|cadastros.fornecedores.editar|cadastros.transportadoras.editar",
		"emitir_nfe":                          "fiscal.notas.emitir&fiscal.notas.ver",
		"emitir_nfe_contingencia_svc":         "fiscal.notas.emitir&fiscal.notas.ver",
		"gerar_notas_em_lote":                 "fiscal.notas.criar&vendas.vendas.ver&fiscal.notas.emitir", // sem emitir: permissaoPorArgs
		"enviar_promocao":                     "marketing.promocoes.enviar",
		"salvar_jornada_email":                "marketing.promocoes.editar", // CRM-G13
		"ativar_jornada_email":                "marketing.promocoes.enviar",
		"desativar_jornada_email":             "marketing.promocoes.enviar",
		"enviar_cotacao":                      "estoque.cotacoes.editar",
		"enviar_pedido_compra":                "estoque.compras.editar",
		"enviar_pacote_contador":              "fiscal.pacote_contador",
		"reenviar_pacote_contador":            "fiscal.pacote_contador",
		"enviar_portal_cliente":               "cadastros.clientes.editar|financeiro.receber.editar",
		"enviar_documento_lancamento":         "financeiro.pagar.editar|financeiro.receber.editar&financeiro.pagar.ver|financeiro.receber.ver",
		"enviar_boleto_email":                 "financeiro.boletos.editar&financeiro.receber.ver", // BOL-01
		"enviar_nfse_email":                   "fiscal.nfse.emitir|fiscal.nfse.editar",
		"gerar_nfse_de_venda":                 "fiscal.nfse.criar",                         // MCP-62
		"lancar_conta_pagar_nfse_recebida":    "fiscal.compras.ver&financeiro.pagar.criar", // NFSR-01
		"criar_nota_fiscal":                   "fiscal.notas.criar",                        // MCP-64
		"gerar_nota_fiscal_de_venda":          "fiscal.notas.criar&vendas.vendas.ver",
		"gerar_nfe_de_transferencia":          "fiscal.notas.criar&estoque.transferencias.ver",
		"enviar_nota_fiscal_email":            "fiscal.notas.ver&fiscal.notas.emitir|fiscal.notas.editar",
		"atualizar_intermediador":             "fiscal.auxiliares.editar",
		"excluir_intermediador":               "fiscal.auxiliares.excluir",
		"atualizar_regra_ncm":                 "fiscal.auxiliares.editar",
		"excluir_regra_ncm":                   "fiscal.auxiliares.excluir",
		"excluir_transacao_pagamento":         "fiscal.auxiliares.excluir",
		"criar_atividade_servico":             "fiscal.auxiliares.criar|fiscal.auxiliares.editar", // MCP-65
		"atualizar_atividade_servico":         "fiscal.auxiliares.editar",                         // MCP-66
		"excluir_atividade_servico":           "fiscal.auxiliares.editar",
		"atualizar_nota_servico":              "fiscal.nfse.editar",
		"enviar_mensagem_canal":               "canais.perguntas.responder",
		"responder_pergunta_canal":            "canais.perguntas.responder",
		"publicar_anuncio_canal":              "canais.anuncios.publicar",
		"enviar_nfe_ao_canal":                 "canais.pedidos.faturar",
		"salvar_tributacao":                   "fiscal.auxiliares.criar|fiscal.auxiliares.editar",
		"salvar_natureza":                     "fiscal.auxiliares.criar|fiscal.auxiliares.editar",
		"excluir_tributacao":                  "fiscal.auxiliares.excluir",
		"excluir_natureza":                    "fiscal.auxiliares.excluir",
		"salvar_config_emissao_servicos":      "fiscal.auxiliares.editar",
		"retomar_migracao_gestaoclick_api":    "migracao.executar",
		"iniciar_migracao_gestaoclick_api":    "migracao.executar",
		"iniciar_conferencia_migracao":        "migracao.executar",
		"criar_loja":                          "config.lojas", // MCP-49
		// MCP-50: lida no perms.Require do método do service que a ferramenta chama.
		"aplicar_reajuste_precos":        "itens.produtos.editar",
		"gerar_codigo_item":              "itens.produtos.criar|itens.produtos.editar|itens.servicos.criar|itens.servicos.editar", // SEG-47: lida no perms.Require do GerarCodigo
		"cancelar_nfce_por_substituicao": "fiscal.notas.cancelar",
		"salvar_situacao_pedido":         "vendas.auxiliares.criar|vendas.auxiliares.editar",
		"excluir_situacao_pedido":        "vendas.auxiliares.excluir",
		"salvar_conta_fixa":              "financeiro.pagar.criar|financeiro.pagar.editar",
		"excluir_conta_fixa":             "financeiro.pagar.excluir",
		"gerar_fatura_conta_fixa":        "financeiro.pagar.criar",
		"gerar_faturas_contas_fixas":     "financeiro.pagar.criar",
		"transferir_entre_contas":        "financeiro.pagar.criar&financeiro.receber.criar&financeiro.baixar",     // MCP-52: o service pede as três (Transferir)
		"excluir_transferencia_contas":   "financeiro.pagar.excluir&financeiro.receber.excluir&financeiro.baixar", // MCP-52: idem (ExcluirTransferencia)
		"salvar_conta_bancaria":          "financeiro.auxiliares.criar|financeiro.auxiliares.editar",
		"salvar_situacao_financeiro":     "financeiro.auxiliares.criar|financeiro.auxiliares.editar",
		"salvar_forma_financeiro":        "financeiro.auxiliares.criar|financeiro.auxiliares.editar",
		"atualizar_loja":                 "config.lojas",
		// MCP-55: lida no perms.Require do método do service de cada ferramenta (anotar_lancamento só confere «ver», fora do escopo mcp:write: sem permissão do pedido).
		"atualizar_lancamento":             "financeiro.pagar.editar|financeiro.receber.editar",
		"cancelar_lancamento":              "financeiro.pagar.editar|financeiro.receber.editar",
		"excluir_lancamentos":              "financeiro.pagar.excluir|financeiro.receber.excluir",
		"cancelar_confirmacao_lancamento":  "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"baixar_lancamentos_em_massa":      "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"abater_adiantamento_fornecedor":   "financeiro.baixar&financeiro.pagar.ver",
		"excluir_orcamento_despesas":       "financeiro.orcamento.editar",
		"estornar_adiantamento_fornecedor": "financeiro.pagar.criar&financeiro.baixar",
		"registrar_cheque":                 "financeiro.cheques.criar",
		"compensar_cheque":                 "financeiro.cheques.editar&financeiro.baixar",
		"reapresentar_cheque":              "financeiro.cheques.editar&financeiro.baixar",
		"repassar_cheque":                  "financeiro.cheques.editar&financeiro.baixar",
		"enviar_pix_conta_a_receber":       "financeiro.receber.cobrar|financeiro.receber.editar&financeiro.receber.ver", // só conta a receber; o EnviarPix do service confere a mesma (SEG-44)
		"enviar_link_pagamento_email":      "financeiro.receber.cobrar|financeiro.receber.editar&financeiro.receber.ver",
		// MCP-57: lida no perms.Require do método do service de cada ferramenta (Excluir, Agrupar, Enviar, Copiar, RegistrarMotivoPerda, RestaurarRevisao, CriarVale, CancelarVale, metas).
		"excluir_pedidos":                  "vendas.orcamentos.excluir|vendas.vendas.excluir",
		"agrupar_orcamentos":               "vendas.orcamentos.criar&vendas.orcamentos.excluir", // o service pede criar e excluir
		"agrupar_vendas":                   "vendas.vendas.criar&vendas.vendas.excluir",
		"enviar_pedidos":                   "vendas.orcamentos.editar|vendas.vendas.editar", // SEG-45
		"enviar_pedidos_para_assinatura":   "vendas.orcamentos.editar|vendas.vendas.editar", // ASS-01
		"copiar_pedido":                    "vendas.orcamentos.criar|vendas.vendas.criar",
		"registrar_motivo_perda_orcamento": "vendas.orcamentos.editar",
		"restaurar_revisao_orcamento":      "vendas.orcamentos.editar",
		"criar_vale_compra":                "vendas.vales.criar",
		"cancelar_vale_compra":             "vendas.vales.editar",
		"resgatar_pontos_fidelidade":       "marketing.fidelidade.resgatar", // FID-01
		"prorrogar_vale":                   "vendas.vales.editar",
		"criar_meta_venda":                 "vendas.metas.editar",
		"atualizar_meta_venda":             "vendas.metas.editar",
		"excluir_meta_venda":               "vendas.metas.editar",
		"copiar_metas_venda":               "vendas.metas.editar",
		// MCP-58: a rota documenta conciliar e financeiro.baixar; o pedido pede as duas.
		"conciliar_repasse_canal": "canais.repasses.conciliar&financeiro.baixar&financeiro.receber.ver",
		// lida no perms.Require do método do service de cada ferramenta (LoteAnuncios, PausarSincronizacao, SalvarRegrasAnuncio, ImportarAnuncios, SincronizarAgora,
		// respostas rápidas; ImportarLiberacoes: canais.repasses.conciliar + financeiro.baixar; as de «ver» que o service também pede, fora do mcp:write, não entram:
		// marcar_conversa_canal_lida só confere canais.perguntas.ver e fica sem permissão do pedido).
		"pausar_anuncio_canal":          "canais.anuncios.editar",
		"salvar_regras_anuncio_canal":   "canais.anuncios.editar",
		"lote_anuncios_canais":          "canais.anuncios.editar",
		"importar_anuncios_canais":      "canais.anuncios.editar",
		"sincronizar_conta_canal":       "canais.sincronizar",
		"salvar_resposta_rapida_canal":  "canais.perguntas.responder",
		"excluir_resposta_rapida_canal": "canais.perguntas.responder",
		"importar_liberacoes_canais":    "canais.repasses.conciliar&financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
	}
	// MCP-59: Financeiro (bancos, boletos e conciliação). A permissão de cada escrita nova é a que o perms.Require do service confere e que cabe no escopo
	// mcp:write (exigirExtrato e exigir(..., "baixar"): financeiro.baixar; criar o lançamento da linha pede também criar do lado da linha). As que seguem a classe
	// (sem exigeAprovacao) entram em permissaoSemExigirAprovacao: a chave sem a permissão não abre pedido que a pessoa aprovaria e a ferramenta recusaria.
	for nome, perm := range map[string]string{
		"salvar_config_boleto":           "financeiro.auxiliares.editar&financeiro.boletos.ver|financeiro.auxiliares.ver",
		"emitir_pix_banco_api":           "financeiro.receber.ver&financeiro.receber.criar|financeiro.receber.editar",
		"consultar_pix_banco_api":        "financeiro.baixar&financeiro.receber.ver",
		"consultar_link_pagamento":       "financeiro.baixar&financeiro.receber.ver",
		"cancelar_link_pagamento":        "integracoes.mercadopago.cobrar",
		"excluir_extrato_bancario":       "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"conciliar_linha_extrato":        "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"criar_lancamento_linha_extrato": "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver&financeiro.pagar.criar|financeiro.receber.criar",
		"dividir_linha_extrato":          "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"ignorar_linha_extrato":          "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"desfazer_linha_extrato":         "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"excluir_regra_conciliacao":      "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"ordenar_regras_conciliacao":     "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
	} {
		esperadas[nome] = perm
		if !catalogoEscritas[nome].ExigeAprovacao {
			permissaoSemExigirAprovacao[nome] = true
		}
	}
	// MCP-61: boletos pelo agente. A permissão de cada escrita é a do perms.Require do método do service (AplicarRetorno pede importar e baixar). As três de conciliação que já
	// existiam seguem a regra da classe (exigirExtrato: financeiro.baixar), mas a chave sem a permissão não abre pedido que a pessoa aprovaria e a ferramenta recusaria.
	for _, banco := range []string{"inter", "itau", "c6", "bb", "sicoob", "bradesco", "sicredi"} {
		esperadas["emitir_boleto_"+banco] = "financeiro.boletos.criar"
	}
	for nome, perm := range map[string]string{
		"cancelar_boleto":                   "financeiro.boletos.editar",
		"protestar_boleto":                  "financeiro.boletos.editar",
		"conferir_emissao_boleto_banco_api": "financeiro.boletos.editar",
		"gerar_remessa_boleto":              "financeiro.boletos.exportar",
		"aplicar_retorno_boleto":            "financeiro.boletos.importar&financeiro.baixar",
		"descartar_retorno_boleto":          "financeiro.boletos.importar",
		"salvar_regra_conciliacao":          "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"conciliar_lote_extrato":            "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
		"desfazer_lote_conciliacao":         "financeiro.baixar&financeiro.pagar.ver|financeiro.receber.ver",
	} {
		esperadas[nome] = perm
		if !catalogoEscritas[nome].ExigeAprovacao {
			permissaoSemExigirAprovacao[nome] = true
		}
	}
	// SEG-53: as demais escritas de risco alto e o link de pagamento, com o que o perms.Require do service de cada uma confere (quem lê a nota
	// antes pede também o «ver»). Nenhuma nova exigência de aprovação: as que seguem a classe entram em permissaoSemExigirAprovacao.
	for nome, perm := range map[string]string{
		"cancelar_nfe":                      "fiscal.notas.cancelar&fiscal.notas.ver",
		"conciliar_nfe":                     "fiscal.notas.emitir&fiscal.notas.ver",
		"vincular_pagamento_nota":           "fiscal.notas.emitir&fiscal.notas.ver",
		"cancelar_vinculo_pagamento_nota":   "fiscal.notas.emitir&fiscal.notas.ver",
		"emitir_nfse":                       "fiscal.nfse.emitir",
		"faturar_pedido_canal":              "canais.pedidos.faturar&fiscal.notas.criar&vendas.vendas.ver&fiscal.notas.emitir",
		"repetir_lote_notas":                "fiscal.notas.criar&vendas.vendas.ver",
		"rodar_homologacao":                 "fiscal.notas.ver&fiscal.notas.criar&fiscal.notas.emitir&fiscal.notas.cancelar&fiscal.auxiliares.criar&fiscal.compras.importar",
		"salvar_simples_rtc":                "fiscal.auxiliares.editar",
		"salvar_numeracao_producao":         "fiscal.auxiliares.editar",
		"fechar_contagem":                   "estoque.contagens.gerir",
		"desfazer_contagem":                 "estoque.contagens.gerir",
		"estornar_recebimento_compra":       "estoque.compras.editar",
		"excluir_compras":                   "estoque.compras.excluir",
		"reavaliar_custo_produto":           "estoque.custo.reavaliar",
		"reavaliar_custos_lote":             "estoque.custo.reavaliar",
		"devolver_cheque":                   "financeiro.cheques.editar&financeiro.baixar",
		"pausar_conta_fixa":                 "financeiro.pagar.editar",
		"reativar_conta_fixa":               "financeiro.pagar.editar",
		"registrar_adiantamento_fornecedor": "financeiro.pagar.criar&financeiro.baixar",
		"registrar_adiantamento_cliente":    "financeiro.receber.criar&financeiro.baixar",
		"devolver_adiantamento_cliente":     "financeiro.pagar.criar&financeiro.baixar",
		"criar_link_pagamento":              "integracoes.mercadopago.cobrar&financeiro.receber.ver",
		"excluir_campo_extra":               "cadastros.auxiliares.excluir|itens.auxiliares.excluir|estoque.auxiliares.excluir|financeiro.auxiliares.excluir",
		"excluir_forma_pagamento":           "vendas.auxiliares.excluir",
		"excluir_grupo_produtos":            "itens.auxiliares.excluir",
		"excluir_tabela_preco":              "itens.auxiliares.excluir",
	} {
		esperadas[nome] = perm
		if !catalogoEscritas[nome].ExigeAprovacao {
			permissaoSemExigirAprovacao[nome] = true
		}
	}
	for nome, e := range catalogoEscritas {
		if !e.ExigeAprovacao && e.PermissaoDoPedido != "" && !permissaoSemExigirAprovacao[nome] {
			t.Errorf("%s não exige aprovação e tem PermissaoDoPedido (%q): a permissão só vale para o pedido (ou entre em permissaoSemExigirAprovacao)", nome, e.PermissaoDoPedido)
		}
		// MCP-52: «&» solto ou grupo vazio (ou alternativa vazia em «a|b») reprova aqui, não no uso (onde só nega).
		if e.PermissaoDoPedido != "" && !permissaoBemFormada(e.PermissaoDoPedido) {
			t.Errorf("%s: PermissaoDoPedido %q mal formada (grupo ou alternativa vazia em «&» ou «|»)", nome, e.PermissaoDoPedido)
		}
		if want, ok := esperadas[nome]; ok && e.PermissaoDoPedido != want {
			t.Errorf("%s: PermissaoDoPedido %q, esperava %q (a que o service confere)", nome, e.PermissaoDoPedido, want)
		}
	}
	for nome := range esperadas {
		if _, ok := catalogoEscritas[nome]; !ok {
			t.Errorf("%s saiu do catálogo: ajuste a lista de permissões esperadas", nome)
		}
	}
	// SEG-38: as duas ferramentas do portal do contador que mandam e-mail de texto livre não entram (decisão do Rafael).
	for _, nome := range []string{"contador_criar_pendencia", "contador_responder_pendencia"} {
		if e := catalogoEscritas[nome]; e.ExigeAprovacao || e.PermissaoDoPedido != "" {
			t.Errorf("%s não deve mudar (SEG-38): %+v", nome, e)
		}
	}
}

// MCP-48: o porteiro de verdade, com as ferramentas do catálogo: a chave com mcp:write mas sem a permissão do service passa direto (a ferramenta
// recusa, nenhum pedido nasce); com a permissão, o enviar_cotacao vai ao serviço de aprovação.
func TestEnviarCotacaoSemPermissaoNaoAbrePedido(t *testing.T) {
	b := &builder{escritas: map[string]escritaMCP{
		"enviar_cotacao": {Escrita: catalogoEscritas["enviar_cotacao"], validar: func(json.RawMessage) error { return nil }},
	}}
	chega := func(perfis ...string) (passouDireto bool) {
		defer func() { _ = recover() }() // o serviço sem banco quebra ao tentar abrir o pedido: é a prova de que a chamada chegou nele
		// uma permissão qualquer do escopo mcp:write que não seja a das cotações (o escopo inteiro já a traz desde o MCP-46)
		p := authctx.Principal{Tipo: "chave_api", Perms: append([]string{"cadastros.auxiliares.criar"}, perfis...)}
		req := &mcp.CallToolRequest{
			Params: &mcp.CallToolParamsRaw{Name: "enviar_cotacao", Arguments: json.RawMessage(`{}`)},
			Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{principalKey: p}}},
		}
		next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
			passouDireto = true
			return &mcp.CallToolResult{}, nil
		}
		_, _ = b.interceptar(&aprovacaomcp.Service{})(next)(context.Background(), "tools/call", req)
		return passouDireto
	}
	if !chega() {
		t.Error("chave sem estoque.cotacoes.editar deve passar direto (a ferramenta recusa), sem abrir pedido")
	}
	if chega("estoque.cotacoes.editar") {
		t.Error("chave com estoque.cotacoes.editar deve ir ao serviço de aprovação, não passar direto")
	}
}

// permissaoBemFormada confere a sintaxe de PermissaoDoPedido: grupos separados por «&», alternativas por «|», nenhum vazio.
func permissaoBemFormada(expr string) bool {
	for _, grupo := range gruposDoPedido(expr) {
		for _, alt := range strings.Split(grupo, "|") {
			if strings.TrimSpace(alt) == "" || alt != strings.TrimSpace(alt) {
				return false
			}
		}
	}
	return true
}

// MCP-52: a leitura de «a&b» (todas de) e «a|b» (uma de) no pedido; sem «&» é o perms.Require de sempre.
func TestTemPermissaoDoPedido(t *testing.T) {
	com := func(perfis ...string) context.Context {
		return authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Perms: perfis})
	}
	for _, c := range []struct {
		nome  string
		expr  string
		perfs []string
		quer  bool
	}{
		{"sem & com a", "a", []string{"a"}, true},
		{"sem & sem a", "a", []string{"b"}, false},
		{"a&b com as duas", "a&b", []string{"a", "b"}, true},
		{"a&b só com a", "a&b", []string{"a"}, false},
		{"a&b só com b", "a&b", []string{"b"}, false},
		{"a|b&c com b e c", "a|b&c", []string{"b", "c"}, true},
		{"a|b&c com a e c", "a|b&c", []string{"a", "c"}, true},
		{"a|b&c com a e b, sem c", "a|b&c", []string{"a", "b"}, false},
		{"a|b&c só com c", "a|b&c", []string{"c"}, false},
		{"grupo vazio nega", "a&", []string{"a"}, false},
		{"grupo vazio nega até com *", "a&", []string{"*"}, false},
		{"* passa em todos os grupos", "a&b|c", []string{"*"}, true},
	} {
		if got := temPermissaoDoPedido(com(c.perfs...), c.expr); got != c.quer {
			t.Errorf("%s: temPermissaoDoPedido(%q) com %v = %v, esperava %v", c.nome, c.expr, c.perfs, got, c.quer)
		}
	}
	for expr, ok := range map[string]bool{"a": true, "a|b": true, "a&b": true, "a|b&c": true, "": false, "a&": false, "&a": false, "a&&b": false, "a|": false, "a|&b": false} {
		if got := permissaoBemFormada(expr); got != ok {
			t.Errorf("permissaoBemFormada(%q) = %v, esperava %v", expr, got, ok)
		}
	}
}

// MCP-50 e MCP-52: o mesmo porteiro com as escritas de verdade de dinheiro e de nota fiscal: a chave com mcp:write mas sem a permissão do service
// passa direto (a ferramenta recusa, nenhum pedido nasce); com todas as permissões do service, a chamada vai ao serviço de aprovação. Nas
// transferências o service pede três permissões: a chave só com financeiro.baixar (ou com duas das três) também passa direto.
func TestEscritasDeDinheiroEFiscalSemPermissaoNaoAbremPedido(t *testing.T) {
	for _, c := range []struct {
		ferramenta string
		perms      []string // todas as que o service confere
	}{
		{"transferir_entre_contas", []string{"financeiro.pagar.criar", "financeiro.receber.criar", "financeiro.baixar"}},
		{"excluir_transferencia_contas", []string{"financeiro.pagar.excluir", "financeiro.receber.excluir", "financeiro.baixar"}},
		{"cancelar_nfce_por_substituicao", []string{"fiscal.notas.cancelar"}},
		{"atualizar_loja", []string{"config.lojas"}},
		{"gerar_nfse_de_venda", []string{"fiscal.nfse.criar"}},
		{"atualizar_nota_servico", []string{"fiscal.nfse.editar"}},
		{"criar_atividade_servico", []string{"fiscal.auxiliares.editar"}},
		{"atualizar_atividade_servico", []string{"fiscal.auxiliares.editar"}},
		{"excluir_atividade_servico", []string{"fiscal.auxiliares.editar"}},
		// SEG-52: emissão (o lote sem argumentos emite; as variantes de «emitir» e as baixas, que dependem do «tipo», vêm depois da tabela).
		{"emitir_nfe", []string{"fiscal.notas.emitir", "fiscal.notas.ver"}},
		{"emitir_nfe_contingencia_svc", []string{"fiscal.notas.emitir", "fiscal.notas.ver"}},
		{"gerar_notas_em_lote", []string{"fiscal.notas.criar", "vendas.vendas.ver", "fiscal.notas.emitir"}},
		// SEG-51: o service exige também o «ver» (do mcp:read): sem ele a chave não abre pedido.
		{"gerar_nota_fiscal_de_venda", []string{"fiscal.notas.criar", "vendas.vendas.ver"}},
		{"gerar_nfe_de_transferencia", []string{"fiscal.notas.criar", "estoque.transferencias.ver"}},
		{"enviar_nota_fiscal_email", []string{"fiscal.notas.ver", "fiscal.notas.emitir"}},
		{"enviar_boleto_email", []string{"financeiro.boletos.editar", "financeiro.receber.ver"}},
		{"enviar_pix_conta_a_receber", []string{"financeiro.receber.cobrar", "financeiro.receber.ver"}},
		{"enviar_link_pagamento_email", []string{"financeiro.receber.cobrar", "financeiro.receber.ver"}},
		{"emitir_pix_banco_api", []string{"financeiro.receber.ver", "financeiro.receber.criar"}},
		{"abater_adiantamento_fornecedor", []string{"financeiro.baixar", "financeiro.pagar.ver"}},
		{"consultar_link_pagamento", []string{"financeiro.baixar", "financeiro.receber.ver"}},
		{"conciliar_linha_extrato", []string{"financeiro.baixar", "financeiro.pagar.ver"}},
		{"salvar_config_boleto", []string{"financeiro.auxiliares.editar", "financeiro.auxiliares.ver"}},
		{"criar_lancamento_linha_extrato", []string{"financeiro.baixar", "financeiro.pagar.ver", "financeiro.pagar.criar"}},
		{"conciliar_repasse_canal", []string{"canais.repasses.conciliar", "financeiro.baixar", "financeiro.receber.ver"}},
		{"importar_liberacoes_canais", []string{"canais.repasses.conciliar", "financeiro.baixar", "financeiro.receber.ver"}},
		// SEG-53: demais escritas de risco alto e o link de pagamento (o campo extra, de «uma de», tem o teste dele).
		{"cancelar_nfe", []string{"fiscal.notas.cancelar", "fiscal.notas.ver"}},
		{"conciliar_nfe", []string{"fiscal.notas.emitir", "fiscal.notas.ver"}},
		{"vincular_pagamento_nota", []string{"fiscal.notas.emitir", "fiscal.notas.ver"}},
		{"cancelar_vinculo_pagamento_nota", []string{"fiscal.notas.emitir", "fiscal.notas.ver"}},
		{"emitir_nfse", []string{"fiscal.nfse.emitir"}},
		{"faturar_pedido_canal", []string{"canais.pedidos.faturar", "fiscal.notas.criar", "vendas.vendas.ver", "fiscal.notas.emitir"}},
		{"repetir_lote_notas", []string{"fiscal.notas.criar", "vendas.vendas.ver"}},
		{"rodar_homologacao", []string{"fiscal.notas.ver", "fiscal.notas.criar", "fiscal.notas.emitir", "fiscal.notas.cancelar", "fiscal.auxiliares.criar", "fiscal.compras.importar"}},
		{"salvar_simples_rtc", []string{"fiscal.auxiliares.editar"}},
		{"salvar_numeracao_producao", []string{"fiscal.auxiliares.editar"}},
		{"fechar_contagem", []string{"estoque.contagens.gerir"}},
		{"desfazer_contagem", []string{"estoque.contagens.gerir"}},
		{"estornar_recebimento_compra", []string{"estoque.compras.editar"}},
		{"excluir_compras", []string{"estoque.compras.excluir"}},
		{"reavaliar_custo_produto", []string{"estoque.custo.reavaliar"}},
		{"reavaliar_custos_lote", []string{"estoque.custo.reavaliar"}},
		{"devolver_cheque", []string{"financeiro.cheques.editar", "financeiro.baixar"}},
		{"pausar_conta_fixa", []string{"financeiro.pagar.editar"}},
		{"reativar_conta_fixa", []string{"financeiro.pagar.editar"}},
		{"registrar_adiantamento_fornecedor", []string{"financeiro.pagar.criar", "financeiro.baixar"}},
		{"registrar_adiantamento_cliente", []string{"financeiro.receber.criar", "financeiro.baixar"}},
		{"devolver_adiantamento_cliente", []string{"financeiro.pagar.criar", "financeiro.baixar"}},
		{"criar_link_pagamento", []string{"integracoes.mercadopago.cobrar", "financeiro.receber.ver"}},
		{"excluir_forma_pagamento", []string{"vendas.auxiliares.excluir"}},
		{"excluir_grupo_produtos", []string{"itens.auxiliares.excluir"}},
		{"excluir_tabela_preco", []string{"itens.auxiliares.excluir"}},
	} {
		t.Run(c.ferramenta, func(t *testing.T) { confereQuePedidoExige(t, c.ferramenta, `{}`, c.perms) })
	}
	// SEG-52: a permissão do lote segue o argumento «emitir»
	// SEG-52: nas baixas o «tipo» escolhe o lado que a chave precisa ver; sem tipo válido, os dois
	for _, ferramenta := range []string{"baixar_lancamento", "baixar_lancamentos_em_massa"} {
		for args, perms := range map[string][]string{
			`{"tipo":"pagar"}`:   {"financeiro.baixar", "financeiro.pagar.ver"},
			`{"tipo":"receber"}`: {"financeiro.baixar", "financeiro.receber.ver"},
			`{}`:                 {"financeiro.baixar", "financeiro.pagar.ver", "financeiro.receber.ver"},
			`{"tipo":"outro"}`:   {"financeiro.baixar", "financeiro.pagar.ver", "financeiro.receber.ver"},
		} {
			t.Run(ferramenta+" "+args, func(t *testing.T) { confereQuePedidoExige(t, ferramenta, args, perms) })
		}
	}
	// SEG-53: nas escritas de lançamento, o «tipo» escolhe o lado. «financeiro.receber.editar» não cabe nos escopos do agente, então no
	// lado a receber o «editar» segue a forma geral («uma de»).
	const pagarEditar, receberEditar = "financeiro.pagar.editar", "financeiro.receber.editar"
	for _, c := range []struct {
		ferramenta, args string
		perms            []string
	}{
		{"atualizar_lancamento", `{"tipo":"pagar"}`, []string{pagarEditar}},
		{"atualizar_lancamento", `{"tipo":"receber"}`, []string{receberEditar, "financeiro.receber.ver"}},
		{"atualizar_lancamento", `{"tipo":"receber"}`, []string{pagarEditar, "financeiro.receber.ver"}},
		{"cancelar_lancamento", `{"tipo":"pagar"}`, []string{pagarEditar}},
		{"cancelar_lancamento", `{"tipo":"receber"}`, []string{receberEditar, "financeiro.receber.ver"}},
		{"cancelar_lancamento", `{"tipo":"receber"}`, []string{pagarEditar, "financeiro.receber.ver"}},
		{"excluir_lancamentos", `{"tipo":"pagar"}`, []string{"financeiro.pagar.excluir"}},
		{"excluir_lancamentos", `{"tipo":"receber"}`, []string{"financeiro.receber.excluir"}},
		{"excluir_lancamentos", `{}`, []string{"financeiro.pagar.excluir", "financeiro.receber.excluir"}},
		{"cancelar_confirmacao_lancamento", `{"tipo":"pagar"}`, []string{"financeiro.baixar", "financeiro.pagar.ver"}},
		{"cancelar_confirmacao_lancamento", `{"tipo":"receber"}`, []string{"financeiro.baixar", "financeiro.receber.ver"}},
		{"cancelar_confirmacao_lancamento", `{}`, []string{"financeiro.baixar", "financeiro.pagar.ver", "financeiro.receber.ver"}},
		{"enviar_documento_lancamento", `{"tipo":"pagar"}`, []string{pagarEditar, "financeiro.pagar.ver"}},
		{"enviar_documento_lancamento", `{"tipo":"receber"}`, []string{pagarEditar, "financeiro.receber.ver"}},
		{"enviar_documento_lancamento", `{}`, []string{pagarEditar, "financeiro.pagar.ver", "financeiro.receber.ver"}},
	} {
		t.Run(c.ferramenta+" "+c.args+" "+c.perms[0], func(t *testing.T) { confereQuePedidoExige(t, c.ferramenta, c.args, c.perms) })
	}
	// SEG-53: o campo extra aceita a permissão de qualquer módulo (só o registro diz de qual ele é).
	for _, modulo := range []string{"cadastros", "itens", "estoque", "financeiro"} {
		t.Run("excluir_campo_extra "+modulo, func(t *testing.T) {
			confereQuePedidoExige(t, "excluir_campo_extra", `{}`, []string{modulo + ".auxiliares.excluir"})
		})
	}
	t.Run("lote que emite", func(t *testing.T) {
		confereQuePedidoExige(t, "gerar_notas_em_lote", `{"emitir":true}`, []string{"fiscal.notas.criar", "vendas.vendas.ver", "fiscal.notas.emitir"})
	})
	t.Run("lote só de rascunhos", func(t *testing.T) {
		confereQuePedidoExige(t, "gerar_notas_em_lote", `{"emitir":false}`, []string{"fiscal.notas.criar", "vendas.vendas.ver"})
	})
}

// confereQuePedidoExige passa a escrita do catálogo pelo porteiro: só a chave com todas as permissões dadas chega ao serviço de aprovação.
func confereQuePedidoExige(t *testing.T, ferramenta, args string, exigidas []string) {
	t.Helper()
	b := &builder{escritas: map[string]escritaMCP{
		ferramenta: {Escrita: catalogoEscritas[ferramenta], validar: func(json.RawMessage) error { return nil }, permissao: permissaoPorArgs[ferramenta]},
	}}
	chega := func(perfis ...string) (passouDireto bool) {
		defer func() { _ = recover() }() // o serviço sem banco quebra ao tentar abrir o pedido: é a prova de que a chamada chegou nele
		// uma permissão qualquer do escopo mcp:write que não seja a da ferramenta
		p := authctx.Principal{Tipo: "chave_api", Perms: append([]string{"cadastros.auxiliares.criar"}, perfis...)}
		req := &mcp.CallToolRequest{
			Params: &mcp.CallToolParamsRaw{Name: ferramenta, Arguments: json.RawMessage(args)},
			Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{principalKey: p}}},
		}
		next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
			passouDireto = true
			return &mcp.CallToolResult{}, nil
		}
		_, _ = b.interceptar(&aprovacaomcp.Service{})(next)(context.Background(), "tools/call", req)
		return passouDireto
	}
	if !chega() {
		t.Errorf("chave sem %v deve passar direto (a ferramenta recusa), sem abrir pedido", exigidas)
	}
	for _, so := range exigidas { // cada permissão sozinha não basta (nas de uma só, é a própria)
		if len(exigidas) > 1 && !chega(so) {
			t.Errorf("chave só com %s (faltam %v) deve passar direto: o service recusaria", so, exigidas)
		}
	}
	if len(exigidas) > 1 && !chega(exigidas[1:]...) {
		t.Errorf("chave sem %s deve passar direto: o service recusaria", exigidas[0])
	}
	if chega(exigidas...) {
		t.Errorf("chave com %v deve ir ao serviço de aprovação, não passar direto", exigidas)
	}
}

// SEG-52: a permissão do lote depende de «emitir» (padrão true, como no service) e a das baixas, de «tipo»; o servidor registra a
// função na ferramenta e todas as variantes cabem nos escopos do agente (a mesma regra do QUAL-52, que só lê a do catálogo).
func TestPermissaoDoPedidoPorArgumento(t *testing.T) {
	b := construir(depsComTudo())
	f := permissaoPorArgs["gerar_notas_em_lote"]
	if f == nil {
		t.Fatal("gerar_notas_em_lote sem permissão por argumento")
	}
	for args, quer := range map[string]string{
		``:                 permLoteNotas(true),
		`{}`:               permLoteNotas(true),
		`{"emitir":null}`:  permLoteNotas(true),
		`{"emitir":true}`:  permLoteNotas(true),
		`{"emitir":"nao"}`: permLoteNotas(true),
		`{"emitir":false}`: permLoteNotas(false),
	} {
		if got := f(json.RawMessage(args)); got != quer {
			t.Errorf("args %q: permissão %q, esperava %q", args, got, quer)
		}
	}
	// o builder de produção leva a função para a escrita registrada
	for nome := range permissaoPorArgs {
		if esc, ok := b.escritas[nome]; !ok || esc.permissao == nil {
			t.Fatalf("%s: a ferramenta registrada deve levar a permissão por argumento: %+v (ok=%v)", nome, esc, ok)
		}
	}
	catalogo, escrita, leitura := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, m := range perms.Catalogo {
		for _, p := range m.Itens {
			catalogo[p.Chave] = true
		}
	}
	for _, p := range perms.Escopos["mcp:write"] {
		escrita[p] = true
	}
	for _, p := range perms.Escopos["mcp:read"] {
		leitura[p] = true
	}
	for nome, f := range permissaoPorArgs {
		for _, args := range []string{`{}`, `{"emitir":false}`, `{"tipo":"pagar"}`, `{"tipo":"receber"}`, `{"acao":"excluir"}`, `{"papel":"cliente","acao":"excluir"}`} {
			for _, falta := range faltasDaPermissaoDoPedido(nome, f(json.RawMessage(args)), catalogo, escrita, leitura) {
				t.Error(falta)
			}
		}
	}
}

// O porteiro lê PermissaoDoPedido da escrita (qualquer ferramenta): a chave sem a permissão passa direto (a ferramenta recusa) e a
// chave com ela segue para o serviço de aprovação, que abre o pedido (o pedido em si, com banco, é testado em app/marketing_test.go).
func TestInterceptarPermissaoDoPedido(t *testing.T) {
	const perm = "teste.dup239.enviar"
	b := &builder{escritas: map[string]escritaMCP{
		"ferramenta_dup239": {Escrita: aprovacaomcp.Escrita{Nome: "ferramenta_dup239", Classe: "sistema", Risco: aprovacaomcp.RiscoBaixo, Titulo: "Teste", ExigeAprovacao: true, PermissaoDoPedido: perm},
			validar: func(json.RawMessage) error { return nil }},
		"ferramenta_livre": {Escrita: aprovacaomcp.Escrita{Nome: "ferramenta_livre", Classe: "sistema", Risco: aprovacaomcp.RiscoBaixo, Titulo: "Livre", ExigeAprovacao: true},
			validar: func(json.RawMessage) error { return nil }},
	}}
	// Sem banco: quem chega ao serviço de aprovação (zerado) não volta para o next; o teste só confere por onde a chamada foi.
	chega := func(ferramenta string, perfis ...string) (passouDireto bool) {
		defer func() { _ = recover() }() // o serviço sem banco quebra ao tentar abrir o pedido: é a prova de que a chamada chegou nele
		p := authctx.Principal{Tipo: "chave_api", Perms: append(append([]string{}, perms.Escopos["mcp:write"]...), perfis...)}
		req := &mcp.CallToolRequest{
			Params: &mcp.CallToolParamsRaw{Name: ferramenta, Arguments: json.RawMessage(`{}`)},
			Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{principalKey: p}}},
		}
		next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
			passouDireto = true
			return &mcp.CallToolResult{}, nil
		}
		_, _ = b.interceptar(&aprovacaomcp.Service{})(next)(context.Background(), "tools/call", req)
		return passouDireto
	}
	if !chega("ferramenta_dup239") {
		t.Error("chave sem a permissão do pedido deve passar direto (a ferramenta recusa), sem abrir pedido")
	}
	if chega("ferramenta_dup239", perm) {
		t.Error("chave com a permissão do pedido deve ir ao serviço de aprovação, não passar direto")
	}
	if chega("ferramenta_livre") {
		t.Error("escrita sem PermissaoDoPedido deve ir ao serviço de aprovação mesmo sem permissões extras")
	}
}

// MCP-46: enviar_cotacao manda e-mail de verdade ao fornecedor e sempre espera uma pessoa; as outras escritas das cotações ficam no catálogo sem a trava.
func TestCotacoesNoCatalogoDeEscritas(t *testing.T) {
	if e, ok := catalogoEscritas["enviar_cotacao"]; !ok || !e.ExigeAprovacao {
		t.Fatalf("enviar_cotacao deve exigir aprovação: %+v", e)
	}
	for _, nome := range []string{"atualizar_cotacao", "excluir_cotacoes", "gerar_compras_da_cotacao"} {
		e, ok := catalogoEscritas[nome]
		if !ok || e.Classe != "vendas_compras" || e.ExigeAprovacao {
			t.Errorf("%s: esperava a classe vendas_compras sem a trava, achei %+v (ok=%v)", nome, e, ok)
		}
	}
}

// MCP-54: tudo que manda e-mail de verdade de uma promoção (enviar e o e-mail de teste) só roda depois de uma pessoa aprovar. O agente nunca manda
// direto: a classe em «liberar» não muda isso, a ferramenta recusa fora do canal da aprovação, e a chave sem marketing.promocoes.enviar não abre pedido.
func TestEnvioDePromocaoSoPelaFilaDeAprovacao(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
	}
	for _, nome := range []string{"enviar_promocao", "enviar_teste_promocao_email", "retomar_promocao_email", "ativar_jornada_email"} {
		t.Run(nome, func(t *testing.T) {
			e, ok := catalogoEscritas[nome]
			if !registradas[nome] || !ok {
				t.Fatalf("%s deve estar registrada (registrada=%v) e no catálogo (%v)", nome, registradas[nome], ok)
			}
			if !e.ExigeAprovacao || e.PermissaoDoPedido != "marketing.promocoes.enviar" {
				t.Fatalf("%s deve exigir aprovação com a permissão de enviar: %+v", nome, e)
			}
			b := &builder{escritas: map[string]escritaMCP{nome: {Escrita: e, validar: func(json.RawMessage) error { return nil }}}}
			chega := func(perfis ...string) (passouDireto bool) {
				defer func() { _ = recover() }() // o serviço sem banco quebra ao tentar abrir o pedido: é a prova de que a chamada chegou nele
				p := authctx.Principal{Tipo: "chave_api", Perms: perfis}
				req := &mcp.CallToolRequest{
					Params: &mcp.CallToolParamsRaw{Name: nome, Arguments: json.RawMessage(`{}`)},
					Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{principalKey: p}}},
				}
				next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
					passouDireto = true
					return &mcp.CallToolResult{}, nil
				}
				_, _ = b.interceptar(&aprovacaomcp.Service{})(next)(context.Background(), "tools/call", req)
				return passouDireto
			}
			if !chega("marketing.promocoes.ver") {
				t.Error("chave só com marketing.promocoes.ver deve passar direto (a ferramenta recusa), sem abrir pedido")
			}
			if chega("marketing.promocoes.ver", "marketing.promocoes.enviar") {
				t.Error("chave com marketing.promocoes.enviar deve ir ao serviço de aprovação: a ferramenta nunca executa direto")
			}
		})
	}
	// A ferramenta em si recusa fora do canal da aprovação (defesa em profundidade: o porteiro e o canal têm de concordar).
	for _, canal := range []string{"", "api", "mcp"} {
		ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: canal})
		var e *apperr.Error
		if err := soPelaAprovacao(ctx); !errors.As(err, &e) || e.Kind != apperr.KindForbidden {
			t.Errorf("canal %q: esperava Forbidden, deu %v", canal, err)
		}
	}
	if err := soPelaAprovacao(authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", Canal: "aprovacao"})); err != nil {
		t.Errorf("canal aprovacao deve passar: %v", err)
	}
	// Pausar e cancelar não mandam e-mail: risco médio e a regra da classe, sem a trava. Retomar põe o envio de volta na fila: trava como enviar.
	if e := catalogoEscritas["retomar_promocao_email"]; e.Risco != aprovacaomcp.RiscoMedio {
		t.Errorf("retomar_promocao_email: esperava risco médio, achei %+v", e)
	}
	for _, nome := range []string{"pausar_promocao_email", "cancelar_promocao_email"} {
		if e := catalogoEscritas[nome]; e.Risco != aprovacaomcp.RiscoMedio || e.ExigeAprovacao {
			t.Errorf("%s: esperava risco médio sem a trava, achei %+v", nome, e)
		}
	}
}

// chegaDireto diz se a chamada da escrita por uma chave com estes perfis passa direto pelo porteiro (a ferramenta decide) em vez de abrir o pedido na fila.
func chegaDireto(nome string, perfis ...string) (passouDireto bool) {
	e := catalogoEscritas[nome]
	b := &builder{escritas: map[string]escritaMCP{nome: {Escrita: e, validar: func(json.RawMessage) error { return nil }}}}
	defer func() { _ = recover() }() // o serviço sem banco quebra ao tentar abrir o pedido: é a prova de que a chamada chegou nele
	p := authctx.Principal{Tipo: "chave_api", Perms: perfis}
	req := &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{Name: nome, Arguments: json.RawMessage(`{}`)},
		Extra:  &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Extra: map[string]any{principalKey: p}}},
	}
	next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
		passouDireto = true
		return &mcp.CallToolResult{}, nil
	}
	_, _ = b.interceptar(&aprovacaomcp.Service{})(next)(context.Background(), "tools/call", req)
	return passouDireto
}

// MCP-55: o Pix da cobrança manda e-mail de verdade ao cliente: o agente nunca manda direto. A chave com a permissão cai na fila de aprovação, a
// ferramenta recusa fora do canal da aprovação, e a chave só de leitura não abre pedido de cancelar (passa direto e a ferramenta recusa).
func TestPixDaCobrancaSoPelaFilaDeAprovacaoEFinanceiroPorOperacao(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
	}
	chega := chegaDireto
	const pix = "enviar_pix_conta_a_receber"
	e, ok := catalogoEscritas[pix]
	if !registradas[pix] || !ok || !e.ExigeAprovacao {
		t.Fatalf("%s deve estar registrada (%v), no catálogo (%v) e exigir aprovação: %+v", pix, registradas[pix], ok, e)
	}
	if !chega(pix, "financeiro.receber.ver") {
		t.Error("a chave só com ver contas a receber deve passar direto (a ferramenta recusa), sem abrir pedido")
	}
	if !chega(pix, "financeiro.receber.ver", "financeiro.pagar.editar") {
		t.Error("editar contas a pagar não abre pedido de Pix de conta a receber: deve passar direto para a ferramenta recusar")
	}
	if chega(pix, "financeiro.receber.ver", "financeiro.receber.cobrar") {
		t.Error("a chave com a permissão deve ir ao serviço de aprovação: o Pix nunca executa direto")
	}
	// A ferramenta em si recusa fora do canal da aprovação (defesa em profundidade: o porteiro e o canal têm de concordar).
	for _, canal := range []string{"", "api", "mcp"} {
		ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: canal})
		var ae *apperr.Error
		if err := soPelaAprovacao(ctx); !errors.As(err, &ae) || ae.Kind != apperr.KindForbidden {
			t.Errorf("canal %q: esperava Forbidden, deu %v", canal, err)
		}
	}
	// Cancelar é risco alto e a chave só de leitura não abre pedido: passa direto e a ferramenta recusa. Com editar, o pedido vai à fila.
	for _, nome := range []string{"cancelar_lancamento", "excluir_lancamentos"} {
		if !registradas[nome] || catalogoEscritas[nome].Risco != aprovacaomcp.RiscoAlto {
			t.Errorf("%s deve estar registrada e ser de risco alto: %+v", nome, catalogoEscritas[nome])
		}
	}
	if !chega("cancelar_lancamento", "financeiro.pagar.ver") {
		t.Error("a chave só com financeiro.pagar.ver não abre pedido de cancelar: deve passar direto para a ferramenta recusar")
	}
	// sem «tipo», o pedido exige os dois lados (SEG-53)
	if chega("cancelar_lancamento", "financeiro.pagar.ver", "financeiro.pagar.editar", "financeiro.receber.ver") {
		t.Error("a chave com financeiro.pagar.editar abre o pedido de cancelar na fila de aprovação")
	}
	// As seis operações de importação e a exclusão do cheque ficam fora; as demais têm ferramenta (a paridade por operação confere o resto).
	for _, fora := range []string{"excluir_cheque", "iniciar_importacao_contas_a_pagar", "modelo_importacao_contas_a_receber"} {
		if registradas[fora] {
			t.Errorf("%s é exceção aceita (arquivo ou ato fora do escopo da chave) e não pode virar ferramenta", fora)
		}
	}
}

// MCP-56: excluir um produto ou serviço e desfazer um reajuste de preços não voltam: o agente nunca executa direto. A chave com a permissão cai na fila de
// aprovação (mesmo com a classe liberada), a que só lê não abre pedido (passa direto e a ferramenta recusa) e a ferramenta recusa fora do canal da aprovação.
// Importar planilha, enviar foto e exportar em arquivo não viram ferramenta.
func TestItensExcluirEDesfazerReajusteSoPelaFilaDeAprovacao(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
	}
	casos := []struct{ nome, perm string }{
		{"excluir_produto", "itens.produtos.excluir"}, {"excluir_servico", "itens.servicos.excluir"},
		{"desfazer_reajuste_preco", "itens.produtos.editar"}, {"ajustar_precos_em_massa", "itens.produtos.editar"},
	}
	for _, c := range casos {
		e, ok := catalogoEscritas[c.nome]
		if !registradas[c.nome] || !ok || !e.ExigeAprovacao || e.PermissaoDoPedido != c.perm {
			t.Errorf("%s deve estar registrada (%v), no catálogo (%v), exigir aprovação e pedir %q: %+v", c.nome, registradas[c.nome], ok, c.perm, e)
		}
		if c.nome != "ajustar_precos_em_massa" && e.Risco != aprovacaomcp.RiscoAlto {
			t.Errorf("%s deve ser de risco alto: %q", c.nome, e.Risco)
		}
		ver := "itens.produtos.ver"
		if c.nome == "excluir_servico" {
			ver = "itens.servicos.ver"
		}
		if !chegaDireto(c.nome, ver) {
			t.Errorf("%s: a chave só com ver não abre pedido: deve passar direto para a ferramenta recusar", c.nome)
		}
		if chegaDireto(c.nome, ver, c.perm) {
			t.Errorf("%s: a chave com %s deve ir ao serviço de aprovação: nunca executa direto", c.nome, c.perm)
		}
	}
	// A ferramenta recusa fora do canal da aprovação (defesa em profundidade: o porteiro e o canal têm de concordar).
	for _, canal := range []string{"", "api", "mcp"} {
		ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: canal})
		var ae *apperr.Error
		if err := soPelaAprovacao(ctx); !errors.As(err, &ae) || ae.Kind != apperr.KindForbidden {
			t.Errorf("canal %q: esperava Forbidden, deu %v", canal, err)
		}
	}
	for _, fora := range []string{"iniciar_importacao_produtos", "modelo_importacao_servicos", "enviar_foto_produto", "exportar_produtos", "exportar_previa_reajuste_precos"} {
		if registradas[fora] {
			t.Errorf("%s é exceção aceita (arquivo) e não pode virar ferramenta", fora)
		}
	}
}

// MCP-56: itens.produtos.excluir e itens.servicos.excluir entraram em mcp:write; a exclusão em massa de itens não pode rodar direto (classe «liberar»).
func TestAcaoEmMassaDeItensExcluirSoPelaFila(t *testing.T) {
	for _, nome := range []string{"acao_em_massa_produtos", "acao_em_massa_servicos"} {
		esc := escritaMCP{Escrita: catalogoEscritas[nome], risco: riscoPorArgs[nome]}
		if x := esc.dosArgumentos(json.RawMessage(`{"ids":[],"acao":"excluir"}`)); !x.ExigeAprovacao || x.Risco != aprovacaomcp.RiscoAlto {
			t.Errorf("%s com excluir deve exigir aprovação e ser de risco alto: %+v", nome, x)
		}
		if x := esc.dosArgumentos(json.RawMessage(`{"ids":[],"acao":"inativar"}`)); x.ExigeAprovacao || x.Risco != aprovacaomcp.RiscoMedio {
			t.Errorf("%s com inativar segue a regra da classe (risco médio): %+v", nome, x)
		}
	}
	// acao_em_massa_cadastros não mudou: o escopo dele já existia.
	if (escritaMCP{Escrita: catalogoEscritas["acao_em_massa_cadastros"], risco: riscoPorArgs["acao_em_massa_cadastros"]}).dosArgumentos(json.RawMessage(`{"acao":"excluir"}`)).ExigeAprovacao {
		t.Error("acao_em_massa_cadastros não faz parte desta trava")
	}
}

// MCP-57: mandar mensagem ao cliente, excluir ou agrupar documento (apaga os originais), emitir ou cancelar vale, mexer nas metas e desfazer o fechamento de comissões
// nunca executam direto para o agente: a chave com a permissão cai na fila de aprovação (mesmo com a classe liberada), a que só lê não abre pedido (passa direto e a
// ferramenta recusa) e a ferramenta recusa fora do canal da aprovação. Assinatura presencial e impressão não viram ferramenta.
func TestVendasPedidosSoPelaFilaDeAprovacao(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	execs := map[string]func(context.Context, json.RawMessage) (any, error){}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
		execs[d.Tool.Name] = d.Run
	}
	casos := []struct{ nome, perm, risco string }{
		{"excluir_pedidos", "vendas.vendas.excluir", aprovacaomcp.RiscoAlto},
		{"agrupar_orcamentos", "vendas.orcamentos.criar", aprovacaomcp.RiscoMedio}, // o service pede criar e excluir: só com as duas passa o pedido
		{"agrupar_vendas", "vendas.vendas.criar", aprovacaomcp.RiscoMedio},
		{"enviar_pedidos", "vendas.vendas.editar", aprovacaomcp.RiscoMedio},
		{"enviar_pedidos_para_assinatura", "vendas.vendas.editar", aprovacaomcp.RiscoAlto},
		{"criar_vale_compra", "vendas.vales.criar", aprovacaomcp.RiscoAlto},
		{"cancelar_vale_compra", "vendas.vales.editar", aprovacaomcp.RiscoAlto},
		{"criar_meta_venda", "vendas.metas.editar", aprovacaomcp.RiscoMedio}, {"atualizar_meta_venda", "vendas.metas.editar", aprovacaomcp.RiscoMedio},
		{"excluir_meta_venda", "vendas.metas.editar", aprovacaomcp.RiscoMedio}, {"copiar_metas_venda", "vendas.metas.editar", aprovacaomcp.RiscoMedio},
		{"desfazer_fechamento_comissoes", "", aprovacaomcp.RiscoAlto}, // sem permissão do pedido (o service pede financeiro.pagar.editar, fora do escopo): qualquer chave com mcp:write pede
	}
	for _, c := range casos {
		e, ok := catalogoEscritas[c.nome]
		if !registradas[c.nome] || !ok || !e.ExigeAprovacao || e.Risco != c.risco {
			t.Errorf("%s deve estar registrada (%v), no catálogo (%v), exigir aprovação e ter risco %s: %+v", c.nome, registradas[c.nome], ok, c.risco, e)
		}
		const ver = "vendas.vendas.ver"
		if !chegaDireto(c.nome, ver) {
			t.Errorf("%s: a chave só com ver não abre pedido: deve passar direto para a ferramenta recusar", c.nome)
		}
		if c.perm == "" {
			c.perm = "vendas.vendas.editar" // uma permissão qualquer do escopo mcp:write
		}
		if c.nome == "agrupar_orcamentos" {
			if !chegaDireto(c.nome, c.perm) {
				t.Errorf("%s: só criar (sem excluir) não abre pedido", c.nome)
			}
			if chegaDireto(c.nome, c.perm, "vendas.orcamentos.excluir") {
				t.Errorf("%s: com criar e excluir deve ir ao serviço de aprovação", c.nome)
			}
		} else if c.nome == "agrupar_vendas" {
			if !chegaDireto(c.nome, c.perm) {
				t.Errorf("%s: só criar (sem excluir) não abre pedido", c.nome)
			}
			if chegaDireto(c.nome, c.perm, "vendas.vendas.excluir") {
				t.Errorf("%s: com criar e excluir deve ir ao serviço de aprovação", c.nome)
			}
		} else if chegaDireto(c.nome, ver, c.perm) {
			t.Errorf("%s: a chave com %s deve ir ao serviço de aprovação: nunca executa direto", c.nome, c.perm)
		}
		// Fora do canal da aprovação a própria ferramenta recusa, antes de olhar os argumentos.
		for _, canal := range []string{"", "api", "mcp"} {
			ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: canal})
			if _, err := execs[c.nome](ctx, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "aprovação humana") {
				t.Errorf("%s no canal %q deve recusar por exigir aprovação humana: %v", c.nome, canal, err)
			}
		}
	}
	// A chave só com «criar orçamentos» ou «editar orçamentos» (sem excluir) não abre o pedido de excluir.
	if !chegaDireto("excluir_pedidos", "vendas.orcamentos.editar") {
		t.Error("excluir_pedidos: a chave sem excluir não abre pedido")
	}
	// A permissão do pedido de enviar vale para as duas etapas («a|b»): quem edita só orçamentos abre o pedido, e o service confere a etapa de verdade na hora de executar.
	if chegaDireto("enviar_pedidos", "vendas.orcamentos.editar") {
		t.Error("enviar_pedidos: a chave com editar orçamentos deve ir ao serviço de aprovação")
	}
	// Argumento inválido é recusado antes de abrir o pedido.
	for nome, in := range map[string]any{
		"excluir_pedidos": PedidosEtapaIDsIn{Etapa: "compra", IDs: []string{"a"}}, "enviar_pedidos": EnviarPedidosIn{Etapa: "venda", IDs: []string{"00000000-0000-0000-0000-000000000001"}, Canal: "sms"},
	} {
		raw, _ := json.Marshal(in)
		if err := validacaoExtra[nome](raw); err == nil {
			t.Errorf("%s com argumento inválido (%s) não pode abrir pedido", nome, raw)
		}
	}
	// Anotar e copiar seguem a classe (risco baixo e médio), e as exceções (arquivo e ato presencial) não viram ferramenta.
	for nome, risco := range map[string]string{"anotar_pedido": aprovacaomcp.RiscoBaixo, "registrar_motivo_perda_orcamento": aprovacaomcp.RiscoBaixo, "copiar_pedido": aprovacaomcp.RiscoMedio, "restaurar_revisao_orcamento": aprovacaomcp.RiscoMedio} {
		if e, ok := catalogoEscritas[nome]; !registradas[nome] || !ok || e.ExigeAprovacao || e.Risco != risco {
			t.Errorf("%s deve seguir a classe (risco %s) sem exigir aprovação: %+v", nome, risco, e)
		}
	}
	for _, fora := range []string{"assinar_presencial_orcamento", "assinar_presencial_venda", "imagem_assinatura_orcamento", "imagem_assinatura_venda", "imprimir_orcamento", "imprimir_venda"} {
		if registradas[fora] {
			t.Errorf("%s é exceção aceita (binário e ato presencial) e não pode virar ferramenta", fora)
		}
	}
	// As mensagens saem só pelo envio: nenhuma ferramenta de leitura nova manda coisa alguma.
	for _, leitura := range []string{"listar_envios_pedido", "eventos_pedido", "listar_anotacoes_pedido"} {
		if _, ok := catalogoEscritas[leitura]; ok {
			t.Errorf("%s só lê e não pode estar no catálogo de escritas", leitura)
		}
	}
}

// MCP-59: excluir o extrato importado e desfazer a conciliação de uma linha estornam baixas e apagam histórico de dinheiro: risco alto e só pela fila de aprovação,
// mesmo com a classe em «liberar» (ExigeAprovacao). A chave sem financeiro.baixar não abre o pedido (passa direto e o service recusa); com ela, o pedido vai à fila.
// Cancelar e protestar boleto, a remessa e o retorno entram pela fila no MCP-61 (TestBoletosSoPelaFilaDeAprovacao); a credencial do banco nunca vira ferramenta.
func TestBancosDinheiroSoPelaFilaDeAprovacaoEFicaForaOQueNaoCabe(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
	}
	for _, nome := range []string{"excluir_extrato_bancario", "desfazer_linha_extrato"} {
		e, ok := catalogoEscritas[nome]
		if !registradas[nome] || !ok || !e.ExigeAprovacao || e.Risco != aprovacaomcp.RiscoAlto {
			t.Errorf("%s deve estar registrada (%v), no catálogo (%v), ser de risco alto e exigir aprovação: %+v", nome, registradas[nome], ok, e)
		}
		if !chegaDireto(nome, "financeiro.receber.ver") {
			t.Errorf("%s: a chave sem financeiro.baixar não abre pedido: deve passar direto para a ferramenta recusar", nome)
		}
		if chegaDireto(nome, "financeiro.receber.ver", "financeiro.baixar") {
			t.Errorf("%s: a chave com financeiro.baixar abre o pedido na fila de aprovação: nunca executa direto", nome)
		}
	}
	// Dinheiro que entra ou sai pela conciliação (risco médio) segue a classe e a permissão do service.
	for _, nome := range []string{"conciliar_linha_extrato", "criar_lancamento_linha_extrato", "dividir_linha_extrato", "consultar_pix_banco_api", "consultar_link_pagamento"} {
		if !registradas[nome] || catalogoEscritas[nome].Risco != aprovacaomcp.RiscoMedio || catalogoEscritas[nome].ExigeAprovacao {
			t.Errorf("%s deve estar registrada, ser de risco médio e seguir a classe: %+v", nome, catalogoEscritas[nome])
		}
	}
	if !chegaDireto("criar_lancamento_linha_extrato", "financeiro.baixar") {
		t.Error("criar o lançamento da linha pede também criar do lado da linha: só com financeiro.baixar a chave não abre pedido")
	}
	if !chegaDireto("criar_lancamento_linha_extrato", "financeiro.baixar", "financeiro.receber.criar") {
		t.Error("criar o lançamento da linha pede também ver o lado da linha (SEG-51): sem o «ver» a chave não abre pedido")
	}
	if chegaDireto("criar_lancamento_linha_extrato", "financeiro.baixar", "financeiro.receber.ver", "financeiro.receber.criar") {
		t.Error("com financeiro.baixar, ver e criar contas a receber o pedido de criar o lançamento da linha vai à fila")
	}
	// Exceções aceitas: nada disto vira ferramenta (credencial, arquivo, aviso de entrada e permissão que a chave nunca teria).
	for _, fora := range []string{"salvar_conexao_banco_api", "remover_conexao_banco_api", "registrar_webhook_banco_api", "testar_conexao_banco_api", "salvar_config_mercado_pago", "sincronizar_repasses_mercado_pago",
		"arquivo_remessa_boleto", "pdf_boleto_banco_api", "importar_retorno_boleto"} {
		if registradas[fora] {
			t.Errorf("%s é exceção aceita (credencial, arquivo ou permissão fora do escopo mcp:write) e não pode virar ferramenta sem rever o motivo", fora)
		}
	}
}

// MCP-61: os boletos que o MCP-59 deixou fora entram pela fila de aprovação (financeiro.boletos.criar, editar, exportar e importar passam a mcp:write). Emitir, cancelar,
// protestar, conferir a emissão, gerar a remessa e aplicar ou descartar o retorno são risco alto e nunca rodam direto; a chave sem a permissão do service não abre pedido
// (passa direto e a ferramenta recusa), e com ela o pedido vai à fila. Importar o arquivo de retorno e baixar o arquivo da remessa ou o PDF seguem fora (o MCP não entrega arquivo).
func TestBoletosSoPelaFilaDeAprovacao(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
	}
	casos := []struct {
		nome  string
		falta []string // a chave com estas (e só estas) passa direto
		abre  []string // a chave com estas abre o pedido
	}{
		{"emitir_boleto_inter", []string{"financeiro.boletos.ver", "financeiro.receber.criar"}, []string{"financeiro.boletos.criar"}},
		{"emitir_boleto_sicredi", []string{"financeiro.boletos.editar"}, []string{"financeiro.boletos.criar"}},
		{"cancelar_boleto", []string{"financeiro.boletos.ver", "financeiro.boletos.criar"}, []string{"financeiro.boletos.editar"}},
		{"protestar_boleto", []string{"financeiro.boletos.ver"}, []string{"financeiro.boletos.editar"}},
		{"conferir_emissao_boleto_banco_api", []string{"financeiro.boletos.ver"}, []string{"financeiro.boletos.editar"}},
		{"gerar_remessa_boleto", []string{"financeiro.boletos.ver", "financeiro.boletos.editar"}, []string{"financeiro.boletos.exportar"}},
		{"descartar_retorno_boleto", []string{"financeiro.boletos.ver", "financeiro.baixar"}, []string{"financeiro.boletos.importar"}},
		{"aplicar_retorno_boleto", []string{"financeiro.boletos.importar"}, []string{"financeiro.boletos.importar", "financeiro.baixar"}}, // o service pede as duas
		{"desfazer_lote_conciliacao", []string{"financeiro.receber.ver"}, []string{"financeiro.baixar", "financeiro.receber.ver"}},        // exigirExtrato: baixar e ver (SEG-51); só pela fila
	}
	for _, c := range casos {
		e, ok := catalogoEscritas[c.nome]
		if !registradas[c.nome] || !ok || !e.ExigeAprovacao || e.Risco != aprovacaomcp.RiscoAlto {
			t.Errorf("%s deve estar registrada (%v), no catálogo (%v), ser de risco alto e exigir aprovação: %+v", c.nome, registradas[c.nome], ok, e)
		}
		if !chegaDireto(c.nome, c.falta...) {
			t.Errorf("%s: a chave só com %v não abre pedido: deve passar direto para a ferramenta recusar", c.nome, c.falta)
		}
		if chegaDireto(c.nome, c.abre...) {
			t.Errorf("%s: a chave com %v abre o pedido na fila de aprovação: nunca executa direto", c.nome, c.abre)
		}
	}
	// As duas de conciliação que seguem a classe: a chave sem financeiro.baixar ou sem ver contas não abre pedido.
	for _, nome := range []string{"salvar_regra_conciliacao", "conciliar_lote_extrato"} {
		if !chegaDireto(nome, "financeiro.receber.ver") {
			t.Errorf("%s: a chave sem financeiro.baixar não abre pedido: deve passar direto para a ferramenta recusar", nome)
		}
		if !chegaDireto(nome, "financeiro.baixar") {
			t.Errorf("%s: a chave sem ver contas a pagar ou a receber não abre pedido (SEG-51)", nome)
		}
		if chegaDireto(nome, "financeiro.baixar", "financeiro.receber.ver") {
			t.Errorf("%s: a chave com financeiro.baixar e o «ver» abre o pedido", nome)
		}
	}
	// As permissões que as ferramentas pedem cabem no escopo mcp:write (QUAL-52): sem elas a chave nunca teria o que o service confere.
	escopo := map[string]bool{}
	for _, p := range perms.Escopos["mcp:write"] {
		escopo[p] = true
	}
	for _, p := range []string{"financeiro.boletos.criar", "financeiro.boletos.editar", "financeiro.boletos.exportar", "financeiro.boletos.importar", "financeiro.baixar"} {
		if !escopo[p] {
			t.Errorf("mcp:write deve levar %s (as ferramentas de boleto a exigem)", p)
		}
	}
	// Sem a fila de aprovação nenhuma das novas existe: só a pessoa, pela tela.
	semFilaDeps := depsComTudo()
	semFilaDeps.AprovacaoMCP = nil
	_, semFila := Build(semFilaDeps)
	for _, d := range semFila {
		for _, c := range casos[2:] {
			if d.Tool.Name == c.nome {
				t.Errorf("%s só existe quando há fila de aprovação", c.nome)
			}
		}
	}
}

// MCP-46: o filtro de tipo de ver_compra aceita produto, servico e vazio; qualquer outro valor é erro (o service o ignoraria e mostraria qualquer compra).
func TestTipoCompraFiltro(t *testing.T) {
	for _, ok := range []string{"", "produto", "servico"} {
		if got, err := tipoCompraFiltro(ok); err != nil || got != ok {
			t.Errorf("tipo %q: esperava passar, deu %q / %v", ok, got, err)
		}
	}
	if _, err := tipoCompraFiltro("servicos"); err == nil {
		t.Error("tipo inválido deve dar erro")
	}
}

// SEG-47: gerar_codigo_item gasta um número da sequência da empresa. A chave sem criar/editar item não abre pedido (passa direto e a ferramenta
// devolve o 403 do service); com uma das quatro permissões, a ferramenta segue a regra da classe como antes.
func TestGerarCodigoItemSemPermissaoNaoAbrePedido(t *testing.T) {
	e := catalogoEscritas["gerar_codigo_item"]
	if e.PermissaoDoPedido != itens.PermGerarCodigo() || e.ExigeAprovacao {
		t.Fatalf("gerar_codigo_item deve pedir %q sem exigir aprovação: %+v", itens.PermGerarCodigo(), e)
	}
	com := func(perm string) bool {
		return !semPermissaoDoPedido(authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Perms: []string{perm}}), e)
	}
	for _, p := range []string{"itens.produtos.ver", "itens.servicos.ver", "itens.produtos.excluir"} {
		if com(p) {
			t.Errorf("a chave só com %s não pode abrir pedido de gerar_codigo_item", p)
		}
	}
	for _, p := range []string{"itens.produtos.criar", "itens.produtos.editar", "itens.servicos.criar", "itens.servicos.editar"} {
		if !com(p) {
			t.Errorf("a chave com %s deve poder pedir gerar_codigo_item", p)
		}
	}
}

// MCP-58: conciliar o repasse de um pedido de canal (dá baixa em conta a receber) e o lote de anúncios que PAUSA nunca executam direto para o agente: a chave
// com as permissões cai na fila de aprovação (mesmo com a classe liberada), a que só tem uma metade não abre pedido (passa direto e a ferramenta recusa) e a
// ferramenta recusa fora do canal da aprovação. Estoque, preço e retomar do lote seguem a classe. OAuth, webhook, desconectar, arquivos, as três configurações
// da conta e a LGPD não viram ferramenta.
func TestCanaisConciliarELotePausarSoPelaFilaDeAprovacao(t *testing.T) {
	_, defs := Build(depsComTudo())
	registradas := map[string]bool{}
	execs := map[string]func(context.Context, json.RawMessage) (any, error){}
	for _, d := range defs {
		registradas[d.Tool.Name] = true
		execs[d.Tool.Name] = d.Run
	}

	// conciliar_repasse_canal: sempre espera uma pessoa, risco alto.
	e, ok := catalogoEscritas["conciliar_repasse_canal"]
	if !registradas["conciliar_repasse_canal"] || !ok || !e.ExigeAprovacao || e.Risco != aprovacaomcp.RiscoAlto {
		t.Fatalf("conciliar_repasse_canal deve estar registrada (%v), no catálogo (%v), exigir aprovação e ser de risco alto: %+v", registradas["conciliar_repasse_canal"], ok, e)
	}
	if !chegaDireto("conciliar_repasse_canal", "canais.repasses.ver", "canais.repasses.conciliar") {
		t.Error("conciliar_repasse_canal: sem financeiro.baixar não abre pedido")
	}
	if !chegaDireto("conciliar_repasse_canal", "canais.repasses.ver", "financeiro.baixar") {
		t.Error("conciliar_repasse_canal: sem canais.repasses.conciliar não abre pedido")
	}
	if !chegaDireto("conciliar_repasse_canal", "canais.repasses.ver") {
		t.Error("conciliar_repasse_canal: a chave só com ver os repasses não abre pedido (passa direto e a ferramenta recusa)")
	}
	if !chegaDireto("conciliar_repasse_canal", "canais.repasses.conciliar", "financeiro.baixar") {
		t.Error("conciliar_repasse_canal: sem ver contas a receber não abre pedido (SEG-51)")
	}
	if chegaDireto("conciliar_repasse_canal", "canais.repasses.conciliar", "financeiro.baixar", "financeiro.receber.ver") {
		t.Error("conciliar_repasse_canal: a chave com as três permissões deve ir ao serviço de aprovação: nunca executa direto")
	}
	for _, canal := range []string{"", "api", "mcp"} {
		ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: canal})
		if _, err := execs["conciliar_repasse_canal"](ctx, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "aprovação humana") {
			t.Errorf("conciliar_repasse_canal no canal %q deve recusar por exigir aprovação humana: %v", canal, err)
		}
	}

	// lote_anuncios_canais: pausar é risco alto e sempre espera uma pessoa; as outras ações seguem a classe (risco médio).
	esc := escritaMCP{Escrita: catalogoEscritas["lote_anuncios_canais"], risco: riscoPorArgs["lote_anuncios_canais"]}
	if !registradas["lote_anuncios_canais"] || esc.Nome == "" {
		t.Fatal("lote_anuncios_canais deve estar registrada e no catálogo")
	}
	if x := esc.dosArgumentos(json.RawMessage(`{"anuncio_ids":[],"acao":"pausar"}`)); !x.ExigeAprovacao || x.Risco != aprovacaomcp.RiscoAlto {
		t.Errorf("lote com pausar deve exigir aprovação e ser de risco alto: %+v", x)
	}
	for _, acao := range []string{"estoque", "preco", "retomar"} {
		if x := esc.dosArgumentos(json.RawMessage(`{"anuncio_ids":[],"acao":"` + acao + `"}`)); x.ExigeAprovacao || x.Risco != aprovacaomcp.RiscoMedio {
			t.Errorf("lote com %s segue a regra da classe (risco médio): %+v", acao, x)
		}
	}
	// A ferramenta recusa o pausar fora do canal da aprovação, antes de olhar os ids; ação inválida é recusada antes de abrir o pedido.
	for _, canal := range []string{"", "api", "mcp"} {
		ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Canal: canal})
		if _, err := execs["lote_anuncios_canais"](ctx, json.RawMessage(`{"anuncio_ids":[],"acao":"pausar"}`)); err == nil || !strings.Contains(err.Error(), "aprovação humana") {
			t.Errorf("lote_anuncios_canais pausar no canal %q deve recusar por exigir aprovação humana: %v", canal, err)
		}
	}
	for _, in := range []string{`{"anuncio_ids":[],"acao":"pausar"}`, `{"anuncio_ids":["a"],"acao":"excluir"}`} {
		if err := validacaoExtra["lote_anuncios_canais"](json.RawMessage(in)); err == nil {
			t.Errorf("lote_anuncios_canais com argumento inválido (%s) não pode abrir pedido", in)
		}
	}

	// As ferramentas que mandam algo ao comprador ou ao canal continuam só pela fila, e o resto das novas segue a classe.
	for _, nome := range []string{"enviar_mensagem_canal", "responder_pergunta_canal", "publicar_anuncio_canal", "enviar_nfe_ao_canal"} {
		if !catalogoEscritas[nome].ExigeAprovacao {
			t.Errorf("%s deve continuar exigindo aprovação", nome)
		}
	}
	for nome, risco := range map[string]string{"pausar_anuncio_canal": aprovacaomcp.RiscoMedio, "salvar_regras_anuncio_canal": aprovacaomcp.RiscoMedio, "importar_anuncios_canais": aprovacaomcp.RiscoMedio,
		"importar_liberacoes_canais": aprovacaomcp.RiscoMedio, "excluir_resposta_rapida_canal": aprovacaomcp.RiscoMedio, "sincronizar_conta_canal": aprovacaomcp.RiscoBaixo,
		"marcar_conversa_canal_lida": aprovacaomcp.RiscoBaixo, "salvar_resposta_rapida_canal": aprovacaomcp.RiscoBaixo} {
		if e, ok := catalogoEscritas[nome]; !registradas[nome] || !ok || e.ExigeAprovacao || e.Risco != risco {
			t.Errorf("%s deve seguir a classe (risco %s) sem exigir aprovação: %+v", nome, risco, e)
		}
	}
	// Exceções aceitas (credencial, binário, canais.configurar fora do escopo e LGPD): não viram ferramenta. As leituras novas não entram no catálogo de escritas.
	for _, fora := range []string{"iniciar_conexao_canal", "retorno_oauth_canal", "receber_aviso_canal", "desconectar_conta_canal", "baixar_etiquetas_canais", "lista_separacao_pdf_canais",
		"salvar_config_conta_canal", "salvar_config_pedidos_canal", "salvar_config_tarifas_canal", "listar_privacidade_canais", "obter_privacidade_canal", "entregar_privacidade_canal"} {
		if registradas[fora] {
			t.Errorf("%s é exceção aceita e não pode virar ferramenta", fora)
		}
	}
	for _, leitura := range []string{"ver_anuncio_canal", "listar_canais_disponiveis", "ver_conta_canal", "ver_config_conta_canal", "ver_pedido_canal", "resumo_perguntas_canais", "listar_publicacoes_canais", "ver_repasse_canal"} {
		if !registradas[leitura] {
			t.Errorf("%s deveria existir (MCP-58)", leitura)
		}
		if _, ok := catalogoEscritas[leitura]; ok {
			t.Errorf("%s só lê e não pode estar no catálogo de escritas", leitura)
		}
	}
}

// MCP-58: as escritas de Canais que seguem a regra da classe só abrem pedido para a chave que tem a permissão do service: sem ela a chamada passa direto e a
// ferramenta recusa (nenhum pedido nasce para a pessoa aprovar o que a chave não poderia fazer).
func TestCanaisEscritasSemPermissaoDoServiceNaoAbremPedido(t *testing.T) {
	for _, nome := range []string{"pausar_anuncio_canal", "salvar_regras_anuncio_canal", "lote_anuncios_canais", "importar_anuncios_canais", "sincronizar_conta_canal",
		"salvar_resposta_rapida_canal", "excluir_resposta_rapida_canal", "importar_liberacoes_canais"} {
		if catalogoEscritas[nome].PermissaoDoPedido == "" {
			t.Errorf("%s deve declarar a permissão do pedido (a que o service confere)", nome)
		}
		// uma permissão qualquer do escopo mcp:write que não seja a do service
		if !chegaDireto(nome, "cadastros.auxiliares.criar") {
			t.Errorf("%s: a chave sem a permissão do service não pode abrir pedido (deve passar direto para a ferramenta recusar)", nome)
		}
	}
	// importar_liberacoes_canais pede as duas partes: conciliar e dar baixa.
	if !chegaDireto("importar_liberacoes_canais", "canais.repasses.conciliar") {
		t.Error("importar_liberacoes_canais: sem financeiro.baixar não abre pedido")
	}
	if !chegaDireto("importar_liberacoes_canais", "financeiro.baixar") {
		t.Error("importar_liberacoes_canais: sem canais.repasses.conciliar não abre pedido")
	}
}

// SEG-51: passada direto pelo porteiro, a chave sem o «ver» é recusada na hora pelo service (403 antes de qualquer leitura do banco: o service
// vazio não tem banco), então não fica pedido nenhum e nada é gravado.
func TestNotaDeOrigemSemVerRecusaNaHora(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", Perms: []string{"fiscal.notas.criar"}})
	svc := &notas.Service{}
	_, deVenda := svc.GerarDeVenda(ctx, notas.NFe, uuid.New())
	_, deTransferencia := svc.GerarDeTransferencia(ctx, uuid.New())
	for nome, err := range map[string]error{"gerar_nota_fiscal_de_venda": deVenda, "gerar_nfe_de_transferencia": deTransferencia} {
		if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindForbidden {
			t.Errorf("%s sem o «ver»: esperava 403, veio %v", nome, err)
		}
	}
}

// MCP-65: criar atividade de serviço abre pedido com «criar» OU «editar» dos auxiliares fiscais (o service aceita as duas); alterar e excluir, só com «editar».
func TestCriarAtividadeServicoAceitaCriarOuEditar(t *testing.T) {
	for _, perm := range []string{"fiscal.auxiliares.criar", "fiscal.auxiliares.editar"} {
		t.Run("criar com "+perm, func(t *testing.T) { confereQuePedidoExige(t, "criar_atividade_servico", `{}`, []string{perm}) })
	}
	for _, f := range []string{"atualizar_atividade_servico", "excluir_atividade_servico"} {
		if got := catalogoEscritas[f].PermissaoDoPedido; got != "fiscal.auxiliares.editar" {
			t.Errorf("%s: permissão do pedido = %q, esperava só fiscal.auxiliares.editar", f, got)
		}
	}
}
