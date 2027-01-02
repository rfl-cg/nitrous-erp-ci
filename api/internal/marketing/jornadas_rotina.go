package marketing

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/texto"
)

// CRM-G13: a rotina das jornadas. Roda no agendador único (jobs.Periodica); a cada rodada pergunta ao banco quais empresas têm jornada ativa
// que ainda não rodou hoje (função app_mk_jornadas_pendentes, a única coisa que o papel nitrous_sys enxerga) e, para cada jornada, cria no
// máximo UMA promoção filha com os clientes que caíram no gatilho. Daí em diante é o MK: RodarFila manda, com o consentimento, os bloqueios,
// a janela das 8h às 20h e a cota. Com o envio da plataforma desligado (sem Brevo, nem Mailpit de dev), a rotina não faz nada.

const intervaloJornadas = 15 * time.Minute

func (s *Service) IniciarJornadas(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "marketing: jornadas", Monitor: observ.MonitorIntervalo("marketing-jornadas", intervaloJornadas, 5, 15), AtrasoInicial: 2 * time.Minute, Intervalo: intervaloJornadas}, func(ctx context.Context) error {
		return s.RodarJornadas(ctx, time.Now())
	})
}

// RodarJornadas processa as empresas com jornada ativa que ainda não rodaram no dia de Brasília de agora.
func (s *Service) RodarJornadas(ctx context.Context, agora time.Time) error {
	if s.sender == nil || !s.sender.Ativo() {
		return nil
	}
	return jobs.PorEmpresa(ctx, s.db.Sys, `SELECT tenant_id FROM app_mk_jornadas_pendentes($1)`, agora, "marketing: jornadas", "Jornadas de marketing",
		func(c context.Context) error { return s.RodarJornadasEmpresa(c, agora) })
}

// RodarJornadasEmpresa roda todas as jornadas ativas da empresa do contexto, pendentes ou não: a idempotência é do registro de disparos, não do
// relógio, então repetir a chamada nunca manda duas vezes. Uma jornada com erro não impede as outras; devolve o primeiro erro.
func (s *Service) RodarJornadasEmpresa(ctx context.Context, agora time.Time) error {
	if s.sender == nil || !s.sender.Ativo() {
		return nil
	}
	var ids []uuid.UUID
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM mk_jornadas WHERE ativa ORDER BY criado_em,id`)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return err
	}
	var primeiro error
	for _, id := range ids {
		if err := s.rodarJornada(ctx, id, agora); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.ErrorContext(ctx, "marketing: jornada", "jornada", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

type candidatoJornada struct {
	CandidatoPublicoMarketing
	ocorrencia string
}

func (s *Service) rodarJornada(ctx context.Context, id uuid.UUID, agora time.Time) error {
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var livre bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended(app_tenant()::text || ':mk-jornada:' || $1::text, 0))`, id).Scan(&livre); err != nil || !livre {
			return err // outra instância está nesta jornada
		}
		j, err := jornadaPorID(ctx, tx, id, true)
		if err != nil || !j.Ativa {
			return err
		}
		if err := s.dispararJornada(ctx, tx, j, agora); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE mk_jornadas SET ultimo_dia=$2::text::date,ultima_rodada_em=$3,ultimo_erro='' WHERE id=$1`, id, br.DataEm(agora), agora)
		return err
	})
	if err == nil || ctx.Err() != nil {
		return err
	}
	// O motivo fica na própria jornada (a tela mostra), e a rodada de hoje continua pendente: a próxima tentativa roda de novo.
	motivo := "Não foi possível preparar o envio da jornada. Confira a promoção modelo."
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindInvalid && e.Msg != "" {
		motivo = e.Msg
	}
	if falha := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE mk_jornadas SET ultimo_erro=$2,ultima_rodada_em=$3 WHERE id=$1`, id, motivo, agora)
		return e
	}); falha != nil {
		slog.ErrorContext(ctx, "marketing: gravar erro da jornada", "jornada", id, "err", falha)
	}
	return err
}

