package vendas

import (
	"context"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Metas de venda (LX-01, D-10, OE-25): valor a vender por loja e mês e, se quiser, por vendedor dentro da loja.
// O progresso (realizado, ritmo esperado, comissão) é calculado pelo painel, com os mesmos filtros dos relatórios.
const (
	PermMetasVer    = "vendas.metas.ver"
	permMetasEditar = "vendas.metas.editar"
)

var metaMaxima = decimal.New(1, 12)

type MetaVenda struct {
	ID           uuid.UUID  `json:"id"`
	Mes          string     `json:"mes" doc:"AAAA-MM"`
	LojaID       uuid.UUID  `json:"loja_id"`
	LojaNome     string     `json:"loja_nome"`
	VendedorID   *uuid.UUID `json:"vendedor_id" doc:"Vazio: meta da loja"`
	VendedorNome string     `json:"vendedor_nome"`
	Valor        string     `json:"valor" doc:"Meta de faturamento do mês, em reais"`
	AtualizadoEm time.Time  `json:"atualizado_em"`
}

type MetaVendaInput struct {
	edicao.Precondicao
	Mes        string     `json:"mes" pattern:"^\\d{4}-\\d{2}$" doc:"AAAA-MM"`
	LojaID     uuid.UUID  `json:"loja_id"`
	VendedorID *uuid.UUID `json:"vendedor_id,omitempty" required:"false" doc:"Vazio: meta da loja"`
	Valor      string     `json:"valor" minLength:"1" maxLength:"20" doc:"Reais, maior que zero (ex.: 50000,00)"`
}

type FiltroMetas struct {
	Mes    string `query:"mes" doc:"AAAA-MM. Padrão: o mês atual"`
	LojaID string `query:"loja_id" doc:"Apenas uma loja. Vazio: todas as lojas do usuário"`
}

type MetasCopiar struct {
	De   string `json:"de" pattern:"^\\d{4}-\\d{2}$" doc:"Mês de origem (AAAA-MM)"`
	Para string `json:"para" pattern:"^\\d{4}-\\d{2}$" doc:"Mês de destino (AAAA-MM). As metas já existentes nele não são alteradas"`
}

type MetasCopiadas struct {
	Copiadas int `json:"copiadas"`
}

const metaCols = `m.id, to_char(m.mes, 'YYYY-MM'), m.loja_id, lj.nome, m.vendedor_id, coalesce(f.nome, ''), m.valor::text, m.updated_at`

// MesPrimeiroDia valida AAAA-MM e devolve o dia 1 do mês.
func MesPrimeiroDia(f apperr.Fields, campo, s string) time.Time {
	t, err := time.Parse("2006-01", strings.TrimSpace(s))
	if err != nil {
		f.Add(campo, "Use o formato AAAA-MM.")
		return time.Time{}
	}
	return t
}

func (s *Service) ListarMetas(ctx context.Context, fl FiltroMetas) ([]MetaVenda, error) {
	if err := perms.Require(ctx, PermMetasVer); err != nil {
		return nil, err
	}
	f := apperr.Fields{}
	mes := fl.Mes
	if mes == "" {
		mes = br.Hoje()[:7]
	}
	ini := MesPrimeiroDia(f, "mes", mes)
	var loja *uuid.UUID
	if fl.LojaID != "" {
		id, err := uuid.Parse(fl.LojaID)
		if err != nil {
			f.Add("loja_id", "Loja inválida.")
		}
		loja = &id
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	out := []MetaVenda{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if loja != nil {
			if err := perms.RequireLoja(ctx, tx, *loja); err != nil {
				return err
			}
		}
		// sem «ver comissões de todos» nem «editar metas», só as metas do próprio funcionário (e, no escopo «equipe», dos subordinados).
		// Quem edita vê a lista inteira para poder cadastrar; o widget do Painel e o MCP continuam só com «ver comissões de todos» (mais restritos).
		pred, err := acesso.Escopo(ctx, tx, acesso.DomMetas, acesso.OpVer)
		if err != nil {
			return err
		}
		var vendedores []uuid.UUID // nil: todos; vazio: nenhuma meta é dele (sem funcionário ligado)
		if pred.Restrito() {
			if vendedores = pred.Funcionarios(); vendedores == nil {
				vendedores = []uuid.UUID{}
			}
		}
		rows, err := tx.Query(ctx, `SELECT `+metaCols+` FROM metas_venda m JOIN lojas lj ON lj.id = m.loja_id LEFT JOIN funcionarios f ON f.id = m.vendedor_id
			WHERE m.mes = $1 AND ($2::uuid IS NULL OR m.loja_id = $2) AND (NOT $3 OR m.loja_id = ANY($4)) AND ($5::uuid[] IS NULL OR m.vendedor_id = ANY($5))
			ORDER BY lj.nome, (m.vendedor_id IS NOT NULL), f.nome`, ini, loja, restrito, lojas, vendedores)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MetaVenda])
		return err
	})
	if out == nil {
		out = []MetaVenda{}
	}
	return out, err
}

