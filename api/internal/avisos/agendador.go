package avisos

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	atrasoInicial = 30 * time.Second
	intervalo     = time.Hour
	// travaAvisos serializa a rodada de uma empresa (pg_advisory_xact_lock com o tenant), inclusive entre instâncias.
	travaAvisos = 613
)

// Iniciar liga a rotina: a primeira rodada sai pouco depois da subida e as seguintes a cada hora. O mesmo item não é avisado duas
// vezes no mesmo dia (aviso_envios), então rodar de hora em hora só repete o que ainda não saiu.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "avisos: rodada", Monitor: observ.MonitorIntervalo("avisos-email", intervalo, 15, 30), AtrasoInicial: atrasoInicial, Intervalo: intervalo}, func(ctx context.Context) error {
		return s.Rodar(ctx)
	})
}

// Rodar faz uma rodada em todas as empresas com algum aviso ligado. O papel nitrous_sys só enxerga quais são
// (migration 0061); todo dado de negócio é lido depois, sob RLS, no contexto da empresa. O erro de uma não para as outras.
func (s *Service) Rodar(ctx context.Context) error {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM avisos_email WHERE ativo`)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Avisos por e-mail", Tipo: "sistema", Canal: "agendador"})
		if err := s.RodarEmpresa(c); err != nil {
			slog.Error("avisos: empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

// RodarEmpresa envia itens das lojas e módulos autorizados ao destinatário.
// A reserva é confirmada antes do SMTP; falhas liberam a reserva para nova tentativa.
func (s *Service) RodarEmpresa(ctx context.Context) error {
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil {
		return err
	}
	if envio == nil || !envio.Ativo() {
		return nil
	}
	var cfg ConfigAvisos
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		cfg, err = ler(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	// O registro serve só para não repetir no mesmo dia: guarda um mês.
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM aviso_envios WHERE dia < current_date - 30`)
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, a := range cfg.Avisos {
		if !a.Ativo {
			continue
		}
		for _, usuario := range a.Destinatarios {
			if err := s.avisar(ctx, envio, a.Tipo, usuario); err != nil {
				slog.Error("avisos: envio", "tipo", a.Tipo, "usuario", usuario, "err", err)
				if primeiro == nil {
					primeiro = err
				}
			}
		}
	}
	return primeiro
}

type itemAviso struct {
	chave string // identifica o item no dia (aviso_envios)
	loja  uuid.UUID
	texto string
}

