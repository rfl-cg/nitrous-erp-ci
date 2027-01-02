package liberacao

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
)

// Console é o que as rotas do dono pedem da plataforma: quem é o dono e a auditoria na mesma transação.
type Console interface {
	Dono(ctx context.Context) (plataforma.Dono, error)
	AuditarTx(ctx context.Context, tx pgx.Tx, d plataforma.Dono, a plataforma.Acao) error
}

const (
	porPaginaPadrao = 25
	porPaginaTeto   = 200
)

// ObservacaoLiberacao é um dia de uso de um serviço que a empresa não tem.
type ObservacaoLiberacao struct {
	EmpresaID  uuid.UUID `json:"empresa_id"`
	Empresa    string    `json:"empresa"`
	Servico    string    `json:"servico"`
	Canal      string    `json:"canal" enum:"http,mcp,job"`
	Dia        string    `json:"dia" format:"date"`
	Contagem   int64     `json:"contagem" doc:"Operações (pedidos ou rodadas de fundo) que usaram o serviço naquele dia"`
	PrimeiroEm time.Time `json:"primeiro_em"`
	UltimoEm   time.Time `json:"ultimo_em"`
}

type ObservacaoLiberacaoPagina struct {
	Itens  []ObservacaoLiberacao `json:"itens"`
	Total  int                   `json:"total"`
	Pagina int                   `json:"pagina"`
	PorPag int                   `json:"por_pagina"`
}

// FiltroObservacoes filtra a lista; campo vazio não filtra.
type FiltroObservacoes struct {
	Empresa        uuid.UUID
	Servico, Canal string
	De, Ate        *time.Time
	Pagina, PorPag int
}

// LiberacaoServico é uma liberação de serviço dada a uma empresa.
type LiberacaoServico struct {
	ID              uuid.UUID  `json:"id"`
	EmpresaID       uuid.UUID  `json:"empresa_id"`
	Empresa         string     `json:"empresa"`
	Servico         string     `json:"servico" doc:"Código do serviço, ou * para todos"`
	Origem          string     `json:"origem" enum:"adicional,manual,cupom"`
	Ate             *time.Time `json:"ate,omitempty" doc:"Vazio: sem prazo"`
	Motivo          string     `json:"motivo"`
	CriadoEm        time.Time  `json:"criado_em"`
	RevogadoEm      *time.Time `json:"revogado_em,omitempty"`
	RevogacaoMotivo string     `json:"revogacao_motivo,omitempty"`
}

type LiberacaoServicoPagina struct {
	Itens  []LiberacaoServico `json:"itens"`
	Total  int                `json:"total"`
	Pagina int                `json:"pagina"`
	PorPag int                `json:"por_pagina"`
}

type FiltroLiberacoes struct {
	Empresa         uuid.UUID
	Servico, Origem string
	Retiradas       bool
	Pagina, PorPag  int
}

type ConcederLiberacaoEntrada struct {
	EmpresaID uuid.UUID  `json:"empresa_id"`
	Servico   string     `json:"servico" doc:"Código do serviço, ou * para todos"`
	Origem    string     `json:"origem,omitempty" enum:"adicional,manual" default:"manual"`
	Ate       *time.Time `json:"ate,omitempty"`
	Motivo    string     `json:"motivo" minLength:"10" maxLength:"300"`
}

type RetirarLiberacaoEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

