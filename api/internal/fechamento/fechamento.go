// Package fechamento é o fechamento de período (OE-01): por área (vendas, compras, financeiro, estoque) a empresa
// define uma data, e até ela nada é criado, alterado, estornado ou excluído. Quem tem a permissão de exceção abre
// uma janela curta para si ou para outro usuário, e cada uso fica na auditoria.
// Sem data definida nada muda: o padrão é o comportamento de antes.
package fechamento

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Permissões: definir a data e liberar exceções são ações separadas (o dono pode dar só a segunda ao contador).
const (
	PermDefinir = "config.fechamento"
	PermExcecao = "config.fechamento.excecao"
	// PermVer só lê o estado (MCP-31: o escopo mcp:read leva esta e não as de cima, que também gravam).
	PermVer = "config.fechamento.ver"
)

type Area string

const (
	Vendas     Area = "vendas"
	Compras    Area = "compras"
	Financeiro Area = "financeiro"
	Estoque    Area = "estoque"
)

var areas = []Area{Vendas, Compras, Financeiro, Estoque}

func (a Area) valida() bool {
	for _, x := range areas {
		if x == a {
			return true
		}
	}
	return false
}

func (a Area) rotulo() string {
	switch a {
	case Vendas:
		return "as vendas"
	case Compras:
		return "as compras"
	case Financeiro:
		return "os lançamentos financeiros"
	}
	return "o estoque"
}

// Conferir recusa a operação quando o dia do documento cai dentro do período fechado da área, a menos que o usuário
// tenha uma exceção ativa (o uso é registrado). Roda na transação da operação: recusar desfaz tudo.
func Conferir(ctx context.Context, tx pgx.Tx, area Area, dia time.Time) error {
	return ConferirDia(ctx, tx, area, dia.Format(br.LayoutData))
}

// ConferirDia é o Conferir com a data em AAAA-MM-DD (vazio = sem data, nada a conferir).
func ConferirDia(ctx context.Context, tx pgx.Tx, area Area, dia string) error {
	dia = strings.TrimSpace(dia)
	if len(dia) > 10 {
		//texto:ok data AAAA-MM-DD (ASCII); só é comparada como texto e gravada na auditoria
		dia = dia[:10]
	}
	if dia == "" {
		return nil
	}
	var ate string
	err := tx.QueryRow(ctx, `SELECT bloqueado_ate::text FROM periodo_bloqueios WHERE area = $1`, string(area)).Scan(&ate)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if dia > ate { // AAAA-MM-DD compara como texto
		return nil
	}
	// Sessão OAuth (agente em nome da pessoa) usa a exceção dela; só chave_api fica de fora (OE-01, decisão registrada no BACKLOG).
	if p, ok := authctx.From(ctx); ok && p.UserID != uuid.Nil && p.Tipo != "chave_api" {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM periodo_excecoes WHERE area = $1 AND usuario_id = $2 AND ate > now() AND revogada_em IS NULL
			ORDER BY ate DESC LIMIT 1`, string(area), p.UserID).Scan(&id)
		if err == nil {
			return audit.Log(ctx, tx, "fechamento", id, "excecao_usada", map[string]string{"area": string(area), "data_documento": dia, "bloqueado_ate": ate})
		}
		if err != pgx.ErrNoRows {
			return err
		}
	}
	return apperr.ConflictCode("periodo_fechado", fmt.Sprintf("Período fechado: %s estão bloqueadas até %s (documento de %s). Peça a quem tem permissão para liberar uma exceção.", area.rotulo(), br.DataBR(ate), br.DataBR(dia)))
}

// ---------- Service ----------

type Service struct{ db *db.DB }

func NewService(d *db.DB) *Service { return &Service{db: d} }

type Bloqueio struct {
	Area         string     `json:"area" enum:"vendas,compras,financeiro,estoque"`
	BloqueadoAte *string    `json:"bloqueado_ate" doc:"Data (AAAA-MM-DD) até a qual a área está fechada; vazio: aberta"`
	PorNome      string     `json:"por_nome"`
	AtualizadoEm *time.Time `json:"atualizado_em"`
}

type ExcecaoFechamento struct {
	ID          uuid.UUID `json:"id"`
	Area        string    `json:"area" enum:"vendas,compras,financeiro,estoque"`
	UsuarioID   uuid.UUID `json:"usuario_id"`
	UsuarioNome string    `json:"usuario_nome"`
	Ate         time.Time `json:"ate"`
	Motivo      string    `json:"motivo"`
	CriadaPor   string    `json:"criada_por"`
	CriadaEm    time.Time `json:"criada_em"`
	Ativa       bool      `json:"ativa" doc:"Dentro do prazo e não revogada"`
}

type EstadoFechamento struct {
	AtualizadoEm time.Time           `json:"atualizado_em"`
	Bloqueios    []Bloqueio          `json:"bloqueios"`
	Excecoes     []ExcecaoFechamento `json:"excecoes" doc:"Exceções dos últimos 30 dias (ativas e encerradas)"`
	Hoje         string              `json:"hoje" doc:"Hoje em Brasília: a data de fechamento não passa dela"`
}

type DefinirFechamentoInput struct {
	edicao.Precondicao
	Area         string `json:"area" enum:"vendas,compras,financeiro,estoque"`
	BloqueadoAte string `json:"bloqueado_ate" required:"false" doc:"AAAA-MM-DD, até hoje. Vazio reabre a área"`
}

type AbrirExcecaoInput struct {
	Area      string     `json:"area" enum:"vendas,compras,financeiro,estoque"`
	UsuarioID *uuid.UUID `json:"usuario_id,omitempty" required:"false" doc:"Usuário autorizado a lançar no período fechado. Vazio: o próprio usuário"`
	Minutos   int        `json:"minutos" minimum:"5" maximum:"1440" default:"60" doc:"Quanto tempo a exceção dura (5 a 1440)"`
	Motivo    string     `json:"motivo" minLength:"1" maxLength:"300"`
}

func (s *Service) Obter(ctx context.Context) (EstadoFechamento, error) {
	if err := perms.Require(ctx, PermDefinir+"|"+PermExcecao+"|"+PermVer); err != nil {
		return EstadoFechamento{}, err
	}
	out := EstadoFechamento{Bloqueios: []Bloqueio{}, Excecoes: []ExcecaoFechamento{}, Hoje: br.Hoje()}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.Fechamento.Ler(ctx, tx, &out.AtualizadoEm); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT area, bloqueado_ate::text, por_nome, atualizado_em FROM periodo_bloqueios`)
		if err != nil {
			return err
		}
		por := map[string]Bloqueio{}
		for rows.Next() {
			var b Bloqueio
			var d string
			if err := rows.Scan(&b.Area, &d, &b.PorNome, &b.AtualizadoEm); err != nil {
				rows.Close()
				return err
			}
			b.BloqueadoAte = &d
			por[b.Area] = b
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, a := range areas {
			b, ok := por[string(a)]
			if !ok {
				b = Bloqueio{Area: string(a)}
			}
			out.Bloqueios = append(out.Bloqueios, b)
		}
		rows, err = tx.Query(ctx, `SELECT e.id, e.area, e.usuario_id, u.nome, e.ate, e.motivo, e.criada_por_nome, e.created_at,
				(e.revogada_em IS NULL AND e.ate > now())
			FROM periodo_excecoes e JOIN users u ON u.id = e.usuario_id
			WHERE e.created_at > now() - interval '30 days' ORDER BY e.created_at DESC`)
		if err != nil {
			return err
		}
		out.Excecoes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExcecaoFechamento, error) {
			var e ExcecaoFechamento
			err := r.Scan(&e.ID, &e.Area, &e.UsuarioID, &e.UsuarioNome, &e.Ate, &e.Motivo, &e.CriadaPor, &e.CriadaEm, &e.Ativa)
			return e, err
		})
		return err
	})
	return out, err
}

