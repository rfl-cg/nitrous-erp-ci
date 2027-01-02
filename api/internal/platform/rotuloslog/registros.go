package rotuloslog

import "strings"

// Os nomes, em português, dos códigos que a central de registros e o registro do console mostram e que não são do audit_log.
// Fonte única: a tela recebe o nome da API. Código novo sem nome reprova os testes de internal/registros.

// Console são as ações do dono gravadas em plataforma_auditoria.
var Console = map[string]string{
	"console.entrada": "Entrada no console", "console.ler": "Tela aberta",
	"equipe_console.incluir": "Pessoa incluída na equipe do console", "equipe_console.papel": "Papel alterado na equipe do console", "equipe_console.remover": "Pessoa removida da equipe do console",
	"empresa.criar": "Empresa criada", "empresa.ativar": "Empresa ativada", "empresa.estender_teste": "Teste estendido", "empresa.mudar_plano": "Plano alterado",
	"empresa.suspender": "Empresa suspensa", "empresa.reativar": "Empresa reativada", "empresa.reenviar_convite": "Convite reenviado",
	"empresa.suporte_abrir": "Acesso de suporte aberto", "empresa.suporte_sair": "Acesso de suporte encerrado",
	"protecao.bloquear": "Endereço bloqueado", "protecao.desbloquear": "Bloqueio de endereço removido", "protecao.somente_leitura_ligar": "Somente leitura de emergência ativada", "protecao.somente_leitura_desligar": "Somente leitura de emergência desativada", "protecao.sessoes_encerrar": "Sessões encerradas",
	"prazo.criar": "Prazo registrado", "prazo.alterar": "Prazo alterado", "prazo.concluir": "Prazo concluído", "prazo.excluir": "Prazo excluído", "termos.publicar": "Termos publicados", "termos.retirar": "Termos retirados",
	"config.vencimentos": "Vencimentos informados", "banco.pedir_backup": "Backup sob demanda pedido", "banco.pedir_restauracao": "Teste de restauração pedido", "config.custos": "Custos informados", "whatsapp.envios.pausar": "Envios por WhatsApp pausados", "whatsapp.envios.retomar": "Envios por WhatsApp retomados", "config.resumo": "Alertas e resumo diário configurados",
	"config.alertas": "Alertas e canais configurados", "alertas.aparelho_registrar": "Aparelho registrado para notificação",
	"alertas.aparelho_remover": "Aparelho de notificação removido", "alertas.teste": "Alerta de teste enviado",
	"config.teste_dias": "Dias de teste alterados", "config.issues": "Abertura de issues configurada",
	"status.publicar": "Página de status publicada", "status.despublicar": "Página de status retirada", "status.incidente_criar": "Incidente publicado",
	"status.incidente_atualizar": "Incidente atualizado", "status.aviso_publicar": "Aviso de manutenção publicado no ERP", "status.incidente_apagar": "Incidente excluído",
	"suporte.responder": "Chamado respondido", "suporte.resolver": "Chamado resolvido", "suporte.reabrir": "Chamado reaberto",
	"github.repetir_falha": "Partes com falha repetidas no GitHub", "issue.abrir": "Issue aberta no GitHub",
	"correio.enviar": "E-mail enviado", "correio.responder": "Resposta de e-mail enviada", "correio.agendar": "Envio de e-mail agendado",
	"correio.cancelar_agendamento": "Envio agendado cancelado", "correio.arquivar": "Conversa de e-mail arquivada", "correio.desarquivar": "Conversa de e-mail reaberta",
	"correio.descartar": "Conversa de e-mail descartada", "correio.restaurar": "Conversa de e-mail restaurada", "correio.excluir": "Conversa de e-mail excluída",
	"correio.bloquear": "Remetente de e-mail bloqueado", "correio.desbloquear": "Remetente de e-mail desbloqueado", "correio.chamado": "Chamado aberto a partir de e-mail",
	"correio.endereco": "Endereço de e-mail alterado", "correio.modelo": "Modelo de e-mail salvo", "correio.modelo_excluir": "Modelo de e-mail excluído",
	"aviso.criar": "Aviso publicado", "aviso.encerrar": "Aviso encerrado", "nota.criar": "Nota interna criada", "nota.apagar": "Nota interna excluída",
	"cliente.contato": "Contato com a empresa registrado", "cliente.interessado_criado": "Interessado cadastrado", "cliente.interessado_alterado": "Interessado alterado", "cliente.interessado_excluido": "Interessado excluído", "config.cadastro_publico": "Cadastro público aberto ou fechado", "fila.reprocessar": "Fila reprocessada", "recurso.salvar": "Recurso em teste alterado", "resumo.enviar": "Resumo enviado agora",
	"lgpd.registrar": "Pedido de LGPD registrado", "lgpd.andamento": "Pedido de LGPD atualizado", "atualizacao.pedir": "Atualização pedida",
	"plano.salvar": "Plano salvo", "plano.duplicar": "Plano duplicado", "plano.excluir": "Plano excluído", "servico.salvar": "Serviço salvo",
	"plano.arquivar": "Plano arquivado", "plano.reativar": "Plano reativado", "plano.realinhar": "Condições atuais aplicadas ao plano",
	"liberacao.conceder": "Serviço liberado para a empresa", "liberacao.retirar": "Liberação de serviço retirada", "bloqueio_servicos.ativar": "Bloqueio de serviços ativado", "bloqueio_servicos.desativar": "Bloqueio de serviços desativado",
	"registros.exportar": "Registros exportados",
	"ia.limite_geral":    "Teto mensal de IA alterado", "ia.limite_empresa": "Teto diário de IA da empresa alterado", "ia.parar": "Toda a IA desativada", "ia.retomar": "IA reativada",
	"ideia.criar": "Ideia registrada", "ideia.editar": "Ideia alterada", "ideia.mover": "Ideia movida de coluna", "ideia.aprovar": "Ideia aprovada",
	"config.cadastro_planos": "Plano no cadastro público configurado",
	"cupom.criar":            "Cupom criado", "cupom.editar": "Cupom alterado", "cupom.pausar": "Cupom pausado", "cupom.reativar": "Cupom reativado",
	"cupom.encerrar": "Cupom encerrado", "cupom.prorrogar": "Validade de cupom prorrogada", "cupom.excluir": "Cupom excluído",
	"cupom.aplicar": "Cupom aplicado à empresa", "cupom.retirar_beneficio": "Benefício de cupom retirado",
	"passkey.ligar": "Entrada com passkey ativada", "passkey.desligar": "Entrada com passkey desativada", "passkey.registrar": "Passkey registrada",
	"passkey.remover": "Passkey removida", "passkey.entrar": "Entrada com passkey", "passkey.contador_suspeito": "Passkey recusada: contador suspeito",
	"passkey.revogar": "Passkey revogada", "passkey.entrada_recusada": "Entrada com passkey recusada",
}

