package itens

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// OE-22: cupons. O cupom entra depois da promoção e desconta o pedido (percentual ou valor), rateado nas linhas. Cada pedido gasta
// no máximo um uso (cupom_usos é único por cupom e pedido), e o limite vale mesmo com dois pedidos gravando ao mesmo tempo.

var reCodigoCupom = regexp.MustCompile(`^[A-Z0-9_-]{3,30}$`)

type CupomInput struct {
	edicao.Precondicao
	Codigo      string `json:"codigo" minLength:"3" maxLength:"30" doc:"Letras, números, - e _ (salvo em maiúsculas; minúsculas também são aceitas)"`
	Descricao   string `json:"descricao,omitempty" required:"false" maxLength:"200"`
	Tipo        string `json:"tipo" enum:"percentual,valor"`
	Valor       string `json:"valor" doc:"percentual: 0–100; valor: R$ de desconto"`
	ValorMinimo string `json:"valor_minimo,omitempty" required:"false" doc:"O pedido (depois da promoção) precisa atingir este valor"`
	LimiteUsos  *int   `json:"limite_usos,omitempty" required:"false" minimum:"1" doc:"Vazio: sem limite"`
	Inicio      string `json:"inicio,omitempty" required:"false" doc:"AAAA-MM-DD"`
	Fim         string `json:"fim,omitempty" required:"false" doc:"Último dia, inclusive"`
	Ativo       *bool  `json:"ativo,omitempty" required:"false"`
}

