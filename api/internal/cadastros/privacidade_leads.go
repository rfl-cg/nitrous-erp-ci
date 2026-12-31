package cadastros

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/texto"
)

// CRM-G10 · LGPD: o lead que ainda não virou cliente (formulário, WhatsApp, planilha) guarda nome, telefone, e-mail, cidade e recado
// SEM cadastro ligado, então o mapa de pessoas (`prospeccoes.cliente_id`) não o alcança. Quando o titular tem cadastro, o relatório e a
// anonimização acham essas fichas pelo e-mail e pelo telefone dele (mesmo critério das conversas do WhatsApp: telefone exclusivo do
// titular). Quem NUNCA foi cadastrado e pede os dados é atendido pela ficha da prospecção (apagar, administrador): veja PENDENCIAS.md.

// condLeadsDoTitular: $1 = e-mails do titular (minúsculos), $2 = os 10 últimos dígitos dos telefones exclusivos dele.
const condLeadsDoTitular = `t.cliente_id IS NULL AND ((t.email <> '' AND lower(t.email) = ANY($1::text[]))
	OR (t.telefone <> '' AND right(regexp_replace(t.telefone, '\D', '', 'g'), 10) = ANY($2::text[])))`

// sqlAnonimizarLeadsDoTitular tira os dados pessoais da ficha e a arquiva (sai da fila de trabalho); `consentimento_em` fica como prova.
const sqlAnonimizarLeadsDoTitular = `UPDATE prospeccoes t SET nome = '` + MarcadorAnonimo + `', telefone = '', email = '', endereco = '', bairro = '', cidade = '', uf = '',
	mensagem = '', cnpj = '', foto = '\x'::bytea, lat = 0, lng = 0, sem_interesse = true WHERE ` + condLeadsDoTitular

// chavesDeLeads devolve os e-mails (cadastro e contatos) e os 10 últimos dígitos dos telefones exclusivos do titular.
func chavesDeLeads(p Pessoa, tels []string) (emails, fones []string) {
	vistos := map[string]bool{}
	for _, v := range append([]string{p.Email}, contatosValores(p.Contatos)...) {
		if e := strings.ToLower(strings.TrimSpace(v)); texto.EmailValido(e) && !vistos[e] {
			vistos[e] = true
			emails = append(emails, e)
		}
	}
	for _, t := range tels {
		if len(t) >= 10 && !vistos[t[len(t)-10:]] {
			vistos[t[len(t)-10:]] = true
			fones = append(fones, t[len(t)-10:])
		}
	}
	return emails, fones
}

func secaoLeadsDoTitular(ctx context.Context, tx pgx.Tx, p Pessoa, tels []string) (SecaoTitular, error) {
	emails, fones := chavesDeLeads(p, tels)
	return secaoSQL(ctx, tx, "prospeccoes.leads", "Leads e prospecções sem cadastro vinculado (formulário, WhatsApp, planilha)",
		`SELECT nome, telefone, email, cidade, uf, bairro, mensagem, origem, consentimento_em, criado_em FROM prospeccoes t WHERE `+condLeadsDoTitular+` ORDER BY t.criado_em DESC LIMIT 500`, emails, fones)
}

// anonimizarLeadsDoTitular devolve quantas fichas foram anonimizadas.
func anonimizarLeadsDoTitular(ctx context.Context, tx pgx.Tx, p Pessoa, tels []string) (int64, error) {
	emails, fones := chavesDeLeads(p, tels)
	if len(emails) == 0 && len(fones) == 0 {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, sqlAnonimizarLeadsDoTitular, emails, fones)
	return tag.RowsAffected(), err
}
