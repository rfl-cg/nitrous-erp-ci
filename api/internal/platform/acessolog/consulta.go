package acessolog

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// ItemTrilha é uma linha da trilha como a tela e o MCP a mostram: ids, contagens e códigos; o nome vem do cadastro da pessoa (só para o auditor).
type ItemTrilha struct {
	ID          uuid.UUID `json:"id"`
	Seq         int64     `json:"seq"`
	CriadoEm    time.Time `json:"criado_em"`
	Evento      string    `json:"evento"`
	AtorTipo    string    `json:"ator_tipo"`
	UsuarioID   uuid.UUID `json:"usuario_id,omitempty"`
	UsuarioNome string    `json:"usuario_nome,omitempty"`
	Canal       string    `json:"canal"`
	App         string    `json:"app,omitempty"`
	IP          string    `json:"ip,omitempty" doc:"Só o começo da rede (mascarado na gravação)"`
	Dominio     string    `json:"dominio,omitempty"`
	EntidadeID  uuid.UUID `json:"entidade_id,omitempty"`
	Quantidade  *int      `json:"quantidade,omitempty"`
	Classes     []string  `json:"classes,omitempty"`
	DecisaoID   uuid.UUID `json:"decisao_id,omitempty"`
	Motivo      string    `json:"motivo,omitempty" doc:"Código do motivo, nunca texto digitado"`
	Emergencia  bool      `json:"emergencia"`
	Hash        string    `json:"hash" doc:"Os 16 primeiros caracteres do hash da linha (hexadecimal)"`
}

// PaginaTrilha é a lista paginada da trilha.
type PaginaTrilha struct {
	Items   []ItemTrilha `json:"items"`
	Total   int          `json:"total"`
	Page    int          `json:"page"`
	PerPage int          `json:"per_page"`
}

// FiltroTrilha filtra a lista do auditor. De e Ate são instantes (o service converte as datas de Brasília).
type FiltroTrilha struct {
	De, Ate    *time.Time
	Evento     string
	UsuarioID  uuid.UUID
	Dominio    string
	Canal      string
	Emergencia bool // só as linhas de emergência
	Page       int
	PerPage    int
}

const colunasTrilha = `l.id, l.seq, l.criado_em, l.evento, l.ator_tipo, l.usuario_id, coalesce(u.nome, ''), l.canal, coalesce(l.app, ''), coalesce(l.ip_mascarado, ''),
	coalesce(l.dominio, ''), l.entidade_id, l.quantidade, l.classes, l.decisao_id, coalesce(l.motivo, ''), l.emergencia, l.hash`

func lerItem(r pgx.Rows) (ItemTrilha, error) {
	var it ItemTrilha
	var usuario, entidade, decisao *uuid.UUID
	var h []byte
	if err := r.Scan(&it.ID, &it.Seq, &it.CriadoEm, &it.Evento, &it.AtorTipo, &usuario, &it.UsuarioNome, &it.Canal, &it.App, &it.IP,
		&it.Dominio, &entidade, &it.Quantidade, &it.Classes, &decisao, &it.Motivo, &it.Emergencia, &h); err != nil {
		return it, err
	}
	if usuario != nil {
		it.UsuarioID = *usuario
	}
	if entidade != nil {
		it.EntidadeID = *entidade
	}
	if decisao != nil {
		it.DecisaoID = *decisao
	}
	it.Hash = hex.EncodeToString(h)[:16]
	return it, nil
}

// Listar devolve a trilha da empresa da transação, mais recente primeiro. Quem chama confere a permissão de auditor (config.seguranca).
func Listar(ctx context.Context, tx pgx.Tx, f FiltroTrilha) (PaginaTrilha, error) {
	jan := db.NovaJanela(f.Page, f.PerPage, 50, 200)
	out := PaginaTrilha{Items: []ItemTrilha{}, Page: jan.Page, PerPage: jan.Per}
	c := db.NovasCondicoes()
	if f.De != nil {
		c.Add("l.criado_em >= ?", *f.De)
	}
	if f.Ate != nil {
		c.Add("l.criado_em < ?", *f.Ate)
	}
	if f.Evento != "" {
		c.Add("l.evento = ?", f.Evento)
	}
	if f.UsuarioID != uuid.Nil {
		c.Add("l.usuario_id = ?", f.UsuarioID)
	}
	if f.Dominio != "" {
		c.Add("l.dominio = ?", f.Dominio)
	}
	if f.Canal != "" {
		c.Add("l.canal = ?", f.Canal)
	}
	if f.Emergencia {
		c.Onde = append(c.Onde, "l.emergencia")
	}
	return paginar(ctx, tx, c, jan, out)
}

