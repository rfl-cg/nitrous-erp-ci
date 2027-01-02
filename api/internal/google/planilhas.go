package google

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/relatorios/agendados"
)

var _ agendados.Destino = (*Service)(nil)

const tempoPlanilha = 90 * time.Second

// Planilha diz se o relatório agendado também atualiza uma planilha Google (só quem agendou consulta).
func (s *Service) Planilha(ctx context.Context, agendamento uuid.UUID) (GooglePlanilha, error) {
	if _, _, err := pessoa(ctx); err != nil {
		return GooglePlanilha{}, err
	}
	if _, err := s.ag.Obter(ctx, agendamento); err != nil {
		return GooglePlanilha{}, err
	}
	var out GooglePlanilha
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		out, e = s.planilhaTx(ctx, tx, agendamento)
		return e
	})
	return out, err
}

func (s *Service) planilhaTx(ctx context.Context, tx pgx.Tx, agendamento uuid.UUID) (GooglePlanilha, error) {
	var out GooglePlanilha
	_, eu, _ := pessoa(ctx)
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM google_vinculos WHERE user_id = $1 AND estado = 'ativo' AND provedor = 'google')`, eu).Scan(&out.PodeUsar); err != nil {
		return out, err
	}
	err := tx.QueryRow(ctx, `SELECT url, ultima_em, ultimo_erro FROM google_planilhas WHERE agendamento_id = $1`, agendamento).Scan(&out.URL, &out.UltimaEm, &out.UltimoErro)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return out, nil
	case err != nil:
		return out, err
	}
	out.Ativo = true
	return out, nil
}

// DefinirPlanilha liga ou desliga a planilha de um agendamento seu. A planilha é criada na primeira entrega, na conta Google de quem agendou;
// desligar não apaga a planilha (ela é da pessoa).
func (s *Service) DefinirPlanilha(ctx context.Context, agendamento uuid.UUID, ativo bool) (GooglePlanilha, error) {
	_, eu, err := pessoaLogada(ctx)
	if err != nil {
		return GooglePlanilha{}, err
	}
	if _, err := s.ag.Obter(ctx, agendamento); err != nil {
		return GooglePlanilha{}, err
	}
	var out GooglePlanilha
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if ativo {
			var vinc uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT id FROM google_vinculos WHERE user_id = $1 AND estado = 'ativo' AND provedor = 'google'`, eu).Scan(&vinc); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return apperr.Conflict("Conecte a sua conta Google (Agenda › Google Agenda) antes de enviar para uma planilha.")
				}
				return err
			}
			// trocar de conta Google leva à planilha nova: a antiga não é da conta de agora
			if _, err := tx.Exec(ctx, `INSERT INTO google_planilhas (agendamento_id, vinculo_id) VALUES ($1, $2)
				ON CONFLICT (tenant_id, agendamento_id) DO UPDATE SET vinculo_id = EXCLUDED.vinculo_id,
				planilha_id = CASE WHEN google_planilhas.vinculo_id = EXCLUDED.vinculo_id THEN google_planilhas.planilha_id ELSE '' END,
				url = CASE WHEN google_planilhas.vinculo_id = EXCLUDED.vinculo_id THEN google_planilhas.url ELSE '' END`, agendamento, vinc); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `DELETE FROM google_planilhas WHERE agendamento_id = $1`, agendamento); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "relatorio_agendamento", agendamento, "planilha_google", map[string]any{"ativo": ativo}); err != nil {
			return err
		}
		out, err = s.planilhaTx(ctx, tx, agendamento)
		return err
	})
	return out, err
}

// Entregar atualiza a planilha do agendamento com a tabela gerada (implementa agendados.Destino). A planilha fica na conta Google de quem
// agendou e leva o que ele pode ver; o conteúdo é gravado como texto (RAW), nunca como fórmula.
func (s *Service) Entregar(ctx context.Context, agendamento uuid.UUID, nome string, t relatorios.Tabela) (bool, string) {
	var vinc, linha uuid.UUID
	var planilha, endereco string
	var configurada bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		configurada, e = db.Opcional(tx.QueryRow(ctx, `SELECT id, vinculo_id, planilha_id, url FROM google_planilhas WHERE agendamento_id = $1`, agendamento), &linha, &vinc, &planilha, &endereco)
		return e
	})
	if err != nil {
		return true, "Planilha Google: não foi possível ler a configuração."
	}
	if !configurada {
		return false, ""
	}
	falha := func(err error) (bool, string) {
		msg := mensagemDe(err)
		sem := context.WithoutCancel(ctx) // o aviso fica gravado mesmo que o prazo da entrega tenha acabado
		_ = s.db.TxRegistrando(sem, "google.planilha_ultimo_erro", func(tx pgx.Tx) error {
			_, e := tx.Exec(sem, `UPDATE google_planilhas SET ultimo_erro = $2 WHERE id = $1`, linha, msg)
			return e
		})
		slog.WarnContext(ctx, "google: entrega na planilha falhou", "agendamento", agendamento, "err", observ.Mascarar(err.Error()))
		return true, "Planilha Google: " + msg
	}
	var v vinculo
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		v, e = lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM google_vinculos WHERE id = $1`, vinc))
		return
	}); err != nil {
		return falha(err)
	}
	if v.Provedor != ProvGoogle {
		return falha(errors.New("as planilhas funcionam apenas com uma conta Google; a agenda está conectada ao " + nomeProvedor(v.Provedor)))
	}
	if v.Estado != "ativo" {
		return falha(errors.New("a conta Google precisa ser conectada novamente (Agenda › Google Agenda)"))
	}
	cx, cancela := context.WithTimeout(ctx, tempoPlanilha)
	defer cancela()
	g := s.nova(v.ConexaoID)
	linhas := append([][]string{t.Cabecalho}, t.Linhas...)
	criar := func() error {
		titulo := "Nitrous · " + nome
		if r := []rune(titulo); len(r) > 100 {
			titulo = string(r[:100])
		}
		return g.chamar(cx, func(a string) (e error) { planilha, endereco, e = s.cli.CriarPlanilha(cx, a, titulo); return })
	}
	if planilha == "" {
		if err := criar(); err != nil {
			return falha(err)
		}
	}
	err = g.chamar(cx, func(a string) error { return s.cli.EscreverPlanilha(cx, a, planilha, linhas) })
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() { // a pessoa apagou a planilha: cria outra
		if err = criar(); err == nil {
			err = g.chamar(cx, func(a string) error { return s.cli.EscreverPlanilha(cx, a, planilha, linhas) })
		}
	}
	if err != nil {
		return falha(err)
	}
	sem := context.WithoutCancel(ctx)
	if err := s.db.Tx(sem, func(tx pgx.Tx) error {
		_, e := tx.Exec(sem, `UPDATE google_planilhas SET planilha_id = $2, url = $3, ultima_em = now(), ultimo_erro = '' WHERE id = $1`, linha, planilha, endereco)
		return e
	}); err != nil {
		return falha(err)
	}
	return true, ""
}