// NomeConsole é o nome da ação do console.
func NomeConsole(acao string) string {
	if n, ok := Console[acao]; ok {
		return n
	}
	return "Atualização do sistema"
}

// Acessos são os eventos da trilha de acesso, com os nomes da tela «Trilha de acesso» (apps/web/src/pages/TrilhaAcesso.tsx).
var Acessos = map[string]string{
	"ver": "Abriu um registro", "listar": "Consultou uma lista", "revelar": "Exibiu um campo protegido", "exportar": "Exportou", "imprimir": "Imprimiu",
	"enviar": "Enviou", "negado": "Acesso recusado", "aprovado": "Aprovou", "rejeitado": "Rejeitou", "emergencia": "Acesso de emergência",
	"politica": "Alterou a política de acesso",
}

// Dominios são as áreas da trilha de acesso que não são entidades do audit_log.
var Dominios = map[string]string{
	"cadastros": "Cadastros", "clientes": "Clientes", "funcionarios": "Funcionários", "relatorios": "Relatórios",
	"financeiro": "Financeiro", "financeiro.receber": "Contas a receber", "seguranca.emergencia": "Acesso de emergência", "seguranca.trilha": "Trilha de acesso",
}

// Dominio é o nome de uma área da trilha: o dela, o da entidade ou, numa rota ou permissão recusada («vendas.vendas.ver»), o do
// primeiro trecho. Nunca o código.
func Dominio(d string) string {
	if n, ok := Dominios[d]; ok {
		return n
	}
	if n, ok := entidades[d]; ok {
		return n
	}
	raiz, _, _ := strings.Cut(d, ".")
	if raiz == "ia" {
		return "Assistente"
	}
	if n, ok := Dominios[raiz]; ok {
		return n
	}
	if n, ok := entidades[raiz]; ok {
		return n
	}
	return "Outra área"
}

// TiposIntegracao são os tipos de evento de integracoes_eventos.
var TiposIntegracao = map[string]string{
	"envio":     "Envio de e-mail",
	"conectada": "Conexão realizada", "configurada": "Configuração salva", "credencial_trocada": "Credenciais trocadas", "desconectada": "Conexão desconectada",
	"privacidade": "Pedido de dados pessoais", "renovar": "Renovação da autorização", "teste": "Teste de conexão", "teste_envio": "Teste de envio",
	"sync": "Sincronização", "link_criado": "Link de pagamento criado", "aviso": "Aviso do provedor", "pagamento": "Pagamento", "repasses": "Importação de repasses",
	"point": "Maquininha",
}

// Consumidores são os consumidores de eventos (evento_entregas.consumidor).
var Consumidores = map[string]string{
	"cobranca": "Cobrança", "satisfacao": "Pesquisa de satisfação", "assinaturas": "Assinaturas", "sino": "Avisos no sino",
	"seguranca_email": "Avisos de segurança por e-mail", "webhooks": "Webhooks", "canais": "Vendas online", "fidelidade": "Fidelidade",
}