// Definir muda a data de fechamento de uma área (vazio reabre). Fica na auditoria com o de/para.
func (s *Service) Definir(ctx context.Context, in DefinirFechamentoInput) (EstadoFechamento, error) {
	if err := soSessaoHumana(ctx, PermDefinir); err != nil {
		return EstadoFechamento{}, err
	}
	area := Area(in.Area)
	if !area.valida() {
		return EstadoFechamento{}, apperr.Invalid(map[string]string{"area": "Escolha vendas, compras, financeiro ou estoque."})
	}
	data := strings.TrimSpace(in.BloqueadoAte)
	if data != "" {
		t, ok := br.DataISO(data)
		if !ok {
			return EstadoFechamento{}, apperr.Invalid(map[string]string{"bloqueado_ate": "Data inválida (use AAAA-MM-DD)."})
		}
		data = t.Format(br.LayoutData)
		if data > br.Hoje() {
			return EstadoFechamento{}, apperr.Invalid(map[string]string{"bloqueado_ate": "A data de fechamento não pode ser no futuro."})
		}
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.Fechamento.Conferir(ctx, tx, in.Versao); err != nil {
			return err
		}
		antes, err := DefinirNaTx(ctx, tx, area, data)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fechamento", uuid.Must(uuid.NewV7()), "fechamento_alterado", map[string]any{"area": in.Area, "de": antes, "para": texto.Nulo(data)})
	})
	if err != nil {
		return EstadoFechamento{}, err
	}
	return s.Obter(ctx)
}