// Observacoes lista o que seria bloqueado.
func (s *Service) Observacoes(ctx context.Context, f FiltroObservacoes) (ObservacaoLiberacaoPagina, error) {
	out := ObservacaoLiberacaoPagina{Itens: []ObservacaoLiberacao{}}
	if _, err := s.console.Dono(ctx); err != nil {
		return out, err
	}
	j := db.NovaJanela(f.Pagina, f.PorPag, porPaginaPadrao, porPaginaTeto)
	out.Pagina, out.PorPag = j.Page, j.Per
	c := db.NovasCondicoes()
	if f.Empresa != uuid.Nil {
		c.Add("o.empresa_id = ?", f.Empresa)
	}
	if f.Servico != "" {
		c.Add("o.servico = ?", f.Servico)
	}
	if f.Canal != "" {
		c.Add("o.canal = ?", f.Canal)
	}
	if f.De != nil {
		c.Add("o.dia >= ?::date", f.De.Format(time.DateOnly))
	}
	if f.Ate != nil {
		c.Add("o.dia <= ?::date", f.Ate.Format(time.DateOnly))
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// x:ok sql: as condições são literais do código; os valores vão como parâmetros
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_liberacao_observacoes o `+c.Clausula(), c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		// x:ok sql: idem; LIMIT e OFFSET são inteiros da Janela
		rows, err := tx.Query(ctx, `SELECT o.empresa_id, coalesce(t.nome, ''), o.servico, o.canal, to_char(o.dia, 'YYYY-MM-DD'), o.contagem, o.primeiro_em, o.ultimo_em
			FROM plataforma_liberacao_observacoes o LEFT JOIN app_console_tenants() t ON t.id = o.empresa_id `+c.Clausula()+
			` ORDER BY o.dia DESC, o.contagem DESC, o.empresa_id, o.servico, o.canal`+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ObservacaoLiberacao, error) {
			var x ObservacaoLiberacao
			err := r.Scan(&x.EmpresaID, &x.Empresa, &x.Servico, &x.Canal, &x.Dia, &x.Contagem, &x.PrimeiroEm, &x.UltimoEm)
			return x, err
		})
		return err
	})
	return out, err
}

const colunasLiberacao = `l.id, l.empresa_id, coalesce(t.nome, ''), l.servico, l.origem, l.ate, l.motivo, l.criado_em, l.revogado_em, coalesce(l.revogacao_motivo, '')`

func lerLiberacao(r pgx.CollectableRow) (LiberacaoServico, error) {
	var x LiberacaoServico
	err := r.Scan(&x.ID, &x.EmpresaID, &x.Empresa, &x.Servico, &x.Origem, &x.Ate, &x.Motivo, &x.CriadoEm, &x.RevogadoEm, &x.RevogacaoMotivo)
	return x, err
}

// Liberacoes lista as liberações vigentes; as retiradas e as vencidas só quando pedidas.
func (s *Service) Liberacoes(ctx context.Context, f FiltroLiberacoes) (LiberacaoServicoPagina, error) {
	out := LiberacaoServicoPagina{Itens: []LiberacaoServico{}}
	if _, err := s.console.Dono(ctx); err != nil {
		return out, err
	}
	j := db.NovaJanela(f.Pagina, f.PorPag, porPaginaPadrao, porPaginaTeto)
	out.Pagina, out.PorPag = j.Page, j.Per
	c := db.NovasCondicoes()
	if !f.Retiradas {
		c.Raw("l.revogado_em IS NULL")
		c.Add("(l.ate IS NULL OR l.ate > ?)", s.Agora())
	}
	if f.Empresa != uuid.Nil {
		c.Add("l.empresa_id = ?", f.Empresa)
	}
	if f.Servico != "" {
		c.Add("l.servico = ?", f.Servico)
	}
	if f.Origem != "" {
		c.Add("l.origem = ?", f.Origem)
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// x:ok sql: as condições são literais do código; os valores vão como parâmetros
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_liberacoes l `+c.Clausula(), c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		// x:ok sql: idem; LIMIT e OFFSET são inteiros da Janela
		rows, err := tx.Query(ctx, `SELECT `+colunasLiberacao+` FROM plataforma_liberacoes l LEFT JOIN app_console_tenants() t ON t.id = l.empresa_id `+
			c.Clausula()+` ORDER BY l.criado_em DESC, l.id DESC`+j.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Itens, err = pgx.CollectRows(rows, lerLiberacao)
		return err
	})
	return out, err
}

func lerUma(ctx context.Context, tx pgx.Tx, id uuid.UUID) (LiberacaoServico, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasLiberacao+` FROM plataforma_liberacoes l LEFT JOIN app_console_tenants() t ON t.id = l.empresa_id WHERE l.id = $1`, id) // x:ok sql: colunas constantes
	if err != nil {
		return LiberacaoServico{}, err
	}
	return pgx.CollectExactlyOneRow(rows, lerLiberacao)
}

