package acessolog

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Registrar grava o evento na transação tx (a do ato, já dentro da empresa): é a escrita SÍNCRONA. Se falhar, o ato falha. Chame o mais
// perto possível do commit: a linha da cabeça da cadeia da empresa fica travada até o commit, e só as gravações da MESMA empresa esperam.
func Registrar(ctx context.Context, tx pgx.Tx, e EventoAcesso) error {
	l, err := linhaDe(ctx, e)
	if err != nil {
		return err
	}
	return anexar(ctx, tx, []Linha{l})
}

const sqlInserir = `INSERT INTO acesso_log (id, tenant_id, seq, criado_em, ator_tipo, ator_id, usuario_id, canal, app, aparelho_id, ip_mascarado, evento,
	dominio, entidade_id, quantidade, classes, filtros_hash, decisao_id, motivo, emergencia, hash_anterior, hash)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`

func nuloU(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

func nuloT(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// anexar acrescenta as linhas (todas da empresa da transação) à cadeia: trava a cabeça da empresa, numera, encadeia e grava em lote.
// O instante nunca anda para trás dentro da empresa (relógios de réplicas diferentes), de modo que seq e criado_em andam juntos.
func anexar(ctx context.Context, tx pgx.Tx, linhas []Linha) error {
	if len(linhas) == 0 {
		return nil
	}
	tenant := linhas[0].TenantID
	var seq int64
	var anterior []byte
	var ultimo time.Time
	const lerCabeca = `SELECT seq, hash, criado_em FROM acesso_log_cabeca WHERE tenant_id = $1 FOR UPDATE`
	err := tx.QueryRow(ctx, lerCabeca, tenant).Scan(&seq, &anterior, &ultimo)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err = tx.Exec(ctx, `INSERT INTO acesso_log_cabeca (tenant_id, seq, hash, criado_em) VALUES ($1, 0, $2, 'epoch') ON CONFLICT (tenant_id) DO NOTHING`, tenant, HashZero()); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, lerCabeca, tenant).Scan(&seq, &anterior, &ultimo)
	}
	if err != nil {
		return err
	}
	instante := agora()
	if instante.Before(ultimo) {
		instante = ultimo
	}
	lote := &pgx.Batch{}
	for i := range linhas {
		l := linhas[i]
		if l.TenantID != tenant {
			return errors.New("acessolog: linhas de empresas diferentes na mesma gravação")
		}
		seq++
		l.ID, l.Seq, l.CriadoEm, l.HashAnterior = uuid.Must(uuid.NewV7()), seq, instante, anterior
		l.Hash = CalcularHash(anterior, l)
		anterior = l.Hash
		var classes any
		if len(l.Classes) > 0 {
			classes = l.Classes
		}
		var filtros any
		if len(l.FiltrosHash) > 0 {
			filtros = l.FiltrosHash
		}
		var qtd any
		if l.Quantidade != nil {
			qtd = *l.Quantidade
		}
		lote.Queue(sqlInserir, l.ID, l.TenantID, l.Seq, l.CriadoEm, l.AtorTipo, nuloU(l.AtorID), nuloU(l.UsuarioID), l.Canal, nuloT(l.App), nuloU(l.AparelhoID),
			nuloT(l.IPMascarado), l.Evento, nuloT(l.Dominio), nuloU(l.EntidadeID), qtd, classes, filtros, nuloU(l.DecisaoID), nuloT(l.Motivo), l.Emergencia, l.HashAnterior, l.Hash)
	}
	res := tx.SendBatch(ctx, lote)
	for range linhas {
		if _, err := res.Exec(); err != nil {
			_ = res.Close()
			return err
		}
	}
	if err := res.Close(); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE acesso_log_cabeca SET seq = $2, hash = $3, criado_em = $4, atualizado_em = now() WHERE tenant_id = $1`, tenant, seq, anterior, instante)
	return err
}

// RequisicaoEmergencia anota, de forma SÍNCRONA, uma requisição feita em acesso de emergência (PERM-26): nenhuma sai sem rastro. Quem chama é o
// middleware da API. Se a trilha falhar, a requisição não chega ao serviço.
func RequisicaoEmergencia(ctx context.Context, operacao, caminho string) error {
	dominio, _, _ := strings.Cut(strings.TrimPrefix(caminho, "/"), "/")
	e := EventoAcesso{Tipo: EventoEmergencia, Dominio: Codigo(dominio, "api"), Motivo: Codigo(operacao, "requisicao"), Emergencia: true}
	return gravarAgora(ctx, e)
}

func gravarAgora(ctx context.Context, e EventoAcesso) error {
	l, err := linhaDe(ctx, e)
	if err != nil {
		return err
	}
	fila.mu.Lock()
	d := fila.banco
	fila.mu.Unlock()
	if d == nil {
		return errors.New("acessolog: sem banco ligado")
	}
	return d.Tx(ctx, func(tx pgx.Tx) error { return anexar(ctx, tx, []Linha{l}) })
}
