package estoque

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// EST-08: lista de espera do produto («avisar quando chegar»). O vendedor anota o cliente, o produto, a loja e a quantidade; quando o saldo
// da loja cobre a quantidade, o motor de tempo (platform/eventos.RodarEspera) grava a tarefa na Agenda e o aviso no sino do vendedor.
// Aqui ficam só a anotação, a lista e os botões «Já avisei» e «Cancelar». Nada é enviado ao cliente.

const (
	permEsperaVer    = "estoque.movimentacoes.ver|vendas.orcamentos.ver|vendas.vendas.ver"
	permEsperaGravar = "vendas.orcamentos.criar|vendas.vendas.criar|estoque.ajustes.criar"

	EsperaAberta    = "aberta"
	EsperaAvisada   = "avisada"
	EsperaAtendida  = "atendida"
	EsperaCancelada = "cancelada"
)

// EsperaItem é uma anotação da lista de espera.
type EsperaItem struct {
	ID           uuid.UUID  `json:"id"`
	ClienteID    uuid.UUID  `json:"cliente_id"`
	ClienteNome  string     `json:"cliente_nome"`
	ClienteFone  string     `json:"cliente_fone" doc:"Telefone do cadastro, para ligação ou WhatsApp" sensivel:"contato"`
	ItemID       uuid.UUID  `json:"item_id"`
	ItemNome     string     `json:"item_nome"`
	LojaID       uuid.UUID  `json:"loja_id"`
	LojaNome     string     `json:"loja_nome"`
	PedidoID     *uuid.UUID `json:"pedido_id"`
	Quantidade   string     `json:"quantidade"`
	Saldo        string     `json:"saldo" doc:"Saldo atual do produto na loja"`
	VendedorID   uuid.UUID  `json:"vendedor_id"`
	VendedorNome string     `json:"vendedor_nome"`
	Status       string     `json:"status" enum:"aberta,avisada,atendida,cancelada"`
	AvisadaEm    *time.Time `json:"avisada_em"`
	Observacao   string     `json:"observacao"`
	CriadaEm     time.Time  `json:"criada_em"`
	AtualizadaEm time.Time  `json:"atualizada_em"`
	FotoID       *uuid.UUID `json:"foto_id" doc:"Foto principal do produto (a variação sem foto usa a do produto)"`
}

// EsperaInput anota um cliente à espera de um produto.
type EsperaInput struct {
	ClienteID  uuid.UUID  `json:"cliente_id"`
	ItemID     uuid.UUID  `json:"item_id" doc:"Produto (não aceita serviço, produto inativo, nem o que não controla estoque)"`
	LojaID     *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Padrão: loja atual"`
	PedidoID   *uuid.UUID `json:"pedido_id,omitempty" required:"false" doc:"Pedido de origem da anotação"`
	Quantidade string     `json:"quantidade" doc:"Quantidade que o cliente quer, maior que zero"`
	VendedorID *uuid.UUID `json:"vendedor_id,omitempty" required:"false" doc:"Quem recebe a tarefa e o aviso. Padrão: quem anotou"`
	Observacao string     `json:"observacao,omitempty" required:"false" maxLength:"500"`
}

// FiltroEspera filtra a lista de espera.
type FiltroEspera struct {
	LojaID     string `query:"loja_id" doc:"Vazio: todas as lojas a que o usuário tem acesso"`
	ItemID     string `query:"item_id"`
	ClienteID  string `query:"cliente_id"`
	VendedorID string `query:"vendedor_id"`
	Status     string `query:"status" enum:"aberta,avisada,atendida,cancelada," doc:"Vazio: todas"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" minimum:"1" maximum:"200"`
}

var colsEspera = `e.id, e.cliente_id, coalesce(nullif(c.nome, ''), nullif(c.razao_social, ''), ''), ` + br.SQLCelularOuTelefone("c.celular", "c.telefone") + `,
	e.item_id, p.nome, e.loja_id, l.nome, e.pedido_id, e.quantidade::text, coalesce(il.atual, 0)::text, e.vendedor_id, u.nome, e.status, e.avisada_em,
	e.observacao, e.created_at, e.updated_at, ` + anexo.FotoItem("e.item_id", "p.pai_id")