// dispararJornada cria a promoção filha da rodada com quem caiu no gatilho e põe na fila do MK. Tudo na mesma transação do registro de disparos:
// ou a pessoa entra na fila e fica registrada, ou nada acontece.
func (s *Service) dispararJornada(ctx context.Context, tx pgx.Tx, j JornadaMarketing, agora time.Time) error {
	modelo, err := campanhaPorID(ctx, tx, j.CampanhaModeloID)
	if err != nil {
		return err
	}
	if err := conferirConteudo(modelo); err != nil {
		return err
	}
	q, args := consultaGatilho(regraJornada{ID: j.ID.String(), Gatilho: j.Gatilho, Dias: j.Dias, SilencioDias: j.SilencioDias}, janelaDe(agora, j.AtivadaEm), agora)
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return err
	}
	achados, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c candidatoJornada, err error) {
		err = row.Scan(&c.ID, &c.Nome, &c.Email, &c.consentiu, &c.bloqueado, &c.ocorrencia)
		return
	})
	if err != nil || len(achados) == 0 {
		return err
	}
	// Um cliente pode ter várias ocorrências na janela (duas vendas): a promoção leva uma linha por cliente, e todas as ocorrências dele
	// ficam registradas, para o mesmo passo não sair de novo amanhã.
	unicos := make([]CandidatoPublicoMarketing, 0, len(achados))
	vistos := make(map[uuid.UUID]bool, len(achados))
	for _, a := range achados {
		if !vistos[a.ID] {
			vistos[a.ID] = true
			unicos = append(unicos, a.CandidatoPublicoMarketing)
		}
	}
	nome := []rune(j.Nome)
	if len(nome) > 60 {
		nome = nome[:60]
	}
	filha, err := lerCampanha(tx.QueryRow(ctx, `INSERT INTO mk_campanhas
		(nome,assunto,pre_cabecalho,remetente_nome,responder_para,loja_id,condicoes,combinar,blocos,situacao,agendada_para,jornada_id)
		VALUES ($1,$2,$3,$4,$5,$6,'[]','e',$7,'agendada',$8,$9) RETURNING `+colunasCampanha,
		"Jornada: "+string(nome)+" · "+br.DataBREm(agora), modelo.Assunto, modelo.PreCabecalho, modelo.RemetenteNome, modelo.ResponderPara,
		modelo.LojaID, modelo.Blocos, agora, j.ID))
	if err != nil {
		return err
	}
	enfileirados, err := s.iniciarEnvio(ctx, tx, filha, unicos, agora)
	if err != nil {
		return err
	}
	if len(enfileirados) == 0 {
		// Ninguém com consentimento e fora dos bloqueios: não deixa uma promoção vazia na lista, e ninguém fica registrado (se o consentimento
		// chegar dentro da janela do gatilho, a próxima rodada ainda dispara).
		_, err := tx.Exec(ctx, `DELETE FROM mk_campanhas WHERE id=$1`, filha.ID)
		return err
	}
	// Quem entrou na fila, e quem dividia o endereço com alguém que entrou (a promoção manda um e-mail por endereço), fica registrado.
	enderecos := make(map[string]bool, len(enfileirados))
	for _, e := range enfileirados {
		enderecos[texto.NormalizarEmail(e.Email)] = true
	}
	lote := &pgx.Batch{}
	for _, a := range achados {
		if enderecos[texto.NormalizarEmail(a.Email)] && a.consentiu && !a.bloqueado {
			lote.Queue(`INSERT INTO mk_jornada_disparos(jornada_id,cliente_id,ocorrencia,campanha_id,disparado_em) VALUES($1,$2,$3,$4,$5)
				ON CONFLICT (jornada_id,cliente_id,ocorrencia) DO NOTHING`, j.ID, a.ID, a.ocorrencia, filha.ID, agora)
		}
	}
	return tx.SendBatch(ctx, lote).Close()
}