func (s *Service) SalvarMeta(ctx context.Context, id uuid.UUID, in MetaVendaInput) (MetaVenda, error) {
	if err := perms.Require(ctx, permMetasEditar); err != nil {
		return MetaVenda{}, err
	}
	f := apperr.Fields{}
	ini := MesPrimeiroDia(f, "mes", in.Mes)
	valor := num.Moeda(f, "valor", in.Valor)
	if f.Err() == nil && (valor.Sign() <= 0 || valor.GreaterThanOrEqual(metaMaxima)) {
		f.Add("valor", "Informe um valor maior que zero.") //qtd:ok teto de meta: recusa também o valor acima de metaMaxima, frase própria
	}
	if err := f.Err(); err != nil {
		return MetaVenda{}, err
	}
	var out MetaVenda
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, in.LojaID); err != nil {
			return err
		}
		if err := confere(ctx, tx, f, "loja_id", "lojas", in.LojaID); err != nil {
			return err
		}
		if in.VendedorID != nil {
			if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", *in.VendedorID); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		acao := "atualizado"
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			acao = "criado"
			_, err := tx.Exec(ctx, `INSERT INTO metas_venda (id, tenant_id, loja_id, vendedor_id, mes, valor) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
				id, in.LojaID, in.VendedorID, ini, valor)
			if err != nil {
				return db.ConflitoEmCampo(err, "mes", "Já existe uma meta para esta loja, vendedor e mês.")
			}
		} else {
			var antiga uuid.UUID
			var atual time.Time
			if err := tx.QueryRow(ctx, `SELECT loja_id, updated_at FROM metas_venda WHERE id = $1 FOR UPDATE`, id).Scan(&antiga, &atual); err != nil {
				if err == pgx.ErrNoRows {
					return apperr.NotFound("Meta")
				}
				return err
			}
			if err := perms.RequireLoja(ctx, tx, antiga); err != nil {
				return err
			}
			if err := edicao.Conferir(in.Versao, atual); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE metas_venda SET loja_id = $2, vendedor_id = $3, mes = $4, valor = $5, updated_at = now() WHERE id = $1`,
				id, in.LojaID, in.VendedorID, ini, valor)
			if err != nil {
				return db.ConflitoEmCampo(err, "mes", "Já existe uma meta para esta loja, vendedor e mês.")
			}
		}
		if err := audit.Log(ctx, tx, "meta_venda", id, acao, map[string]any{"mes": in.Mes, "loja_id": in.LojaID, "vendedor_id": in.VendedorID, "valor": num.S2(valor)}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+metaCols+` FROM metas_venda m JOIN lojas lj ON lj.id = m.loja_id LEFT JOIN funcionarios f ON f.id = m.vendedor_id WHERE m.id = $1`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[MetaVenda])
		return err
	})
	return out, err
}

func (s *Service) ExcluirMeta(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, permMetasEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		err := tx.QueryRow(ctx, `SELECT loja_id FROM metas_venda WHERE id = $1`, id).Scan(&loja)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Meta")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM metas_venda WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "meta_venda", id, "excluido", nil)
	})
}