// DefinirNaTx grava a data de fechamento de uma área na transação dada (vazio reabre) e devolve a data anterior. Não confere
// permissão nem versão: quem chama decide quem pode (o portal do contador, CT-07, usa a mesma tabela do OE-01).
func DefinirNaTx(ctx context.Context, tx pgx.Tx, area Area, data string) (antes *string, err error) {
	p := authctx.Atual(ctx)
	var a string
	if err := tx.QueryRow(ctx, `SELECT bloqueado_ate::text FROM periodo_bloqueios WHERE area = $1 FOR UPDATE`, string(area)).Scan(&a); err == nil {
		antes = &a
	} else if err != pgx.ErrNoRows {
		return nil, err
	}
	if data == "" {
		if _, err := tx.Exec(ctx, `DELETE FROM periodo_bloqueios WHERE area = $1`, string(area)); err != nil {
			return nil, err
		}
	} else if _, err := tx.Exec(ctx, `INSERT INTO periodo_bloqueios (tenant_id, area, bloqueado_ate, por_id, por_nome)
		VALUES (app_tenant(), $1, $2::date, $3, $4)
		ON CONFLICT (tenant_id, area) DO UPDATE SET bloqueado_ate = EXCLUDED.bloqueado_ate, por_id = EXCLUDED.por_id, por_nome = EXCLUDED.por_nome, atualizado_em = now()`,
		string(area), data, num.UUIDOuNil(p.AtorID()), p.Nome); err != nil {
		return nil, err
	}
	var versao time.Time
	if err := edicao.Fechamento.Avancar(ctx, tx, &versao); err != nil {
		return nil, err
	}
	return antes, nil
}

// Areas devolve as quatro áreas do fechamento.
func Areas() []Area { return append([]Area(nil), areas...) }

// BloqueadoAte devolve a data (AAAA-MM-DD) até a qual a área está fechada; vazio = aberta.
func BloqueadoAte(ctx context.Context, tx pgx.Tx, area Area) (string, error) {
	var a string
	err := tx.QueryRow(ctx, `SELECT bloqueado_ate::text FROM periodo_bloqueios WHERE area = $1`, string(area)).Scan(&a)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return a, err
}

// AbrirExcecao deixa um usuário (por padrão, quem pede) lançar no período fechado de uma área por alguns minutos.
func (s *Service) AbrirExcecao(ctx context.Context, in AbrirExcecaoInput) (ExcecaoFechamento, error) {
	if err := soSessaoHumana(ctx, PermExcecao); err != nil {
		return ExcecaoFechamento{}, err
	}
	area := Area(in.Area)
	f := apperr.Fields{}
	if !area.valida() {
		f.Add("area", "Escolha vendas, compras, financeiro ou estoque.")
	}
	motivo := strings.TrimSpace(in.Motivo)
	if motivo == "" {
		f.Add("motivo", "Informe o motivo da exceção.")
	}
	minutos := in.Minutos
	if minutos == 0 {
		minutos = 60
	}
	if minutos < 5 || minutos > 1440 {
		f.Add("minutos", "A exceção dura de 5 minutos a 24 horas.")
	}
	if err := f.Err(); err != nil {
		return ExcecaoFechamento{}, err
	}
	p := authctx.Atual(ctx)
	alvo := p.UserID
	if in.UsuarioID != nil {
		alvo = *in.UsuarioID
	}
	if alvo == uuid.Nil {
		return ExcecaoFechamento{}, apperr.Invalid(map[string]string{"usuario_id": "Escolha o usuário que vai receber a exceção."})
	}
	id := uuid.Must(uuid.NewV7())
	var out ExcecaoFechamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND ativo)`, alvo).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid(map[string]string{"usuario_id": "Usuário não encontrado."})
		}
		if _, err := tx.Exec(ctx, `INSERT INTO periodo_excecoes (id, tenant_id, area, usuario_id, ate, motivo, criada_por_id, criada_por_nome)
			VALUES ($1, app_tenant(), $2, $3, now() + make_interval(mins => $4), $5, $6, $7)`, id, in.Area, alvo, minutos, motivo, num.UUIDOuNil(p.AtorID()), p.Nome); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT e.id, e.area, e.usuario_id, u.nome, e.ate, e.motivo, e.criada_por_nome, e.created_at, true
			FROM periodo_excecoes e JOIN users u ON u.id = e.usuario_id WHERE e.id = $1`, id).
			Scan(&out.ID, &out.Area, &out.UsuarioID, &out.UsuarioNome, &out.Ate, &out.Motivo, &out.CriadaPor, &out.CriadaEm, &out.Ativa); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fechamento", id, "excecao_aberta", map[string]any{"area": in.Area, "usuario_id": alvo, "usuario": out.UsuarioNome, "minutos": minutos, "motivo": motivo})
	})
	return out, err
}

// RevogarExcecao encerra uma exceção antes do prazo.
func (s *Service) RevogarExcecao(ctx context.Context, id uuid.UUID) error {
	if err := soSessaoHumana(ctx, PermExcecao); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var area string
		err := tx.QueryRow(ctx, `UPDATE periodo_excecoes SET revogada_em = now() WHERE id = $1 AND revogada_em IS NULL RETURNING area`, id).Scan(&area)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Exceção")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fechamento", id, "excecao_revogada", map[string]string{"area": area})
	})
}

// soSessaoHumana: fechar, reabrir e abrir exceção são decisões de uma pessoa logada; chave de API e OAuth (agentes) nunca,
// mesmo que a permissão tenha vindo no escopo.
func soSessaoHumana(ctx context.Context, perm string) error {
	return perms.RequireHumano(ctx, perm, "Somente um usuário conectado pode alterar o fechamento de período.")
}