// MeuHistorico é a trilha de UMA pessoa: o que ela mesma fez (o titular pode pedir o próprio histórico, §20.5). O filtro é do servidor:
// quem chama passa a pessoa do principal e nunca um id de entrada.
func MeuHistorico(ctx context.Context, tx pgx.Tx, pessoa uuid.UUID, de, ate *time.Time, page, perPage int) (PaginaTrilha, error) {
	jan := db.NovaJanela(page, perPage, 50, 200)
	out := PaginaTrilha{Items: []ItemTrilha{}, Page: jan.Page, PerPage: jan.Per}
	c := db.NovasCondicoes()
	c.Add("l.usuario_id = ?", pessoa)
	if de != nil {
		c.Add("l.criado_em >= ?", *de)
	}
	if ate != nil {
		c.Add("l.criado_em < ?", *ate)
	}
	return paginar(ctx, tx, c, jan, out)
}

func paginar(ctx context.Context, tx pgx.Tx, c *db.Condicoes, jan db.Janela, out PaginaTrilha) (PaginaTrilha, error) {
	onde := ""
	if len(c.Onde) > 0 {
		onde = " WHERE " + strings.Join(c.Onde, " AND ")
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM acesso_log l`+onde, c.Args...).Scan(&out.Total); err != nil {
		return out, err
	}
	limite, args := jan.SQLParam(c.Proximo())
	rows, err := tx.Query(ctx, `SELECT `+colunasTrilha+` FROM acesso_log l LEFT JOIN users u ON u.id = l.usuario_id`+onde+` ORDER BY l.criado_em DESC, l.seq DESC`+limite, append(c.Args, args...)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		it, err := lerItem(rows)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, it)
	}
	return out, rows.Err()
}

// ---- Integridade ----

// Motivos de uma cadeia quebrada (códigos estáveis).
const (
	QuebraHash         = "hash_diferente"      // a linha foi alterada
	QuebraEncadeamento = "encadeamento"        // o hash anterior não é o da linha de antes
	QuebraLacuna       = "lacuna"              // faltam linhas entre duas
	QuebraPredecessor  = "predecessor_ausente" // nem a linha de antes nem uma âncora a cobrem
	QuebraAncora       = "ancora_diferente"    // a âncora do dia não bate com a linha
	QuebraQuantidade   = "ancora_quantidade"   // o dia tem menos linhas do que a âncora guardou
)

// ElloQuebrado é o primeiro ponto onde a cadeia não fecha.
type ElloQuebrado struct {
	Seq      int64     `json:"seq"`
	ID       uuid.UUID `json:"id,omitempty"`
	CriadoEm time.Time `json:"criado_em,omitempty"`
	Motivo   string    `json:"motivo" enum:"hash_diferente,encadeamento,lacuna,predecessor_ausente,ancora_diferente,ancora_quantidade"`
}

// IntegridadeTrilha é o resultado da verificação.
type IntegridadeTrilha struct {
	Integro      bool          `json:"integro"`
	De           time.Time     `json:"de"`
	Ate          time.Time     `json:"ate"`
	Verificadas  int           `json:"verificadas" doc:"Linhas recalculadas no período"`
	Ancoras      int           `json:"ancoras" doc:"Âncoras diárias conferidas"`
	PontoInicial string        `json:"ponto_inicial" enum:"zero,linha,ancora,vazio" doc:"Como o primeiro elo do período foi conferido: início da cadeia, a linha de antes ou a âncora do dia (a linha de antes já foi expurgada)"`
	Primeiro     *ElloQuebrado `json:"primeiro_elo_quebrado,omitempty"`
}

// MaxPeriodoIntegridade é o maior período de uma verificação.
const MaxPeriodoIntegridade = 400 * 24 * time.Hour

// Verificar recalcula a cadeia da empresa da transação no intervalo [de, ate) e confere as âncoras dos dias dele. Devolve «íntegro» ou o
// primeiro elo quebrado. Quem chama confere a permissão (config.seguranca).
func Verificar(ctx context.Context, tx pgx.Tx, de, ate time.Time) (IntegridadeTrilha, error) {
	out := IntegridadeTrilha{De: de, Ate: ate, PontoInicial: "vazio"}
	if !ate.After(de) || ate.Sub(de) > MaxPeriodoIntegridade {
		return out, apperr.InvalidMsg("Informe um período de até 400 dias.")
	}
	quebra := func(seq int64, id uuid.UUID, em time.Time, motivo string) {
		if out.Primeiro == nil {
			out.Primeiro = &ElloQuebrado{Seq: seq, ID: id, CriadoEm: em, Motivo: motivo}
		}
	}
	// o que a primeira linha do período deve ter como hash anterior
	var primeiraSeq int64
	var esperado []byte
	err := tx.QueryRow(ctx, `SELECT seq FROM acesso_log WHERE criado_em >= $1 AND criado_em < $2 ORDER BY seq LIMIT 1`, de, ate).Scan(&primeiraSeq)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if err == nil {
		switch {
		case primeiraSeq == 1:
			esperado, out.PontoInicial = HashZero(), "zero"
		default:
			e := tx.QueryRow(ctx, `SELECT hash FROM acesso_log WHERE seq = $1 ORDER BY criado_em LIMIT 1`, primeiraSeq-1).Scan(&esperado)
			if errors.Is(e, pgx.ErrNoRows) {
				e = tx.QueryRow(ctx, `SELECT ultimo_hash FROM acesso_log_ancoras WHERE ultimo_seq = $1`, primeiraSeq-1).Scan(&esperado)
				out.PontoInicial = "ancora"
			} else {
				out.PontoInicial = "linha"
			}
			if errors.Is(e, pgx.ErrNoRows) {
				esperado = nil
				quebra(primeiraSeq, uuid.Nil, time.Time{}, QuebraPredecessor)
			} else if e != nil {
				return out, e
			}
		}
		if err := varrerCadeia(ctx, tx, de, ate, primeiraSeq, esperado, &out, quebra); err != nil {
			return out, err
		}
	}
	if err := conferirAncoras(ctx, tx, de, ate, &out, quebra); err != nil {
		return out, err
	}
	out.Integro = out.Primeiro == nil
	return out, nil
}

func varrerCadeia(ctx context.Context, tx pgx.Tx, de, ate time.Time, primeiraSeq int64, esperado []byte, out *IntegridadeTrilha, quebra func(int64, uuid.UUID, time.Time, string)) error {
	rows, err := tx.Query(ctx, `SELECT id, tenant_id, seq, criado_em, ator_tipo, ator_id, usuario_id, canal, app, aparelho_id, ip_mascarado, evento, dominio, entidade_id,
		quantidade, classes, filtros_hash, decisao_id, motivo, emergencia, hash_anterior, hash FROM acesso_log WHERE criado_em >= $1 AND criado_em < $2 ORDER BY seq`, de, ate)
	if err != nil {
		return err
	}
	defer rows.Close()
	proxima := primeiraSeq
	for rows.Next() {
		var l Linha
		var ator, usuario, aparelho, entidade, decisao *uuid.UUID
		var app, ip, dominio, motivo *string
		if err := rows.Scan(&l.ID, &l.TenantID, &l.Seq, &l.CriadoEm, &l.AtorTipo, &ator, &usuario, &l.Canal, &app, &aparelho, &ip, &l.Evento, &dominio, &entidade,
			&l.Quantidade, &l.Classes, &l.FiltrosHash, &decisao, &motivo, &l.Emergencia, &l.HashAnterior, &l.Hash); err != nil {
			return err
		}
		for dst, src := range map[*uuid.UUID]*uuid.UUID{&l.AtorID: ator, &l.UsuarioID: usuario, &l.AparelhoID: aparelho, &l.EntidadeID: entidade, &l.DecisaoID: decisao} {
			if src != nil {
				*dst = *src
			}
		}
		for dst, src := range map[*string]*string{&l.App: app, &l.IPMascarado: ip, &l.Dominio: dominio, &l.Motivo: motivo} {
			if src != nil {
				*dst = *src
			}
		}
		out.Verificadas++
		switch {
		case l.Seq != proxima:
			quebra(l.Seq, l.ID, l.CriadoEm, QuebraLacuna)
			proxima = l.Seq
		case esperado != nil && !bytes.Equal(l.HashAnterior, esperado):
			quebra(l.Seq, l.ID, l.CriadoEm, QuebraEncadeamento)
		}
		if !bytes.Equal(CalcularHash(l.HashAnterior, l), l.Hash) {
			quebra(l.Seq, l.ID, l.CriadoEm, QuebraHash)
		}
		esperado = l.Hash // o elo seguinte é conferido contra o que está gravado
		proxima = l.Seq + 1
	}
	return rows.Err()
}

func conferirAncoras(ctx context.Context, tx pgx.Tx, de, ate time.Time, out *IntegridadeTrilha, quebra func(int64, uuid.UUID, time.Time, string)) error {
	rows, err := tx.Query(ctx, `SELECT a.ultimo_seq, a.ultimo_hash, a.quantidade, l.hash,
		(SELECT count(*) FROM acesso_log x WHERE x.criado_em >= (a.dia::timestamp AT TIME ZONE 'America/Sao_Paulo') AND x.criado_em < ((a.dia + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo'))
		FROM acesso_log_ancoras a LEFT JOIN LATERAL (SELECT hash FROM acesso_log WHERE seq = a.ultimo_seq ORDER BY criado_em LIMIT 1) l ON true
		WHERE a.dia >= ($1::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date AND a.dia <= ($2::timestamptz AT TIME ZONE 'America/Sao_Paulo')::date ORDER BY a.ultimo_seq`, de, ate)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var seq, qtd, noDia int64
		var ultimo, hash []byte
		if err := rows.Scan(&seq, &ultimo, &qtd, &hash, &noDia); err != nil {
			return err
		}
		out.Ancoras++
		if hash == nil { // a linha já foi expurgada com a partição: a âncora é o que resta
			continue
		}
		if !bytes.Equal(hash, ultimo) {
			quebra(seq, uuid.Nil, time.Time{}, QuebraAncora)
		} else if noDia < qtd {
			quebra(seq, uuid.Nil, time.Time{}, QuebraQuantidade)
		}
	}
	return rows.Err()
}

// ---- Retenção por empresa ----

// ConfigTrilha é a retenção escolhida pela empresa.
type ConfigTrilha struct {
	RetencaoMeses int  `json:"retencao_meses" minimum:"6" maximum:"60" doc:"Quanto tempo a trilha de acesso fica guardada (6 a 60 meses; padrão 12). O expurgo só roda se a plataforma o ligar."`
	Definida      bool `json:"definida" doc:"Falso enquanto a empresa não escolheu (vale o padrão)"`
}

// LerConfig devolve a retenção da empresa da transação.
func LerConfig(ctx context.Context, tx pgx.Tx) (ConfigTrilha, error) {
	c := ConfigTrilha{RetencaoMeses: RetencaoPadraoMeses}
	err := tx.QueryRow(ctx, `SELECT retencao_meses FROM acesso_log_config`).Scan(&c.RetencaoMeses)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	c.Definida = err == nil
	return c, err
}

// SalvarConfig grava a retenção (6 a 60 meses) da empresa da transação.
func SalvarConfig(ctx context.Context, tx pgx.Tx, meses int, por uuid.UUID) (ConfigTrilha, error) {
	if meses < 6 || meses > 60 {
		return ConfigTrilha{}, apperr.InvalidMsg("A retenção vai de 6 a 60 meses.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO acesso_log_config (tenant_id, retencao_meses, atualizado_por) VALUES (app_tenant(), $1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET retencao_meses = EXCLUDED.retencao_meses, atualizado_em = now(), atualizado_por = EXCLUDED.atualizado_por`, meses, nuloU(por)); err != nil {
		return ConfigTrilha{}, err
	}
	return ConfigTrilha{RetencaoMeses: meses, Definida: true}, nil
}
