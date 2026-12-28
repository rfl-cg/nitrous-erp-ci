package itens

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// YT-01: item de uma NF-e de fornecedor sem cadastro. «Cadastrar como produto novo» cria o produto com os dados do XML
// (mesmo cadastro de Itens, mesmas regras) e «Ignorar (uso e consumo)» usa um serviço genérico, sem estoque nem produto.

// CodigoUsoConsumo e CodigoAtivoImobilizado são os códigos dos serviços genéricos das linhas de compra que não são mercadoria.
const (
	CodigoUsoConsumo       = "USO-CONSUMO"
	CodigoAtivoImobilizado = "ATIVO-IMOBILIZADO"
)

type ItemNFeInput struct {
	Nome               string     `json:"nome" maxLength:"150" doc:"xProd da nota"`
	NCM                string     `json:"ncm,omitempty" required:"false" jsonschema:"NCM de 8 dígitos (produtos)"`
	CEST               string     `json:"cest,omitempty" required:"false" jsonschema:"CEST da nota (vazio se não informa)"`
	Unidade            string     `json:"unidade,omitempty" required:"false" doc:"Sigla da unidade comercial da nota (uCom). Se não existir no cadastro, é criada"`
	EAN                string     `json:"ean,omitempty" required:"false" doc:"cEAN da nota. Não é incluído se for inválido ou já pertencer a outro produto"`
	Custo              string     `json:"custo,omitempty" required:"false" doc:"Custo unitário da nota" jsonschema:"Custo unitário da nota (vírgula também é aceita; até 4 casas)"`
	FornecedorID       *uuid.UUID `json:"fornecedor_id,omitempty" required:"false" doc:"Fornecedor da nota: recebe o vínculo com o código dele"`
	CodigoNoFornecedor string     `json:"codigo_no_fornecedor,omitempty" required:"false" doc:"cProd da nota"`
}

// CadastrarDaNFe cria o produto a partir do item da nota (permissão de criar produto) com o código do fornecedor vinculado.
func (s *Service) CadastrarDaNFe(ctx context.Context, in ItemNFeInput) (Item, error) {
	if err := perms.Require(ctx, Produto.perm("criar")); err != nil {
		return Item{}, err
	}
	var out Item
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, err := lojasDaEmpresa(ctx, tx)
		if err != nil {
			return err
		}
		item := ItemInput{Nome: strings.TrimSpace(in.Nome), NCM: in.NCM, CEST: in.CEST, Custo: in.Custo, Lojas: lojas}
		if item.Nome == "" {
			return apperr.Invalid(map[string]string{"nome": "Informe o nome."})
		}
		if sigla := strings.TrimSpace(in.Unidade); sigla != "" {
			var uid uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM unidades WHERE lower(sigla) = lower($1) LIMIT 1`, sigla).Scan(&uid)
			if err == pgx.ErrNoRows {
				uid = uuid.Must(uuid.NewV7())
				_, err = tx.Exec(ctx, `INSERT INTO unidades (id, tenant_id, nome, sigla) VALUES ($1, app_tenant(), $2, $2)`, uid, strings.ToUpper(sigla))
			}
			if err != nil {
				return err
			}
			item.UnidadeID = &uid
		}
		if ean := strings.TrimSpace(in.EAN); ean != "" && !strings.EqualFold(ean, "SEM GTIN") {
			d := br.Digits(ean)
			var existe bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE (codigo = $1 OR codigo_barras = $1) AND deleted_at IS NULL) OR EXISTS(SELECT 1 FROM item_embalagens WHERE codigo_barras = $1)`, d).Scan(&existe); err != nil {
				return err
			}
			if d == ean && !existe && (len(d) != 13 || ValidEAN13(d)) {
				item.CodigoBarras = d
			}
		}
		if in.FornecedorID != nil {
			item.Fornecedores = []FornecedorItem{{FornecedorID: *in.FornecedorID, CodigoNoFornecedor: strings.TrimSpace(in.CodigoNoFornecedor)}}
		}
		out, err = s.salvarTx(ctx, tx, Produto, uuid.Nil, item)
		return err
	})
	if !perms.PodeVerCustoItem(ctx) {
		out.ocultarCustos()
	}
	return out, err
}

// ServicoUsoConsumo devolve o serviço genérico «Uso e consumo» da empresa (cria na primeira vez).
func (s *Service) ServicoUsoConsumo(ctx context.Context) (Item, error) {
	return s.servicoGenerico(ctx, CodigoUsoConsumo, "Uso e consumo", "Itens de NF-e de fornecedor ignorados no recebimento: só o financeiro, sem estoque.")
}

// ServicoAtivoImobilizado devolve o serviço genérico «Ativo imobilizado» (cria na primeira vez): o bem comprado para uso da
// empresa entra só no financeiro, e a EFD o trata como ativo (CT-10).
func (s *Service) ServicoAtivoImobilizado(ctx context.Context) (Item, error) {
	return s.servicoGenerico(ctx, CodigoAtivoImobilizado, "Ativo imobilizado", "Bens do ativo imobilizado comprados: só o financeiro, sem estoque.")
}

// servicoGenerico é o serviço das linhas de compra que não são mercadoria. Quem importa NF-e usa, sem precisar da permissão de
// cadastrar serviços.
func (s *Service) servicoGenerico(ctx context.Context, codigo, nome, descricao string) (Item, error) {
	if err := perms.Require(ctx, "estoque.compras.importar|estoque.compras.criar|estoque.compras.editar"); err != nil {
		return Item{}, err
	}
	var out Item
	var err error
	for tentativa := 0; tentativa < 2; tentativa++ {
		out, err = s.obterOuCriarServico(ctx, codigo, nome, descricao)
		// duas chamadas ao mesmo tempo: a perdedora bate no índice único; na segunda volta o serviço já existe
		if !db.ViolouUnica(err) {
			break
		}
	}
	if !perms.PodeVerCustoItem(ctx) {
		out.ocultarCustos()
	}
	return out, err
}

func (s *Service) obterOuCriarServico(ctx context.Context, codigo, nome, descricao string) (Item, error) {
	var out Item
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM itens WHERE codigo = $1 AND tipo = 'servico' AND deleted_at IS NULL LIMIT 1`, codigo).Scan(&id)
		switch err {
		case nil:
			out, err = obter(ctx, tx, Servico, id, false)
			return err
		case pgx.ErrNoRows:
			lojas, err := lojasDaEmpresa(ctx, tx)
			if err != nil {
				return err
			}
			out, err = s.salvarTx(ctx, tx, Servico, uuid.Nil, ItemInput{Nome: nome, Codigo: codigo, Lojas: lojas, Descricao: descricao})
			return err
		}
		return err
	})
	return out, err
}

// lojasDaEmpresa disponibiliza o item novo em todas as lojas, com estoque zerado.
func lojasDaEmpresa(ctx context.Context, tx pgx.Tx) ([]EstoqueLoja, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM lojas ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	out := make([]EstoqueLoja, len(ids))
	for i, id := range ids {
		out[i] = EstoqueLoja{LojaID: id}
	}
	return out, nil
}
