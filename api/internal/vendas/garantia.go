package vendas

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// GAR-01: consulta «Garantia» (Vendas › Garantia). Por cliente (CPF/CNPJ, telefone ou nome) ou pelo número da venda, lista os itens
// comprados e se cada um ainda está na garantia gravada na venda.

const permGarantiaVer = "vendas.vendas.ver|vendas.devolucoes.ver"

type FiltroGarantia struct {
	Q       string `query:"q" doc:"Cliente: CPF/CNPJ, telefone ou nome"`
	Numero  int64  `query:"numero" doc:"Número da venda"`
	LojaID  string `query:"loja_id" doc:"Padrão: loja atual"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"200"`
}

type LinhaGarantia struct {
	PedidoID     uuid.UUID  `json:"pedido_id"`
	Numero       int64      `json:"numero" doc:"Número da venda"`
	DataVenda    string     `json:"data_venda"`
	ClienteID    *uuid.UUID `json:"cliente_id"`
	ClienteNome  string     `json:"cliente_nome"`
	ItemID       uuid.UUID  `json:"item_id"`
	Codigo       string     `json:"codigo"`
	Nome         string     `json:"nome"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto"`
	Quantidade   string     `json:"quantidade"`
	GarantiaAte  string     `json:"garantia_ate" doc:"AAAA-MM-DD; vazio: a linha não tem garantia"`
	Situacao     string     `json:"situacao" enum:"em_garantia,vencida,sem_garantia"`
	PodeDevolver bool       `json:"pode_devolver" doc:"Em garantia: é possível abrir a devolução da venda"`
}

type PaginaGarantia struct {
	Items   []LinhaGarantia `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

// situacaoGarantia compara o fim da garantia com hoje (AAAA-MM-DD, que ordena como texto).
func situacaoGarantia(ate, hoje string) string {
	switch {
	case ate == "":
		return "sem_garantia"
	case ate >= hoje:
		return "em_garantia"
	}
	return "vencida"
}

func (s *Service) ConsultarGarantia(ctx context.Context, fl FiltroGarantia) (PaginaGarantia, error) {
	if err := perms.Require(ctx, permGarantiaVer); err != nil {
		return PaginaGarantia{}, err
	}
	q := strings.TrimSpace(fl.Q)
	if q == "" && fl.Numero <= 0 {
		return PaginaGarantia{}, apperr.Invalid(map[string]string{"q": "Informe o cliente (CPF/CNPJ, telefone ou nome) ou o número da venda."})
	}
	jan := s.db.Janela(ctx, fl.Page, fl.PerPage, 200)
	page, per := jan.Page, jan.Per
	out := PaginaGarantia{Items: []LinhaGarantia{}, Page: page, PerPage: per}
	hoje := br.Hoje()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes("p.loja_id = $1", "p.etapa = 'venda'", "p.deleted_at IS NULL", "x.tipo = 'produto'").ComArgs(loja)
		pred, err := acesso.Escopo(ctx, tx, acesso.DomVendas, acesso.OpVer) // PERM-05: só as vendas que a pessoa alcança
		if err != nil {
			return err
		}
		pred.Aplicar(c, "p")
		if fl.Numero > 0 {
			c.Add("p.numero_venda = ?", fl.Numero)
		}
		if q != "" {
			if dig := br.Digits(q); len(dig) >= 4 && dig == strings.Map(func(r rune) rune {
				if strings.ContainsRune(" ()-+.", r) {
					return -1
				}
				return r
			}, q) {
				// CPF/CNPJ ou telefone, em qualquer um dos campos da pessoa. O documento guarda as letras do CNPJ alfanumérico: os
				// números em volta delas não se juntam (ROB-137); com letras, o documento é achado pelas palavras, abaixo.
				c.AddArgs(`(`+db.DocumentoSQL("c.documento")+` LIKE ?1
					OR regexp_replace(coalesce(c.telefone,''), '\D', '', 'g') LIKE ?1 OR regexp_replace(coalesce(c.celular,''), '\D', '', 'g') LIKE ?1)`, busca.Contem(dig))
			} else {
				termos := busca.Termos(q)
				fuzzy, err := busca.Sonda(ctx, tx, "pessoas", "busca", termos)
				if err != nil {
					return err
				}
				if cond, a := busca.Todas("c.busca", termos, fuzzy, false, c.Args); cond != "" {
					c.Raw(cond)
					c.Args = a
				}
			}
		}
		from := ` FROM pedido_itens x JOIN pedidos p ON p.id = x.pedido_id JOIN itens i ON i.id = x.item_id LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE ` + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*)::int`+from, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT p.id, p.numero_venda, p.data_venda, p.cliente_id, coalesce(c.razao_social, c.nome, ''), x.item_id, i.codigo, i.nome, `+anexo.FotoItem("i.id", "i.pai_id")+`, x.quantidade, x.garantia_ate`+from+
			` ORDER BY p.data_venda DESC, p.numero_venda DESC, x.ordem`+jan.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LinhaGarantia, error) {
			var l LinhaGarantia
			var dv, ate *time.Time
			var qtd decimal.Decimal
			err := r.Scan(&l.PedidoID, &l.Numero, &dv, &l.ClienteID, &l.ClienteNome, &l.ItemID, &l.Codigo, &l.Nome, &l.FotoID, &qtd, &ate)
			l.DataVenda, l.GarantiaAte, l.Quantidade = num.DStr(dv), num.DStr(ate), qtd.String()
			l.Situacao = situacaoGarantia(l.GarantiaAte, hoje)
			l.PodeDevolver = l.Situacao == "em_garantia"
			return l, err
		})
		return err
	})
	if out.Items == nil {
		out.Items = []LinhaGarantia{}
	}
	return out, err
}