type Cupom struct {
	ID           uuid.UUID `json:"id"`
	Codigo       string    `json:"codigo"`
	Descricao    string    `json:"descricao,omitempty"`
	Tipo         string    `json:"tipo" enum:"percentual,valor"`
	Valor        string    `json:"valor"`
	ValorMinimo  string    `json:"valor_minimo"`
	LimiteUsos   *int      `json:"limite_usos,omitempty"`
	Usos         int       `json:"usos"`
	Inicio       string    `json:"inicio,omitempty"`
	Fim          string    `json:"fim,omitempty"`
	Ativo        bool      `json:"ativo"`
	Situacao     string    `json:"situacao" enum:"vigente,agendado,encerrado,esgotado,inativo" doc:"Hoje (Brasília)"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type FiltroCupons struct {
	httpapi.ListParams
	Situacao string `query:"situacao" enum:"vigente,agendado,encerrado,esgotado,inativo," doc:"Apenas os cupons nesta situação"`
}

const cupomCols = `c.id, c.codigo, coalesce(c.descricao,''), c.tipo, c.valor, c.valor_minimo, c.limite_usos, c.usos, c.inicio, c.fim, c.ativo, c.updated_at`

func lerCupons(rows pgx.Rows) ([]Cupom, error) {
	hoje := br.Hoje()
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Cupom, error) {
		var c Cupom
		var v, vmin decimal.Decimal
		var ini, fim *time.Time
		err := r.Scan(&c.ID, &c.Codigo, &c.Descricao, &c.Tipo, &v, &vmin, &c.LimiteUsos, &c.Usos, &ini, &fim, &c.Ativo, &c.AtualizadoEm)
		c.Valor, c.ValorMinimo = v.StringFixed(2), vmin.StringFixed(2)
		if ini != nil {
			c.Inicio = ini.Format("2006-01-02")
		}
		if fim != nil {
			c.Fim = fim.Format("2006-01-02")
		}
		c.Situacao = map[string]string{"vigente": "vigente", "agendada": "agendado", "encerrada": "encerrado", "inativa": "inativo"}[situacaoVigencia(c.Ativo, ini, fim, hoje)]
		if c.Situacao == "vigente" && c.LimiteUsos != nil && c.Usos >= *c.LimiteUsos {
			c.Situacao = "esgotado"
		}
		return c, err
	})
}

func (s *Service) ListarCupons(ctx context.Context, fl FiltroCupons) (httpapi.Page[Cupom], error) {
	out := httpapi.Page[Cupom]{Items: []Cupom{}}
	if err := perms.Require(ctx, permPromoVer); err != nil {
		return out, err
	}
	page, per := fl.Page, fl.PerPage
	jan := s.db.Janela(ctx, page, per, 500)
	page, per = jan.Page, jan.Per
	out.Page, out.PerPage = page, per
	f := apperr.Fields{}
	db.OpcaoFiltro(f, "situacao", fl.Situacao, "vigente", "agendado", "encerrado", "esgotado", "inativo")
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		hoje := br.Hoje()
		where, args := []string{"(c.codigo ILIKE $1 OR coalesce(c.descricao,'') ILIKE $1)"}, []any{db.Contem(strings.TrimSpace(fl.Q))}
		args = append(args, hoje)
		switch fl.Situacao {
		case "inativo":
			where = append(where, "NOT c.ativo AND $2::date IS NOT NULL") // o $2 (hoje) vai sempre: a consulta precisa citá-lo
		case "vigente":
			where = append(where, "c.ativo AND (c.inicio IS NULL OR c.inicio <= $2::date) AND (c.fim IS NULL OR c.fim >= $2::date) AND (c.limite_usos IS NULL OR c.usos < c.limite_usos)")
		case "esgotado":
			where = append(where, "c.ativo AND c.limite_usos IS NOT NULL AND c.usos >= c.limite_usos AND (c.inicio IS NULL OR c.inicio <= $2::date) AND (c.fim IS NULL OR c.fim >= $2::date)")
		case "agendado":
			where = append(where, "c.ativo AND c.inicio > $2::date")
		case "encerrado":
			where = append(where, "c.ativo AND c.fim < $2::date")
		default:
			where = append(where, "$2::date IS NOT NULL")
		}
		w := strings.Join(where, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM cupons c WHERE `+w, args...).Scan(&out.Total); err != nil {
			return err
		}
		ord := map[string]string{"codigo": "c.codigo", "usos": "c.usos", "fim": "c.fim", "valor": "c.valor"}[fl.Sort]
		if ord == "" {
			ord, fl.Order = "c.created_at", "desc"
		}
		ord += " " + db.DirecaoDe(fl.Order)
		limite, argsJ := jan.SQLParam(len(args) + 1)
		args = append(args, argsJ...)
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC; w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT `+cupomCols+` FROM cupons c WHERE %s ORDER BY %s NULLS LAST, c.id`, w, ord)+limite, args...)
		if err != nil {
			return err
		}
		out.Items, err = lerCupons(rows)
		return err
	})
	if out.Items == nil {
		out.Items = []Cupom{}
	}
	return out, err
}

func (s *Service) SalvarCupom(ctx context.Context, id uuid.UUID, in CupomInput) (Cupom, error) {
	if err := perms.Require(ctx, acaoPromo(id)); err != nil {
		return Cupom{}, err
	}
	f := apperr.Fields{}
	in.Codigo = NormalizarCupom(in.Codigo)
	if !reCodigoCupom.MatchString(in.Codigo) {
		f.Add("codigo", "Use de 3 a 30 caracteres: letras, números, - ou _ (sem espaços).")
	}
	valor, vmin := num.Moeda(f, "valor", in.Valor), decimal.Zero
	if strings.TrimSpace(in.ValorMinimo) != "" {
		vmin = num.Moeda(f, "valor_minimo", in.ValorMinimo)
	}
	switch in.Tipo {
	case "percentual":
		if !valor.IsPositive() || valor.GreaterThan(cem) {
			f.Add("valor", "O desconto deve ficar entre 0,01% e 100%.")
		}
	case "valor":
		if !valor.IsPositive() {
			f.Add("valor", "Informe o valor do desconto.")
		}
	default:
		f.Add("tipo", "Escolha desconto em % ou em R$.")
	}
	if vmin.IsNegative() {
		f.Add("valor_minimo", "O valor mínimo não pode ser negativo.")
	}
	if in.LimiteUsos != nil && *in.LimiteUsos < 1 {
		f.Add("limite_usos", "O limite de usos deve ser 1 ou mais.")
	}
	ini, fim := num.Data(f, "inicio", in.Inicio, false), num.Data(f, "fim", in.Fim, false)
	if ini != nil && fim != nil && fim.Before(*ini) {
		f.Add("fim", "O fim da validade não pode ser antes do início.")
	}
	if err := f.Err(); err != nil {
		return Cupom{}, err
	}
	ativo := boolOr(in.Ativo, true)
	var out Cupom
	// a leitura fica na mesma transação: é a resposta que a repetição da Idempotency-Key devolve
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		var err error
		if id == uuid.Nil {
			id = uuid.New()
			_, err = tx.Exec(ctx, `INSERT INTO cupons (id, codigo, descricao, tipo, valor, valor_minimo, limite_usos, inicio, fim, ativo) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
				id, in.Codigo, num.Nz(in.Descricao), in.Tipo, valor, vmin, in.LimiteUsos, ini, fim, ativo)
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Cupom", `SELECT updated_at FROM cupons WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE cupons SET codigo=$2, descricao=$3, tipo=$4, valor=$5, valor_minimo=$6, limite_usos=$7, inicio=$8, fim=$9, ativo=$10, updated_at=now() WHERE id = $1`,
				id, in.Codigo, num.Nz(in.Descricao), in.Tipo, valor, vmin, in.LimiteUsos, ini, fim, ativo)
		}
		if err != nil {
			return db.UnicaEmCampo(err, "codigo", "Já existe um cupom com este código.")
		}
		if err := audit.Log(ctx, tx, "cupom", id, "salvo", map[string]any{"codigo": in.Codigo, "tipo": in.Tipo, "valor": valor.String()}); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+cupomCols+` FROM cupons c WHERE c.id = $1`, id)
		if err != nil {
			return err
		}
		l, err := lerCupons(rows)
		if err == nil && len(l) == 1 {
			out = l[0]
		}
		return err
	})
	if err != nil {
		return Cupom{}, err
	}
	return out, nil
}