const fromEspera = ` FROM lista_espera_itens e JOIN pessoas c ON c.id = e.cliente_id JOIN itens p ON p.id = e.item_id JOIN lojas l ON l.id = e.loja_id
	JOIN users u ON u.id = e.vendedor_id LEFT JOIN item_lojas il ON il.item_id = e.item_id AND il.loja_id = e.loja_id`

func scanEspera(r pgx.CollectableRow) (EsperaItem, error) {
	var x EsperaItem
	err := r.Scan(&x.ID, &x.ClienteID, &x.ClienteNome, &x.ClienteFone, &x.ItemID, &x.ItemNome, &x.LojaID, &x.LojaNome, &x.PedidoID, &x.Quantidade,
		&x.Saldo, &x.VendedorID, &x.VendedorNome, &x.Status, &x.AvisadaEm, &x.Observacao, &x.CriadaEm, &x.AtualizadaEm, &x.FotoID)
	return x, err
}

func obterEspera(ctx context.Context, tx pgx.Tx, id uuid.UUID) (EsperaItem, error) {
	rows, err := tx.Query(ctx, `SELECT `+colsEspera+fromEspera+` WHERE e.id = $1`, id)
	if err != nil {
		return EsperaItem{}, err
	}
	x, err := pgx.CollectOneRow(rows, scanEspera)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Anotação da lista de espera")
	}
	return x, err
}

// AnotarEspera registra o cliente na lista de espera do produto, na loja.
func (s *Service) AnotarEspera(ctx context.Context, in EsperaInput) (EsperaItem, error) {
	if err := perms.Require(ctx, permEsperaGravar); err != nil {
		return EsperaItem{}, err
	}
	f := apperr.Fields{}
	qtd, _ := num.DecQuantidadePositiva(f, "quantidade", in.Quantidade)
	if err := f.Err(); err != nil {
		return EsperaItem{}, err
	}
	var out EsperaItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p := authctx.Atual(ctx)
		loja := p.LojaID
		if in.LojaID != nil {
			loja = *in.LojaID
		}
		if loja == uuid.Nil {
			return apperr.Invalid(map[string]string{"loja_id": "Informe a loja."})
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		vendedor := p.UserID
		if vendedor == uuid.Nil {
			vendedor = p.LojasDe
		}
		if in.VendedorID != nil {
			vendedor = *in.VendedorID
		}
		if vendedor == uuid.Nil {
			f.Add("vendedor_id", "Informe quem recebe o aviso.")
		}
		ff := f
		if err := confere(ctx, tx, ff, "loja_id", "lojas", loja); err != nil {
			return err
		}
		if err := confere(ctx, tx, ff, "cliente_id", "clientes", in.ClienteID); err != nil {
			return err
		}
		if err := confere(ctx, tx, ff, "item_id", "produtos", in.ItemID); err != nil {
			return err
		}
		if vendedor != uuid.Nil {
			if err := confere(ctx, tx, ff, "vendedor_id", "usuarios", vendedor); err != nil {
				return err
			}
		}
		if in.PedidoID != nil {
			if err := confere(ctx, tx, ff, "pedido_id", "pedidos", *in.PedidoID); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := cadastros.RecusarMesclado(ctx, tx, "cliente_id", &in.ClienteID); err != nil {
			return err
		}
		var ativo bool
		if err := tx.QueryRow(ctx, `SELECT ativo AND movimenta_estoque FROM itens WHERE id = $1`, in.ItemID).Scan(&ativo); err != nil {
			return err
		}
		if !ativo {
			return apperr.Invalid(map[string]string{"item_id": "Este produto está inativo ou não controla estoque."})
		}
		id := uuid.Must(uuid.NewV7())
		_, err := tx.Exec(ctx, `INSERT INTO lista_espera_itens (id, tenant_id, cliente_id, item_id, loja_id, pedido_id, quantidade, vendedor_id, observacao)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`, id, in.ClienteID, in.ItemID, loja, in.PedidoID, qtd, vendedor, strings.TrimSpace(in.Observacao))
		if err != nil {
			return db.UnicaEmConflito(err, "Este cliente já está na lista de espera deste produto nesta loja.", "lista_espera_aberta_uq")
		}
		if err := audit.Log(ctx, tx, "lista_espera", id, "anotada", map[string]any{"item_id": in.ItemID, "cliente_id": in.ClienteID, "quantidade": qtd.String()}); err != nil {
			return err
		}
		out, err = obterEspera(ctx, tx, id)
		return err
	})
	return out, err
}

