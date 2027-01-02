package eventos

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// Service lê os eventos da empresa (quem tem a permissão config.eventos). Handler HTTP e ferramenta MCP chamam o mesmo método.
type Service struct{ db *db.DB }

func NewService(d *db.DB) *Service { return &Service{db: d} }

const permVer = "config.eventos"

// Filtro da listagem. Tipo aceita o nome inteiro (venda.criada) ou só o prefixo até o ponto (venda).
type Filtro struct {
	Tipo       string
	Agregado   string
	AgregadoID uuid.UUID
	Apos       int64 // só eventos com seq maior (leitura incremental: guarde o maior seq recebido)
	Page       int
	PerPage    int
}

type PaginaEventos struct {
	Items   []EventoSistema `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

// Listar devolve os eventos mais recentes primeiro.
func (s *Service) Listar(ctx context.Context, f Filtro) (PaginaEventos, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return PaginaEventos{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 500)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := PaginaEventos{Items: []EventoSistema{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes("true")
		if f.Tipo != "" {
			if strings.Contains(f.Tipo, ".") {
				c.Add("tipo = ?", f.Tipo)
			} else {
				c.Add("tipo LIKE ?", db.EscaparLike(f.Tipo)+".%")
			}
		}
		if f.Agregado != "" {
			c.Add("agregado = ?", f.Agregado)
		}
		if f.AgregadoID != uuid.Nil {
			c.Add("agregado_id = ?", f.AgregadoID)
		}
		if f.Apos > 0 {
			c.Add("seq > ?", f.Apos)
		}
		// S-04: quem só acessa algumas lojas não lê eventos de outras (eventos sem loja, como os cadastros, valem para todos).
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if restrito {
			c.Add("(loja_id IS NULL OR loja_id = ANY(?))", lojas)
		}
		cond := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM eventos WHERE `+cond, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT id, tenant_id, seq, tipo, versao, agregado, agregado_id, loja_id, coalesce(ator_tipo, ''), coalesce(ator_nome, ''), canal, carga, ocorrido_em
			FROM eventos WHERE `+cond+` ORDER BY seq DESC`+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (EventoSistema, error) {
			var e EventoSistema
			err := r.Scan(&e.ID, &e.TenantID, &e.Seq, &e.Tipo, &e.Versao, &e.Agregado, &e.AgregadoID, &e.LojaID, &e.AtorTipo, &e.AtorNome, &e.Canal, &e.Carga, &e.OcorridoEm)
			return e, err
		})
		if err != nil || !acesso.Restrito(ctx, acesso.ClasseCusto) {
			return err
		}
		for i := range out.Items { // custo-58
			chaves, err := ChavesDeCusto(ctx, tx, out.Items[i])
			if err != nil {
				return err
			}
			if out.Items[i].Carga, err = acesso.FiltrarJSON(map[string]string{acesso.ClasseCusto: acesso.CampoOcultar}, out.Items[i].Carga, chaves...); err != nil {
				return err
			}
			out.Items[i].Carga = SemQuantiasNaCarga(out.Items[i].Tipo, out.Items[i].Carga)
		}
		return nil
	})
	return out, err
}

// Tipos devolve o catálogo de eventos (para a tela de webhooks escolher quais assinar, e para agentes).
func (s *Service) Tipos(ctx context.Context) ([]TipoEvento, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	return Catalogo(), nil
}
