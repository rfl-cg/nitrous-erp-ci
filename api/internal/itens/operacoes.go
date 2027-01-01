package itens

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

const prepararCompra = "estoque.compras.criar|estoque.compras.editar"

// ItemOperacao contém os dados usados para preencher uma linha de estoque.
type ItemOperacao struct {
	ID                  uuid.UUID     `json:"id"`
	Tipo                Tipo          `json:"tipo"`
	Nome                string        `json:"nome"`
	Codigo              string        `json:"codigo"`
	UnidadeSigla        string        `json:"unidade_sigla"`
	PossuiVariacoes     bool          `json:"possui_variacoes"`
	FatorCompra         string        `json:"fator_compra" doc:"Unidades por embalagem de compra (OE-02); vazio ou 1 = sem embalagem"`
	Custo               string        `json:"custo,omitempty" sensivel:"custo"`
	CustoFinal          string        `json:"custo_final,omitempty" sensivel:"custo"`
	ControlaLote        bool          `json:"controla_lote" doc:"OE-26: o produto controla lote e validade (a entrada exige lote; a saída pode selecionar)"`
	ValidadeObrigatoria bool          `json:"validade_obrigatoria" doc:"OE-26: a entrada sem validade não é salva"`
	Lojas               []EstoqueLoja `json:"lojas"`
	FotoID              *uuid.UUID    `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
}

func (s *Service) ObterParaOperacao(ctx context.Context, tipo Tipo, id uuid.UUID, operacao string) (ItemOperacao, error) {
	var perm string
	switch operacao {
	case "compra":
		perm = prepararCompra
	case "ajuste":
		perm = "estoque.ajustes.criar"
	case "transferencia":
		perm = "estoque.transferencias.criar"
	default:
		return ItemOperacao{}, apperr.InvalidMsg("Operação de estoque inválida.")
	}
	if tipo != Produto && operacao != "compra" {
		return ItemOperacao{}, apperr.InvalidMsg("A operação aceita somente produtos.")
	}
	if err := perms.Require(ctx, perm); err != nil {
		return ItemOperacao{}, err
	}
	var out ItemOperacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		it, err := obterItem(ctx, tx, tipo, id, false, true) // a busca devolve variações
		if err != nil {
			return err
		}
		out = ItemOperacao{
			ID: it.ID, Tipo: it.Tipo, Nome: it.Nome, Codigo: it.Codigo, UnidadeSigla: it.UnidadeSigla,
			PossuiVariacoes: it.PossuiVariacoes, FatorCompra: it.FatorCompra, Lojas: it.Lojas,
			ControlaLote: it.ControleLote.Ativo, ValidadeObrigatoria: it.ControleLote.ValidadeObrigatoria,
		}
		if perms.PodeVerCustos(ctx) {
			out.Custo, out.CustoFinal = it.Custo, it.CustoFinal
		}
		// foto e unidade: a variação sem a própria usa a do produto pai
		return tx.QueryRow(ctx, `SELECT `+anexo.FotoItem("i.id", "i.pai_id")+`,
			coalesce((SELECT u.sigla FROM unidades u WHERE u.id = coalesce(i.unidade_id, (SELECT x.unidade_id FROM itens x WHERE x.id = i.pai_id))), '')
			FROM itens i WHERE i.id = $1`, id).Scan(&out.FotoID, &out.UnidadeSigla)
	})
	return out, err
}

func (s *Service) ListarProdutosParaCompra(ctx context.Context, f Filtro) ([]ItemResumo, int, error) {
	if err := perms.Require(ctx, prepararCompra); err != nil {
		return nil, 0, err
	}
	return s.listar(ctx, Produto, f)
}
