package cadastros

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// REG-01 (LX-13b): regras de venda por funcionário. O teto de desconto continua em funcionarios.desconto_max_pct (ele só é
// devolvido aqui, para a tela juntar os dois blocos; quem grava é o cadastro do funcionário). Vazio = sem regra.

// RegrasVenda são as regras de venda de um funcionário. Campo vazio, falso ou lista vazia = sem regra (nasce tudo desligado).
type RegrasVenda struct {
	PedidoMinimo   *string     `json:"pedido_minimo" required:"false" doc:"Valor mínimo do pedido, em R$. Vazio = sem mínimo. Abaixo dele, só com o código de gerente"`
	PrecoTravado   bool        `json:"preco_travado" required:"false" doc:"O vendedor não altera o valor unitário da tabela de preço. Alterar exige o código de gerente"`
	MaxParcelas    *int        `json:"max_parcelas" required:"false" minimum:"1" maximum:"120" doc:"Máximo de parcelas por pedido. Vazio = sem limite. Acima dele, só com o código de gerente"`
	Formas         []uuid.UUID `json:"formas" maxItems:"500" doc:"Formas de pagamento permitidas. Vazio = todas"`
	Tabelas        []uuid.UUID `json:"tabelas" maxItems:"500" doc:"Tabelas de preço permitidas. Vazio = todas"`
	DescontoMaxPct *string     `json:"desconto_max_pct" required:"false" readOnly:"true" doc:"Teto de desconto do funcionário (campo do cadastro dele; aqui só para leitura)"`
}

// Vazia diz se nenhuma regra está ligada.
func (r RegrasVenda) Vazia() bool {
	return r.PedidoMinimo == nil && !r.PrecoTravado && r.MaxParcelas == nil && len(r.Formas) == 0 && len(r.Tabelas) == 0
}

// LerRegrasVenda lê as regras de um funcionário (sem linha = tudo desligado).
func LerRegrasVenda(ctx context.Context, tx pgx.Tx, funcionarioID uuid.UUID) (RegrasVenda, error) {
	out := RegrasVenda{Formas: []uuid.UUID{}, Tabelas: []uuid.UUID{}}
	var min *decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT pedido_minimo, preco_travado, max_parcelas FROM funcionario_regras_venda WHERE funcionario_id = $1`, funcionarioID).
		Scan(&min, &out.PrecoTravado, &out.MaxParcelas)
	if err != nil && err != pgx.ErrNoRows {
		return out, err
	}
	if min != nil && min.IsPositive() {
		v := min.StringFixed(2)
		out.PedidoMinimo = &v
	}
	if out.Formas, err = idsDaRegra(ctx, tx, `SELECT forma_id FROM funcionario_regra_formas WHERE funcionario_id = $1 ORDER BY forma_id`, funcionarioID); err != nil {
		return out, err
	}
	if out.Tabelas, err = idsDaRegra(ctx, tx, `SELECT tabela_id FROM funcionario_regra_tabelas WHERE funcionario_id = $1 ORDER BY tabela_id`, funcionarioID); err != nil {
		return out, err
	}
	var dm *decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT desconto_max_pct FROM funcionarios WHERE id = $1`, funcionarioID).Scan(&dm); err == nil && dm != nil {
		v := dm.StringFixed(2)
		out.DescontoMaxPct = &v
	}
	return out, nil
}

// RegrasVendaDoUsuario lê as regras do funcionário ligado ao usuário (nil quando o usuário não é funcionário ou não há regra).
// É o que o pedido usa: a regra vale para quem está lançando.
func RegrasVendaDoUsuario(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (*RegrasVenda, error) {
	id, ok, err := db.FuncionarioDoUsuario(ctx, tx, userID)
	if err != nil || !ok {
		return nil, err
	}
	r, err := LerRegrasVenda(ctx, tx, id)
	if err != nil || r.Vazia() {
		return nil, err
	}
	return &r, nil
}

func idsDaRegra(ctx context.Context, tx pgx.Tx, sql string, id uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, sql, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var x uuid.UUID
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) ObterRegrasVenda(ctx context.Context, funcionarioID uuid.UUID) (RegrasVenda, error) {
	if err := perms.Require(ctx, "cadastros.funcionarios.ver"); err != nil {
		return RegrasVenda{}, err
	}
	var out RegrasVenda
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := funcionarioExiste(ctx, tx, funcionarioID); err != nil {
			return err
		}
		var err error
		out, err = LerRegrasVenda(ctx, tx, funcionarioID)
		return err
	})
	return out, err
}

func funcionarioExiste(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM funcionarios WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return apperr.NotFound("Funcionário")
	}
	return nil
}

