package retencao

import (
	"time"

	"nitrous/api/internal/platform/db"
)

// Regra é uma retenção por SQL puro: apaga as linhas de Tabela em que Condicao vale. A mesma condição está na policy
// sys_expurgar da migration 0995 (o banco recusa apagar linha dentro do prazo, mesmo que esta rotina erre).
type Regra struct {
	Nome, Tabela, Condicao, Texto string
	Intervalo                     time.Duration
	Maximo                        int64 // linhas por rodada (0 = sem teto)
}

// RegrasSQL são as rotinas criadas pelo DB-01 (tabelas que só cresciam). Prazos conservadores, decididos no lugar do Rafael
// e registrados em PENDENCIAS.md. As outras rotinas (audit_log, idempotência, eventos, avisos, segurança, marketing, canais,
// clientes OAuth, códigos do WhatsApp, pontos de visita e e-mails de XML) já existiam e vivem nos pacotes donos das tabelas.
var RegrasSQL = []Regra{
	{"webhook-entregas", "webhook_entregas", "estado <> 'pendente' AND criado_em < now() - interval '90 days'",
		"entregas de webhook já encerradas (entregue, falhou ou cancelada) há mais de 90 dias", 6 * time.Hour, 0},
	{"refresh-tokens", "refresh_tokens", "expires_at < now() - interval '30 days'",
		"tokens de renovação vencidos há mais de 30 dias", 6 * time.Hour, 0},
	{"oauth-codigos", "oauth_codigos", "expires_at < now() - interval '7 days'",
		"códigos de autorização OAuth vencidos há mais de 7 dias", 6 * time.Hour, 0},
	{"oauth-tokens", "oauth_tokens", "expires_at < now() - interval '30 days'",
		"tokens OAuth vencidos há mais de 30 dias", 6 * time.Hour, 0},
	{"senha-redefinicoes", "senha_redefinicoes", "expires_at < now() - interval '90 days'",
		"links de redefinição de senha vencidos há mais de 90 dias", 6 * time.Hour, 0},
	{"email-codigos", "email_codigos", "expira_em < now() - interval '7 days'",
		"códigos de confirmação de e-mail vencidos há mais de 7 dias", 6 * time.Hour, 0},
	{"telegram-codigos", "telegram_codigos", "expira_em < now() - interval '30 days'",
		"códigos de vínculo do Telegram vencidos há mais de 30 dias (usados ou não)", 24 * time.Hour, 0},
	{"cliente-portal-links", "cliente_portal_links", "expira_em < now() - interval '180 days'",
		"links do portal do cliente vencidos há mais de 180 dias (o link vale no máximo 90 dias)", 24 * time.Hour, 0},
	{"integracoes-eventos", "integracoes_eventos", "em < now() - interval '180 days'",
		"histórico técnico das integrações com mais de 180 dias", 24 * time.Hour, 0},
	{"geocodificacoes", "geocodificacoes", "consultado_em < now() - interval '365 days'",
		"cache de geocodificação de endereço consultado há mais de 365 dias (refeito sob demanda; até 200 mil linhas por rodada)", 24 * time.Hour, 200_000},
	{"importacoes-abandonadas", "importacoes", "status = 'mapeamento' AND created_at < now() - interval '30 days'",
		"rascunhos de importação abandonados na etapa de mapeamento há mais de 30 dias", 24 * time.Hour, 0},
	// lgpd-59: levam o nome do cliente ou fornecedor; a mesma condição está na policy sys_expurgar da migration 2250.
	{"aprovacao-propostas", "aprovacao_propostas", "criada_em < now() - interval '72 hours'",
		"alterações recusadas pela alçada sem solicitação de aprovação em 72 horas", 6 * time.Hour, 0},
	// SAAS-04: resumo da Idempotency-Key do cadastro; a mesma condição está na policy sys_expurgar da migration 2750.
	{"cadastros-repetidos", "plataforma_cadastros", "criado_em < now() - interval '48 hours'",
		"resumos da chave de reenvio do cadastro com mais de 48 horas", 6 * time.Hour, 0},
	// PERM-02: amostra do modo sombra do motor de acesso (permissoes-v2 §25.3); a mesma condição está na policy sys_expurgar da migration 1601.
	{"acesso-divergencias", "acesso_divergencias", "criado_em < now() - interval '30 days'",
		"divergências do modo sombra do motor de acesso com mais de 30 dias", 24 * time.Hour, 0},
	// SAAS-02: contagem diária do uso de serviços que a empresa não tem (só o nitrous_sys lê e apaga a tabela).
	{"liberacao-observacoes", "plataforma_liberacao_observacoes", "dia < current_date - 90",
		"observações da liberação de serviços com mais de 90 dias", 24 * time.Hour, 0},
}

// Rotina monta a rotina executável da regra.
func (g Regra) Rotina(d *db.DB) Rotina {
	return Rotina{Nome: g.Nome, Tabelas: []string{g.Tabela}, Regra: g.Texto, Intervalo: g.Intervalo, Atraso: 5 * time.Minute,
		Executar: Apagar(d, g.Tabela, g.Condicao, g.Maximo)}
}

// RotinasSQL devolve as rotinas de RegrasSQL prontas para registrar.
func RotinasSQL(d *db.DB) []Rotina {
	out := make([]Rotina, 0, len(RegrasSQL))
	for _, g := range RegrasSQL {
		out = append(out, g.Rotina(d))
	}
	return out
}