// CopiarMetas repete no mês de destino as metas do mês de origem (nas lojas do usuário) que ainda não existem lá.
func (s *Service) CopiarMetas(ctx context.Context, in MetasCopiar) (MetasCopiadas, error) {
	if err := perms.Require(ctx, permMetasEditar); err != nil {
		return MetasCopiadas{}, err
	}
	f := apperr.Fields{}
	de := MesPrimeiroDia(f, "de", in.De)
	para := MesPrimeiroDia(f, "para", in.Para)
	if f.Err() == nil && de.Equal(para) {
		f.Add("para", "Escolha um mês diferente do de origem.")
	}
	if err := f.Err(); err != nil {
		return MetasCopiadas{}, err
	}
	var n int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		n, err = copiarMetasTx(ctx, tx, de, para, lojas, restrito, false)
		if err != nil {
			return err
		}
		if n > 0 {
			return audit.Log(ctx, tx, "meta_venda", uuid.Nil, "copiado", map[string]any{"de": in.De, "para": in.Para, "metas": n})
		}
		return nil
	})
	return MetasCopiadas{Copiadas: n}, err
}

// PermMetasEditar é a permissão de cadastrar metas (o CRM de campo a usa para o gestor definir as do vendedor).
const PermMetasEditar = permMetasEditar

// DefinirMetaVendedorTx grava a meta de valor do vendedor na loja e no mês (cria ou troca; valor zero apaga). É o mesmo
// registro que Vendas › Metas edita, então as duas telas sempre mostram a mesma meta. O chamador confere permissão e loja.
func DefinirMetaVendedorTx(ctx context.Context, tx pgx.Tx, loja, vendedor uuid.UUID, mes time.Time, valor decimal.Decimal) error {
	if valor.Sign() <= 0 {
		_, err := tx.Exec(ctx, `DELETE FROM metas_venda WHERE loja_id = $1 AND vendedor_id = $2 AND mes = $3`, loja, vendedor, mes)
		return err
	}
	if valor.GreaterThanOrEqual(metaMaxima) {
		return apperr.Invalid(map[string]string{"valor": "Informe um valor menor."})
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO metas_venda (id, tenant_id, loja_id, vendedor_id, mes, valor) VALUES ($1, app_tenant(), $2, $3, $4, $5)
		ON CONFLICT (tenant_id, loja_id, mes, vendedor_id) WHERE vendedor_id IS NOT NULL DO UPDATE SET valor = EXCLUDED.valor, updated_at = now() RETURNING id`,
		uuid.Must(uuid.NewV7()), loja, vendedor, mes, valor).Scan(&id)
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, "meta_venda", id, "atualizado", map[string]any{"mes": mes.Format("2006-01"), "loja_id": loja, "vendedor_id": vendedor, "valor": num.S2(valor)})
}

// CopiarMetasVendedoresTx repete no mês de destino as metas de valor por vendedor do mês de origem que ainda não existem lá.
func CopiarMetasVendedoresTx(ctx context.Context, tx pgx.Tx, de, para time.Time, lojas []uuid.UUID, restrito bool) (int, error) {
	return copiarMetasTx(ctx, tx, de, para, lojas, restrito, true)
}

// copiarMetasTx é a cópia única das metas de valor de um mês para outro: todas (loja e vendedor) ou só as de vendedor.
func copiarMetasTx(ctx context.Context, tx pgx.Tx, de, para time.Time, lojas []uuid.UUID, restrito, soVendedores bool) (int, error) {
	rows, err := tx.Query(ctx, `INSERT INTO metas_venda (id, tenant_id, loja_id, vendedor_id, mes, valor)
		SELECT gen_random_uuid(), app_tenant(), m.loja_id, m.vendedor_id, $2, m.valor FROM metas_venda m
		WHERE m.mes = $1 AND (NOT $3 OR m.loja_id = ANY($4)) AND (NOT $5::boolean OR m.vendedor_id IS NOT NULL)
			AND (m.vendedor_id IS NULL OR EXISTS (SELECT 1 FROM funcionarios x WHERE x.id = m.vendedor_id AND x.deleted_at IS NULL))
		ON CONFLICT DO NOTHING RETURNING id`, de, para, restrito, lojas, soVendedores)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return len(ids), err
}
