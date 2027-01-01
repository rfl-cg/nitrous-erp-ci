package estoque

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	pt "nitrous/api/internal/platform/texto"
)

// EST-08: o job da lista de espera. A detecção NÃO fica em movimento.Aplicar (porta única do saldo, sem efeito colateral): um laço
// próprio, a cada minuto, compara item_lojas.atual com as esperas abertas. O que o saldo cobre vira «avisada» (uma vez só) e o
// vendedor recebe a tarefa na Agenda (agenda.GravarItemTx) e o aviso no sino (notificacoes.GravarAvisoTx), na mesma transação.

const (
	atrasoEspera     = 30 * time.Second
	intervaloEspera  = time.Minute
	loteEspera       = 100 // esperas avisadas por empresa a cada passagem
	tempoMaxEmpresaE = 20 * time.Second
)

// ResultadoEspera conta o que uma passagem avisou.
type ResultadoEspera struct {
	Empresas int
	Avisadas int
}

// IniciarEspera liga o laço da lista de espera, com check-in no monitor de crons do Sentry. Devolve o canal que fecha ao parar.
func (s *Service) IniciarEspera(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "estoque: lista de espera", Monitor: observ.MonitorIntervalo("estoque-lista-espera", intervaloEspera, 3, 10), AtrasoInicial: atrasoEspera, Intervalo: intervaloEspera}, func(ctx context.Context) error {
		_, err := s.RodarEspera(ctx)
		return err
	})
}

// RodarEspera avisa, em todas as empresas com espera aberta, as esperas que o saldo da loja já cobre. O erro de uma empresa não
// para as outras. O nitrous_sys só descobre as empresas (migration 1275); o resto roda na transação de cada uma, sob RLS.
func (s *Service) RodarEspera(ctx context.Context) (ResultadoEspera, error) {
	var empresas []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT tenant_id FROM lista_espera_itens WHERE status = 'aberta'`)
		if err != nil {
			return err
		}
		empresas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return ResultadoEspera{}, fmt.Errorf("listar empresas com espera: %w", err)
	}
	var res ResultadoEspera
	var primeiro error
	for _, id := range empresas {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Lista de espera", Tipo: "sistema", Canal: "agendador", TodasLojas: true})
		c, cancelar := context.WithTimeout(c, tempoMaxEmpresaE)
		n, err := s.esperaEmpresa(c)
		cancelar()
		res.Empresas++
		res.Avisadas += n
		if err != nil {
			observ.Falha(c, "estoque.lista_espera", err)
			slog.ErrorContext(ctx, "estoque: lista de espera", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return res, primeiro
}

type esperaPronta struct {
	id, cliente, item, loja, vendedor uuid.UUID
	quantidade, observacao            string
	produto, lojaNome, clienteNome    string
}

// esperaEmpresa marca como avisadas as esperas cobertas pelo saldo (FOR UPDATE SKIP LOCKED + status: duas instâncias ou duas
// passagens não avisam a mesma) e grava a tarefa e o aviso na mesma transação. O vendedor precisa estar ativo e acessar a loja
// (todas as lojas, ou um vínculo em user_lojas); sem isso a espera continua aberta.
func (s *Service) esperaEmpresa(ctx context.Context) (int, error) {
	n := 0
	hoje := br.HojeEm(br.Fuso)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH prontas AS (
			SELECT e.id FROM lista_espera_itens e
			JOIN item_lojas il ON il.item_id = e.item_id AND il.loja_id = e.loja_id
			JOIN itens p ON p.id = e.item_id
			JOIN lojas l ON l.id = e.loja_id
			JOIN users u ON u.id = e.vendedor_id
			JOIN pessoas c ON c.id = e.cliente_id AND c.deleted_at IS NULL
			WHERE e.status = 'aberta' AND il.atual >= e.quantidade
			  AND p.deleted_at IS NULL AND p.ativo AND l.ativo AND u.ativo
			  AND (EXISTS (SELECT 1 FROM user_lojas ul WHERE ul.user_id = u.id AND ul.loja_id = e.loja_id)
			    OR '*' = ANY(coalesce((SELECT g.permissoes FROM grupos_acesso g WHERE g.id = u.grupo_id), '{}')))
			ORDER BY e.created_at, e.id LIMIT $1 FOR UPDATE OF e SKIP LOCKED
		), marcadas AS (
			UPDATE lista_espera_itens e SET status = 'avisada', avisada_em = now(), updated_at = now()
			FROM prontas WHERE e.id = prontas.id
			RETURNING e.id, e.cliente_id, e.item_id, e.loja_id, e.vendedor_id, e.quantidade, e.observacao
		)
		SELECT m.id, m.cliente_id, m.item_id, m.loja_id, m.vendedor_id, trim_scale(m.quantidade)::text, m.observacao,
			p.nome, lj.nome, coalesce(nullif(c.nome, ''), nullif(c.razao_social, ''), 'cliente')
		FROM marcadas m JOIN itens p ON p.id = m.item_id JOIN lojas lj ON lj.id = m.loja_id JOIN pessoas c ON c.id = m.cliente_id
		ORDER BY m.id`, loteEspera)
		if err != nil {
			return err
		}
		avisadas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (esperaPronta, error) {
			var x esperaPronta
			return x, r.Scan(&x.id, &x.cliente, &x.item, &x.loja, &x.vendedor, &x.quantidade, &x.observacao, &x.produto, &x.lojaNome, &x.clienteNome)
		})
		if err != nil {
			return err
		}
		for _, x := range avisadas {
			desc := "Lista de espera: " + x.quantidade + " un. de " + x.produto + " na loja " + x.lojaNome + "."
			if x.observacao != "" {
				desc += " " + x.observacao
			}
			loja, cliente := x.loja, x.cliente
			if _, err := agenda.GravarItemTx(ctx, tx, x.vendedor, agenda.AgendaItemInput{
				Tipo: agenda.TipoTarefa, Titulo: pt.Limitar("Ligar para "+x.clienteNome+": o produto "+x.produto+" está disponível", 160), Descricao: pt.Limitar(desc, 2000),
				Inicio: hoje, DiaTodo: true, LojaID: &loja, PessoaID: &cliente, OrigemTipo: "pessoa", OrigemID: &cliente,
			}); err != nil {
				return err
			}
			if _, err := notificacoes.GravarAvisoTx(ctx, tx, notificacoes.NovoAviso{
				UserID: x.vendedor, EventoID: x.id, Tipo: notificacoes.ListaEspera, Titulo: "Disponível: " + x.produto,
				Texto: "Avise " + x.clienteNome + ": " + x.quantidade + " un. na loja " + x.lojaNome + ".", Link: "/estoque/lista-espera", LojaID: &loja, Quando: time.Now(),
			}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// corta limita o texto a n caracteres (runas), para caber nos limites do banco.