// Notas são os eventos de nota fiscal (nota_eventos.tipo).
var Notas = map[string]string{
	"cancelamento": "Cancelamento", "carta_correcao": "Carta de correção", "cancelamento_substituicao": "Cancelamento por substituição",
	"vinculo_pagamento": "Vínculo de pagamento", "cancelamento_vinculo": "Cancelamento do vínculo de pagamento",
}

// Entidades são as chaves com nome no audit_log.
func Entidades() []string {
	out := make([]string, 0, len(entidades))
	for k := range entidades {
		out = append(out, k)
	}
	return out
}

// Eventos são os nomes dos eventos cuja descrição no catálogo é texto para quem integra, não um nome de tela.
var Eventos = map[string]string{
	"orcamento.visto":                   "Proposta visualizada pelo cliente",
	"venda.revertida_para_orcamento":    "Venda revertida para orçamento",
	"estoque.contagem_ciclica_sugerida": "Contagem cíclica sugerida",
	"estoque.saldo_alterado":            "Saldo de estoque alterado",
	"estoque.abaixo_do_minimo":          "Estoque abaixo do mínimo",
	"nota.autorizada":                   "Nota fiscal autorizada",
	"nota_compra.recebida":              "Nota de compra recebida",
	"pagamento.baixado":                 "Baixa registrada",
	"boleto.pago":                       "Boleto pago",
	"flex.mes_fechado":                  "Saldo flex do vendedor encerrado no mês",
	"flex.orcamento_expirado":           "Saldo flex devolvido por orçamento vencido",
	"lancamento.vencendo":               "Conta com vencimento próximo",
	"lancamento.vencido":                "Conta vencida",
	"compra.atrasada":                   "Entrega de compra atrasada",
	"cobranca.passo":                    "Etapa de cobrança atingida",
	"orcamento.parado":                  "Orçamento sem resposta",
	"vale.vencendo":                     "Vales-compra com vencimento próximo",
	"cheque.bom_para":                   "Cheque disponível para depósito",
	"fidelidade.pontos_vencendo":        "Pontos de fidelidade a vencer",
	"satisfacao.devida":                 "Pesquisa de satisfação a enviar",
	"satisfacao.nota_baixa":             "Pesquisa de satisfação com nota baixa",
	"assinatura.lembrete":               "Lembrete de assinatura eletrônica",
	"certificado.vencendo":              "Certificado digital próximo do vencimento",
	"teste.terminando":                  "Período de teste próximo do fim",
	"aprovacao.solicitada":              "Aprovação solicitada",
	"aprovacao.aprovada":                "Aprovação concedida",
	"aprovacao.rejeitada":               "Aprovação rejeitada",
	"aprovacao.cancelada":               "Pedido de aprovação cancelado",
	"aprovacao.invalidada":              "Aprovação invalidada",
	"aprovacao.expirada":                "Pedido de aprovação expirado",
	"aprovacao.escalada":                "Pedido de aprovação encaminhado a outro grupo",
	"mcp_pedido.solicitado":             "Pedido de agente de IA para aprovação",
	"mcp_pedido.aprovado":               "Pedido de agente de IA aprovado",
	"mcp_pedido.rejeitado":              "Pedido de agente de IA rejeitado",
	"mcp_pedido.expirado":               "Pedido de agente de IA expirado",
	"mcp_pedido.falhou":                 "Pedido de agente de IA recusado na execução",
	"seguranca.alerta":                  "Alerta de segurança",
	"acesso.politica_alterada":          "Política de acesso alterada",
	"acesso.grupo_alterado":             "Grupo de acesso alterado",
	"acesso.rede_alterada":              "Rede conhecida alterada",
	"acesso.sessao_encerrada":           "Sessão ou aparelho encerrado",
	"canal_privacidade.dados":           "Solicitação de dados de consumidor",
	"pacote_contador.pronto":            "Pacote do contador disponível",
	"pacote_contador.falhou":            "Falha no pacote do contador",
	"exportacao_empresa.pronta":         "Exportação de dados da empresa disponível",
	"exportacao_empresa.falhou":         "Falha na exportação de dados da empresa",
	"entrega.saiu":                      "Carga em rota de entrega",
	"entrega.entregue":                  "Parada de entrega concluída",
	"entrega.nao_entregue":              "Parada de entrega não concluída",
	"canal.pergunta_nova":               "Pergunta de comprador recebida",
	"entrada_xml.recebida":              "XML de compra recebido por e-mail",
	"pedido.parado":                     "Venda sem lançamento financeiro",
	"meta.em_risco":                     "Meta de vendas em risco",
	"cliente.credito_estourado":         "Limite de crédito do cliente excedido",
	"lote.vencendo":                     "Lote com vencimento próximo",
	"lote.vencido":                      "Lote vencido com saldo",
	"custo.subiu":                       "Aumento de custo em compras",
	"webhook.desligado":                 "Webhook desativado",
	"integracao.reconectar":             "Integração a reconectar",
}