// ListarEspera devolve a lista, da mais recente para a mais antiga, só das lojas a que a pessoa tem acesso.
func (s *Service) ListarEspera(ctx context.Context, fl FiltroEspera) (Pagina[EsperaItem], error) {
	if err := perms.Require(ctx, permEsperaVer); err != nil {
		return Pagina[EsperaItem]{}, err
	}
	page, per := s.paginar(ctx, fl.Page, fl.PerPage)
	out := Pagina[EsperaItem]{Items: []EsperaItem{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		campos := apperr.Fields{}
		if id, ok := db.IDFiltro(campos, "loja_id", fl.LojaID); ok {
			if err := perms.RequireLoja(ctx, tx, id); err != nil {
				return err
			}
		}
		c := &db.Condicoes{}
		c.Raw(fmt.Sprintf("(%s OR e.loja_id = ANY(%s))", c.Param(todas), c.Param(ids)))
		for _, p := range []struct{ col, val, campo string }{
			{"e.loja_id", fl.LojaID, "loja_id"}, {"e.item_id", fl.ItemID, "item_id"},
			{"e.cliente_id", fl.ClienteID, "cliente_id"}, {"e.vendedor_id", fl.VendedorID, "vendedor_id"},
		} {
			if id, ok := db.IDFiltro(campos, p.campo, p.val); ok {
				c.Raw(p.col + " = " + c.Param(id))
			}
		}
		if err := campos.Err(); err != nil {
			return err
		}
		if fl.Status != "" {
			c.Raw("e.status = " + c.Param(fl.Status))
		}
		onde := ` WHERE ` + strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) `+fromEspera+onde, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colsEspera+fromEspera+onde+` ORDER BY e.created_at DESC, e.id`+db.Janela{Page: page, Per: per}.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, scanEspera)
		return err
	})
	return out, err
}

// MudarEspera aplica «Já avisei» (avisada vira atendida) ou «Cancelar» (aberta ou avisada vira cancelada).
func (s *Service) MudarEspera(ctx context.Context, id uuid.UUID, acao string) (EsperaItem, error) {
	if err := perms.Require(ctx, permEsperaGravar); err != nil {
		return EsperaItem{}, err
	}
	var de []string
	var para string
	switch acao {
	case "avisei":
		de, para = []string{EsperaAvisada}, EsperaAtendida
	case "cancelar":
		de, para = []string{EsperaAberta, EsperaAvisada}, EsperaCancelada
	default:
		return EsperaItem{}, apperr.Invalid(map[string]string{"acao": "Use avisei ou cancelar."})
	}
	var out EsperaItem
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja uuid.UUID
		var status string
		if err := tx.QueryRow(ctx, `SELECT loja_id, status FROM lista_espera_itens WHERE id = $1 FOR UPDATE`, id).Scan(&loja, &status); err == pgx.ErrNoRows {
			return apperr.NotFound("Anotação da lista de espera")
		} else if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		ok := false
		for _, d := range de {
			ok = ok || d == status
		}
		if !ok {
			if acao == "avisei" {
				return apperr.Conflict("O cliente só pode ser marcado como avisado após o recebimento do produto.")
			}
			return apperr.Conflict("Esta anotação já foi encerrada.")
		}
		if _, err := tx.Exec(ctx, `UPDATE lista_espera_itens SET status = $2, updated_at = now() WHERE id = $1`, id, para); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lista_espera", id, para, map[string]any{}); err != nil {
			return err
		}
		var err error
		out, err = obterEspera(ctx, tx, id)
		return err
	})
	return out, err
}
