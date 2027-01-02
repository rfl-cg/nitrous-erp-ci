package notas

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/observ"
)

// FIS-04: alerta ativo da consulta agendada e ciência automática. O e-mail é do NOT-04; aqui só o sino.
const (
	// A loja avisa na 3ª rodada seguida com falha (a SEFAZ só atende de hora em hora, então são cerca de 3 horas de silêncio).
	falhasParaAvisar = 3
	// Teto de ciências (210210) por rodada, somando as lojas: a ciência é um ato fiscal na SEFAZ e não se desfaz.
	maxCienciasPorRodada = 20
	linkNotasCompras     = "/fiscal/notas-compras"
)

// avisarConsulta decide o aviso do sino depois de registrar a rodada da loja, na mesma transação: um aviso quando chega à 3ª falha seguida
// (consulta_auto_avisada_em marca o aviso aberto, então a 4ª não repete) e um de volta ao normal no primeiro sucesso depois dele.
func (s *Service) avisarConsulta(ctx context.Context, tx pgx.Tx, loja uuid.UUID, falha error, falhas int, avisada *time.Time) error {
	switch {
	case falha != nil && falhas >= falhasParaAvisar && avisada == nil:
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", loja)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		if _, err := notificacoes.AvisarLojaTx(ctx, tx, loja, notificacoes.NovoAviso{
			EventoID: uuid.Must(uuid.NewV7()), Tipo: notificacoes.ConsultaNotasFalhando, Link: linkNotasCompras,
			Titulo: "Falha na consulta de notas de compras: " + nome,
			Texto:  fmt.Sprintf("A consulta automática da SEFAZ falhou %d vezes seguidas na loja %s. %s", falhas, nome, motivoFalha(falha)),
		}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE fiscal_lojas SET consulta_auto_avisada_em = now() WHERE loja_id = $1`, loja)
		return err
	case falha == nil && avisada != nil:
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", loja)
		if err == nil && !achou {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return err
		}
		if _, err := notificacoes.AvisarLojaTx(ctx, tx, loja, notificacoes.NovoAviso{
			EventoID: uuid.Must(uuid.NewV7()), Tipo: notificacoes.ConsultaNotasVoltou, Link: linkNotasCompras,
			Titulo: "Consulta de notas de compras restabelecida: " + nome,
			Texto:  "A consulta automática da SEFAZ foi restabelecida na loja " + nome + ".",
		}); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE fiscal_lojas SET consulta_auto_avisada_em = NULL WHERE loja_id = $1`, loja)
		return err
	}
	return nil
}

// motivoFalha explica a falha em português para quem lê o sino: certificado, consumo indevido (656) ou comunicação.
func motivoFalha(falha error) string {
	msg, _ := textoErro(falha).(string)
	baixa := strings.ToLower(msg)
	switch {
	case strings.Contains(baixa, "656") || strings.Contains(baixa, "consumo indevido"):
		return "Motivo: a SEFAZ bloqueou por consumo indevido (656); a consulta volta a ser aceita depois de cerca de 1 hora. " + msg
	case strings.Contains(baixa, "certificado"):
		return "Motivo: problema com o certificado digital; confira em Fiscal › Certificado digital. " + msg
	}
	return "Motivo: falha na comunicação com a SEFAZ. " + msg
}

// recusaEsperada: a manifestação foi recusada por uma condição esperada (apperr de conflito ou entrada inválida: certificado, SEFAZ, estado
// da nota). Qualquer outro erro, inclusive apperr de outro tipo (permissão, por exemplo), é real e vai ao observ.
func recusaEsperada(err error) bool {
	e, ok := apperr.As(err)
	return ok && (e.Kind == apperr.KindConflict || e.Kind == apperr.KindInvalid)
}

func principalCiencia(l lojaDFe) authctx.Principal {
	p := principalAgendador(l)
	p.Nome = "Ciência automática de notas de compras"
	p.Perms = []string{"fiscal.compras.importar", "fiscal.compras.editar"}
	return p
}

// cienciaAutomatica manifesta a «ciência da operação» (210210) das notas de compras da loja que chegaram só em resumo, quando a loja ligou
// ciencia_automatica (desligada por padrão). Usa o mesmo service da ciência manual (Manifestar): nada de confirmação nem desconhecimento.
// No máximo maxCienciasPorRodada por rodada; é idempotente (quem já foi manifestada, está pendente ou teve resposta da SEFAZ sem concluir
// não entra de novo: essas ficam para a pessoa). A primeira falha encerra a loja na rodada; recusa esperada só vai ao log, nunca ao observ.
func (s *Service) cienciaAutomatica(ctx context.Context, l lojaDFe, r *RodadaConsulta) {
	if r.Cienciadas >= maxCienciasPorRodada || ctx.Err() != nil {
		return
	}
	pctx := authctx.With(ctx, principalCiencia(l))
	defer func() {
		if p := recover(); p != nil {
			observ.Panico(pctx, "sefaz.ciencia_automatica", p)
			slog.ErrorContext(ctx, "dfe: falha inesperada na ciência automática", "loja_detalhe", l.loja, "panic", fmt.Sprint(p))
		}
	}()
	var ids []uuid.UUID
	err := s.db.Tx(pctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(pctx, `SELECT n.id FROM notas_compras n JOIN fiscal_lojas f ON f.loja_id = n.loja_id
			WHERE n.loja_id = $1 AND f.ciencia_automatica AND n.tipo = 'nfe' AND n.deleted_at IS NULL
			  AND n.manifestacao IS NULL AND NOT n.manifestacao_enviada AND n.manifestacao_pendente IS NULL AND n.manifestacao_desde IS NULL AND n.manifestacao_resposta IS NULL
			  AND n.xml !~ '<nfeProc'
			ORDER BY n.created_at, n.id LIMIT $2`, l.loja, maxCienciasPorRodada-r.Cienciadas)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		observ.Falha(pctx, "sefaz.ciencia_automatica", err)
		slog.ErrorContext(ctx, "dfe: não foi possível listar as notas para a ciência automática", "loja_detalhe", l.loja, "err", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.Manifestar(pctx, id, ManifestacaoInput{Tipo: "ciencia"}); err != nil {
			if recusaEsperada(err) {
				slog.WarnContext(ctx, "dfe: ciência automática recusada", "tenant", l.tenant, "loja_detalhe", l.loja, "nota", id, "motivo", textoErro(err))
			} else {
				observ.Falha(pctx, "sefaz.ciencia_automatica", err)
			}
			return
		}
		r.Cienciadas++
	}
}