func (s *Service) avisar(ctx context.Context, envio mail.Sender, tipo string, usuario uuid.UUID) error {
	var msg mail.Msg
	var chaves []string
	var dia string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Serializa esta empresa: nenhuma instância reserva os mesmos itens ao mesmo tempo.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, $1))`, travaAvisos); err != nil {
			return err
		}
		// A configuração pode ter mudado desde o início da rodada.
		var ativo bool
		var dias int
		if err := tx.QueryRow(ctx, `SELECT ativo, antecedencia FROM avisos_email WHERE tipo = $1`, tipo).Scan(&ativo, &dias); err != nil {
			if err == pgx.ErrNoRows {
				return nil
			}
			return err
		}
		var email string
		var permissoes []string
		err := tx.QueryRow(ctx, `
			SELECT u.email, g.permissoes FROM users u
			JOIN grupos_acesso g ON g.id = u.grupo_id
			JOIN aviso_destinatarios d ON d.user_id = u.id AND d.tipo = $2
			WHERE u.id = $1 AND u.ativo`, usuario, tipo).Scan(&email, &permissoes)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if !ativo || !podeReceber(permissoes, tipo) {
			return nil
		}
		if err := tx.QueryRow(ctx, `SELECT current_date::text`).Scan(&dia); err != nil {
			return err
		}
		// As lojas de acesso são as do próprio destinatário (S-04): quem só enxerga a loja A não recebe nada da B.
		p := authctx.Atual(ctx)
		p.UserID, p.LojasDe, p.Perms = usuario, usuario, permissoes
		lojas, todas, err := perms.Lojas(authctx.With(ctx, p), tx)
		if err != nil {
			return err
		}
		itens, err := candidatos(ctx, tx, tipo, dias)
		if err != nil {
			return err
		}
		var linhas []string
		var loja uuid.UUID
		variasLojas := false
		for _, i := range itens {
			if !todas && !slices.Contains(lojas, i.loja) {
				continue
			}
			r, err := tx.Exec(ctx, `INSERT INTO aviso_envios (tenant_id, tipo, user_id, item) VALUES (app_tenant(), $1, $2, $3) ON CONFLICT DO NOTHING`, tipo, usuario, i.chave)
			if err != nil {
				return err
			}
			if r.RowsAffected() > 0 {
				if loja != uuid.Nil && loja != i.loja {
					variasLojas = true
				}
				loja = i.loja
				chaves = append(chaves, i.chave)
				linhas = append(linhas, "• "+i.texto)
			}
		}
		if len(linhas) == 0 {
			return nil
		}
		msg = mail.Msg{Aviso: true, Para: email, Assunto: assunto(tipo, len(linhas)), Corpo: corpo(tipo, dias, linhas)}
		if !variasLojas && s.st != nil {
			msg = cadastros.EmailComLogo(ctx, tx, s.st, loja, msg)
		}
		return nil
	})
	if err != nil || len(chaves) == 0 {
		return err
	}
	if err = envio.Enviar(ctx, msg); err == nil || errors.Is(err, mail.ErrEnderecoSuprimido) {
		return nil
	}
	limpeza, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	if e := s.db.Tx(limpeza, func(tx pgx.Tx) error {
		_, e := tx.Exec(limpeza, `DELETE FROM aviso_envios WHERE tipo=$1 AND user_id=$2 AND dia=$3::date AND item=ANY($4)`, tipo, usuario, dia, chaves)
		return e
	}); e != nil {
		return fmt.Errorf("envio: %w; liberar reserva: %v", err, e)
	}
	return err
}

// candidatos lista, sob RLS, os itens de um tipo que merecem aviso hoje.
func candidatos(ctx context.Context, tx pgx.Tx, tipo string, dias int) ([]itemAviso, error) {
	var q string
	var args []any
	switch tipo {
	case TipoPagar, TipoReceber:
		q = `SELECT id::text, loja_id, descricao || ' — vence em ' || to_char(vencimento, 'DD/MM/YYYY') || ' — R$ ' || translate(to_char(valor + juros - desconto - valor_pago, 'FM999,999,999,990.00'), ',.', '.,')
			FROM lancamentos
			WHERE tipo = $1 AND deleted_at IS NULL AND cancelado_em IS NULL AND valor_pago < valor + juros - desconto
			  AND vencimento BETWEEN current_date AND current_date + $2::int
			ORDER BY vencimento, numero`
		args = []any{tipo, dias}
		if tipo == TipoPagar { // FIN-04: fatura de cartão que já passou do fechamento e ninguém fechou (não vira conta a pagar sozinha)
			q = `SELECT * FROM (` + q + `) lanc
				UNION ALL
				SELECT 'fatura:' || f.id::text, c.loja_id, 'Fatura do cartão ' || c.nome || ' ainda aberta — fechou em ' || to_char(f.fechamento, 'DD/MM/YYYY') || ' — R$ ' || translate(to_char(sum(CASE i.natureza WHEN 'compra' THEN i.valor ELSE -i.valor END), 'FM999,999,999,990.00'), ',.', '.,')
				FROM cartao_faturas f JOIN cartoes c ON c.id = f.cartao_id JOIN cartao_itens i ON i.fatura_id = f.id
				WHERE f.status = 'aberta' AND f.fechamento < current_date AND c.ativo GROUP BY f.id, c.loja_id, c.nome, f.fechamento HAVING sum(CASE i.natureza WHEN 'compra' THEN i.valor ELSE -i.valor END) > 0`
		}
	case TipoEstoque:
		q = `SELECT i.item_id::text || ':' || i.loja_id::text, i.loja_id,
			       p.nome || ' (' || l.nome || ') — saldo ' || i.atual::float8::text || ', mínimo ' || i.minimo::float8::text
			FROM item_lojas i
			JOIN itens p ON p.id = i.item_id
			JOIN lojas l ON l.id = i.loja_id
			WHERE l.ativo AND p.deleted_at IS NULL AND p.ativo AND p.movimenta_estoque AND i.minimo > 0 AND i.atual < i.minimo
			ORDER BY p.nome`
	case TipoCertificado:
		q = `SELECT c.loja_id::text || ':' || c.impressao, c.loja_id,
			       'Certificado A1 de ' || l.nome || ' — vence em ' || to_char(c.valido_ate, 'DD/MM/YYYY')
			FROM fiscal_certificados c JOIN lojas l ON l.id = c.loja_id
			WHERE l.ativo AND c.valido_ate::date BETWEEN current_date AND current_date + $1::int
			ORDER BY c.valido_ate`
		args = []any{dias}
	default:
		return nil, nil
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []itemAviso
	for rows.Next() {
		var i itemAviso
		if err := rows.Scan(&i.chave, &i.loja, &i.texto); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func assunto(tipo string, n int) string {
	var titulo string
	switch tipo {
	case TipoPagar:
		titulo = "contas a pagar vencendo"
	case TipoReceber:
		titulo = "contas a receber vencendo"
	case TipoEstoque:
		titulo = "estoque abaixo do mínimo"
	case TipoCertificado:
		titulo = "certificado digital vencendo"
	}
	return fmt.Sprintf("Nitrous — %s (%d)", titulo, n)
}

func corpo(tipo string, dias int, linhas []string) string {
	// «no próximo dia» (n = 1) e «nos próximos N dias» (os demais).
	janela := "nos próximos " + texto.Plural(dias, "dia", "dias")
	if dias == 1 {
		janela = "no próximo dia"
	}
	var intro string
	switch tipo {
	case TipoPagar, TipoReceber:
		intro = fmt.Sprintf("Contas %s com vencimento %s:", map[string]string{TipoPagar: "a pagar", TipoReceber: "a receber"}[tipo], janela)
	case TipoEstoque:
		intro = "Itens com saldo abaixo do mínimo:"
	case TipoCertificado:
		intro = "Certificados A1 que vencem " + janela + ":"
	}
	return intro + "\n\n" + strings.Join(linhas, "\n") + "\n\nVocê recebe este aviso porque a sua empresa o ligou em Configurações › Avisos por e-mail."
}