func (s *Service) ExcluirCupom(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.promocoes.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var usos int
		if err := tx.QueryRow(ctx, `SELECT usos + (SELECT count(*) FROM pedidos WHERE cupom_id = $1) FROM cupons WHERE id = $1 FOR UPDATE`, id).Scan(&usos); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Cupom")
			}
			return err
		}
		if usos > 0 {
			return apperr.Conflict("Este cupom já foi usado em pedidos. Desative o cupom em vez de excluí-lo.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cupons WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cupom", id, "excluido", map[string]any{})
	})
}

// NormalizarCupom: o código é guardado e comparado em maiúsculas, sem espaços nas pontas.
func NormalizarCupom(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// cupomValido acha o cupom pelo código e confere se vale hoje e se tem uso sobrando. pedido = o documento que o usa (um pedido
// que já gastou o uso pode regravar mesmo com o limite batido). Devolve a mensagem para o usuário quando não vale.
func cupomValido(ctx context.Context, tx pgx.Tx, codigo, data string, pedido uuid.UUID) (CupomAtivo, string, error) {
	var c CupomAtivo
	if f := (apperr.Fields{}); !texto.Cabe(f, "cupom_codigo", strings.TrimSpace(codigo), texto.MaxCodigoCupom, "O código do cupom") {
		return c, f["cupom_codigo"], nil // mesmo caminho de «Cupom não encontrado»: vira o erro do campo no pedido e a mensagem da simulação
	}
	var ativo bool
	var limite *int
	var usos int
	var ini, fim *time.Time
	err := tx.QueryRow(ctx, `SELECT id, codigo, tipo, valor, valor_minimo, ativo, limite_usos, usos, inicio, fim FROM cupons WHERE codigo = $1`, NormalizarCupom(codigo)).
		Scan(&c.ID, &c.Codigo, &c.Tipo, &c.Valor, &c.ValorMinimo, &ativo, &limite, &usos, &ini, &fim)
	if err == pgx.ErrNoRows {
		return c, "Cupom não encontrado.", nil
	}
	if err != nil {
		return c, "", err
	}
	dia := func(t time.Time) string { return br.DataBRDe(t) }
	switch {
	case !ativo:
		return c, "Este cupom está desativado.", nil
	case ini != nil && ini.Format("2006-01-02") > data:
		return c, "Este cupom é válido somente a partir de " + dia(*ini) + ".", nil
	case fim != nil && fim.Format("2006-01-02") < data:
		return c, "Este cupom venceu em " + dia(*fim) + ".", nil
	}
	if limite != nil && usos >= *limite {
		if pedido != uuid.Nil {
			var ja bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cupom_usos WHERE cupom_id = $1 AND pedido_id = $2)`, c.ID, pedido).Scan(&ja); err != nil {
				return c, "", err
			}
			if ja {
				return c, "", nil
			}
		}
		return c, "Este cupom atingiu o limite de usos.", nil
	}
	return c, "", nil
}

// ConsumirCupom gasta o uso do cupom no pedido. É idempotente (o mesmo pedido não gasta de novo) e serializa pelo bloqueio da
// linha do cupom: com o limite em 1 e dois pedidos gravando juntos, um passa e o outro recebe o conflito.
func ConsumirCupom(ctx context.Context, tx pgx.Tx, cupom, pedido uuid.UUID, valor decimal.Decimal) error {
	var codigo string
	var limite *int
	var usos int
	if err := tx.QueryRow(ctx, `SELECT codigo, limite_usos, usos FROM cupons WHERE id = $1 FOR UPDATE`, cupom).Scan(&codigo, &limite, &usos); err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Cupom")
		}
		return err
	}
	var ja bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cupom_usos WHERE cupom_id = $1 AND pedido_id = $2)`, cupom, pedido).Scan(&ja); err != nil {
		return err
	}
	if ja {
		_, err := tx.Exec(ctx, `UPDATE cupom_usos SET valor = $3 WHERE cupom_id = $1 AND pedido_id = $2`, cupom, pedido, valor)
		return err
	}
	if limite != nil && usos >= *limite {
		// quem reativa uma venda cancelada decide por este código (ROB-54), não pela frase
		return apperr.InvalidCode(apperr.CodigoCupomEsgotado, map[string]string{"cupom_codigo": "O cupom " + codigo + " atingiu o limite de usos."})
	}
	_, err := tx.Exec(ctx, `INSERT INTO cupom_usos (cupom_id, pedido_id, valor) VALUES ($1, $2, $3)`, cupom, pedido, valor)
	return err
}

// LiberarCupons devolve os usos de cupom do pedido (o pedido deixou de usar o cupom, voltou a orçamento ou foi excluído).
func LiberarCupons(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM cupom_usos WHERE pedido_id = $1`, pedido)
	return err
}
