package rotuloslog

import "strings"

// Os nomes, em português, dos códigos que a central de registros e o registro do console mostram e que não são do audit_log.
// Fonte única: a tela recebe o nome da API. Código novo sem nome reprova os testes de internal/registros.

// Console são as ações do dono gravadas em plataforma_auditoria.
var Console = map[string]string{
	"console.entrada": "Entrada no console", "console.ler": "Tela aberta",
	"empresa.criar": "Empresa criada", "empresa.ativar": "Empresa ativada", "empresa.estender_teste": "Teste estendido", "empresa.mudar_plano": "Plano alterado",
	"empresa.suspender": "Empresa suspensa", "empresa.reativar": "Empresa reativada", "empresa.reenviar_convite": "Convite reenviado",
	"empresa.suporte_abrir": "Acesso de suporte aberto", "empresa.suporte_sair": "Acesso de suporte encerrado",
	"config.vencimentos": "Vencimentos informados", "config.custos": "Custos informados", "config.resumo": "Alertas e resumo diário configurados",
	"config.alertas": "Alertas e canais configurados", "alertas.aparelho_registrar": "Aparelho registrado para notificação",
	"alertas.aparelho_remover": "Aparelho de notificação removido", "alertas.teste": "Alerta de teste enviado",
	"config.teste_dias": "Dias de teste alterados", "config.issues": "Abertura de issues configurada",
	"status.publicar": "Página de status publicada", "status.despublicar": "Página de status retirada", "status.incidente_criar": "Incidente publicado",
	"status.incidente_atualizar": "Incidente atualizado", "status.incidente_apagar": "Incidente excluído",
	"suporte.responder": "Chamado respondido", "suporte.resolver": "Chamado resolvido", "suporte.reabrir": "Chamado reaberto",
	"github.repetir_falha": "Partes com falha repetidas no GitHub", "issue.abrir": "Issue aberta no GitHub",
	"aviso.criar": "Aviso publicado", "aviso.encerrar": "Aviso encerrado", "nota.criar": "Nota interna criada", "nota.apagar": "Nota interna excluída",
	"fila.reprocessar": "Fila reprocessada", "recurso.salvar": "Recurso em teste alterado", "resumo.enviar": "Resumo enviado agora",
	"lgpd.registrar": "Pedido de LGPD registrado", "lgpd.andamento": "Pedido de LGPD atualizado", "atualizacao.pedir": "Atualização pedida",
	"plano.salvar": "Plano salvo", "plano.duplicar": "Plano duplicado", "plano.excluir": "Plano excluído", "servico.salvar": "Serviço do catálogo salvo",
	"plano.arquivar": "Plano arquivado", "plano.reativar": "Plano reativado", "plano.realinhar": "Condições atuais aplicadas ao plano",
	"ideia.criar": "Ideia registrada", "ideia.editar": "Ideia alterada", "ideia.mover": "Ideia movida de coluna", "ideia.aprovar": "Ideia aprovada",
	"liberacao.conceder": "Serviço liberado para a empresa", "liberacao.retirar": "Liberação de serviço retirada",
	"registros.exportar": "Registros exportados",
	"passkey.ligar":      "Entrada com passkey ativada", "passkey.desligar": "Entrada com passkey desativada", "passkey.registrar": "Passkey registrada",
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