// SalvarRegrasVenda substitui as regras do funcionário (a mesma permissão de editar funcionário) e guarda o antes e o depois.
func (s *Service) SalvarRegrasVenda(ctx context.Context, funcionarioID uuid.UUID, in RegrasVenda) (RegrasVenda, error) {
	if err := perms.Require(ctx, "cadastros.funcionarios.editar"); err != nil {
		return RegrasVenda{}, err
	}
	f := apperr.Fields{}
	ok := texto.CabeLista(f, "formas", len(in.Formas), texto.MaxOpcoes, "A lista de formas de pagamento")
	if ok = texto.CabeLista(f, "tabelas", len(in.Tabelas), texto.MaxOpcoes, "A lista de tabelas de preço") && ok; !ok {
		return RegrasVenda{}, f.Err()
	}
	var min *decimal.Decimal
	if in.PedidoMinimo != nil && strings.TrimSpace(*in.PedidoMinimo) != "" {
		v := num.Moeda(f, "pedido_minimo", *in.PedidoMinimo)
		if v.IsNegative() {
			f.Add("pedido_minimo", "O pedido mínimo não pode ser negativo.")
		}
		if v.IsPositive() {
			min = &v
		}
	}
	if in.MaxParcelas != nil && (*in.MaxParcelas < 1 || *in.MaxParcelas > 120) {
		f.Add("max_parcelas", "Use entre 1 e 120 parcelas.")
	}
	formas, tabelas := num.Unicos(in.Formas), num.Unicos(in.Tabelas)
	var out RegrasVenda
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := funcionarioExiste(ctx, tx, funcionarioID); err != nil {
			return err
		}
		// as ids precisam ser da empresa (a FK composta também barra, mas aqui a mensagem é por campo). Ficam travados antes de
		// mexer nas regras (ITM-24): a exclusão da forma ao mesmo tempo espera, na mesma ordem (sqlforma.RecusaUnicaPermitida).
		for _, c := range []struct {
			campo string
			e     db.Entidade
			ids   []uuid.UUID
		}{{"formas", db.FormasPagamento, formas}, {"tabelas", db.TabelasPreco, tabelas}} {
			if err := db.ConferirIdsTravando(ctx, tx, f, c.campo, c.e, "Há itens que não pertencem a esta empresa.", db.TravaCompartilhada, c.ids...); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		antes, err := LerRegrasVenda(ctx, tx, funcionarioID)
		if err != nil {
			return err
		}
		var maxP *int
		if in.MaxParcelas != nil {
			maxP = in.MaxParcelas
		}
		if _, err := tx.Exec(ctx, `INSERT INTO funcionario_regras_venda (funcionario_id, pedido_minimo, preco_travado, max_parcelas) VALUES ($1, $2, $3, $4)
			ON CONFLICT (funcionario_id) DO UPDATE SET pedido_minimo = $2, preco_travado = $3, max_parcelas = $4, updated_at = now()`,
			funcionarioID, min, in.PrecoTravado, maxP); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM funcionario_regra_formas WHERE funcionario_id = $1`, funcionarioID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO funcionario_regra_formas (funcionario_id, forma_id) SELECT $1, unnest($2::uuid[])`, funcionarioID, formas); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM funcionario_regra_tabelas WHERE funcionario_id = $1`, funcionarioID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO funcionario_regra_tabelas (funcionario_id, tabela_id) SELECT $1, unnest($2::uuid[])`, funcionarioID, tabelas); err != nil {
			return err
		}
		if out, err = LerRegrasVenda(ctx, tx, funcionarioID); err != nil {
			return err
		}
		det := map[string]any{}
		if m := audit.Mudancas("funcionario", camposRegras(antes), camposRegras(out)); len(m) > 0 {
			det["mudancas"] = m
		}
		return audit.Log(ctx, tx, "funcionario", funcionarioID, "regras_venda", det)
	})
	return out, err
}

// camposRegras monta o mapa texto do antes/depois para a auditoria (campos declarados em audit.rastreados).
func camposRegras(r RegrasVenda) map[string]any {
	txt := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	maxP := ""
	if r.MaxParcelas != nil {
		maxP = fmt.Sprint(*r.MaxParcelas)
	}
	lista := func(ids []uuid.UUID) string {
		s := make([]string, len(ids))
		for i, id := range ids {
			s[i] = id.String()
		}
		slices.Sort(s)
		return strings.Join(s, ",")
	}
	return map[string]any{"pedido_minimo": txt(r.PedidoMinimo), "preco_travado": fmt.Sprint(r.PrecoTravado), "max_parcelas": maxP,
		"regra_formas": lista(r.Formas), "regra_tabelas": lista(r.Tabelas)}
}