// Conceder libera um serviço (ou todos) para uma empresa, com motivo e auditoria.
func (s *Service) Conceder(ctx context.Context, in ConcederLiberacaoEntrada) (LiberacaoServico, error) {
	var out LiberacaoServico
	d, err := s.console.Dono(ctx)
	if err != nil {
		return out, err
	}
	if in.Origem == "" {
		in.Origem = "manual"
	}
	f := apperr.Fields{}
	motivo := plataforma.ExigirMotivo(f, in.Motivo)
	servico := strings.TrimSpace(in.Servico)
	if in.Ate != nil && !in.Ate.After(s.Agora()) {
		f.Add("ate", "Informe uma data futura, ou deixe em branco para não ter prazo.")
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var nome string
		if err := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, in.EmpresaID).Scan(&nome); errors.Is(err, pgx.ErrNoRows) {
			return apperr.Invalid(map[string]string{"empresa_id": "Escolha uma empresa cadastrada."})
		} else if err != nil {
			return err
		}
		if servico != Todos {
			var existe bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_servicos WHERE codigo = $1)`, servico).Scan(&existe); err != nil {
				return err
			}
			if !existe {
				return apperr.Invalid(map[string]string{"servico": "Escolha um serviço do catálogo."})
			}
		}
		// a vencida dá lugar à nova; a que ainda vale precisa ser retirada antes
		if _, err := tx.Exec(ctx, `UPDATE plataforma_liberacoes SET revogado_em = $4, revogado_por = $5, revogacao_motivo = 'Prazo encerrado'
			WHERE empresa_id = $1 AND servico = $2 AND origem = $3 AND revogado_em IS NULL AND ate <= $4`, in.EmpresaID, servico, in.Origem, s.Agora(), d.UserID); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_liberacoes (id, empresa_id, servico, origem, ate, motivo, criado_por) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (empresa_id, servico, origem) WHERE revogado_em IS NULL DO NOTHING`, id, in.EmpresaID, servico, in.Origem, in.Ate, motivo, d.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("A empresa já tem essa liberação. Retire a atual antes de conceder outra.")
		}
		if out, err = lerUma(ctx, tx, id); err != nil {
			return err
		}
		return s.console.AuditarTx(ctx, tx, d, plataforma.Acao{Nome: "liberacao.conceder", AlvoTipo: "empresa", EmpresaID: in.EmpresaID, AlvoNome: nome, Motivo: motivo,
			Dados: map[string]any{"servico": servico, "origem": in.Origem, "ate": in.Ate}})
	})
	if err == nil {
		s.Invalidar()
	}
	return out, err
}

// Retirar encerra uma liberação, com motivo e auditoria. A linha fica no histórico.
func (s *Service) Retirar(ctx context.Context, id uuid.UUID, in RetirarLiberacaoEntrada) (LiberacaoServico, error) {
	var out LiberacaoServico
	d, err := s.console.Dono(ctx)
	if err != nil {
		return out, err
	}
	f := apperr.Fields{}
	motivo := plataforma.ExigirMotivo(f, in.Motivo)
	if err := f.Err(); err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE plataforma_liberacoes SET revogado_em = $2, revogado_por = $3, revogacao_motivo = $4 WHERE id = $1 AND revogado_em IS NULL`,
			id, s.Agora(), d.UserID, motivo)
		if err != nil {
			return err
		}
		out, err = lerUma(ctx, tx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Liberação")
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("Essa liberação já foi retirada.")
		}
		return s.console.AuditarTx(ctx, tx, d, plataforma.Acao{Nome: "liberacao.retirar", AlvoTipo: "empresa", EmpresaID: out.EmpresaID, AlvoNome: out.Empresa, Motivo: motivo,
			Dados: map[string]any{"servico": out.Servico, "origem": out.Origem}})
	})
	if err == nil {
		s.Invalidar()
	}
	return out, err
}
