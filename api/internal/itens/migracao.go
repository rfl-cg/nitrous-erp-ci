package itens

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// LinhaMigracao é um item vindo de planilha: os campos do item mais os nomes que precisam virar cadastro (grupo, unidade).
type LinhaMigracao struct {
	In         ItemInput
	Grupo      string // nome do grupo; criado se não existir
	Unidade    string // sigla da unidade; criada se não existir
	ValorVenda string // preço de venda da tabela padrão (produto)
}

// UpsertTx cria o item ou atualiza o que tem o mesmo código (ou, sem código, o mesmo código de barras), numa transação aberta.
// Na atualização só entram os campos preenchidos; saldo de estoque nunca muda por aqui (use movimento.Aplicar).
// Devolve true quando criou e o id do item.
func (s *Service) UpsertTx(ctx context.Context, tx pgx.Tx, tipo Tipo, l LinhaMigracao, c *CacheMigracao) (bool, uuid.UUID, error) {
	if c == nil {
		c = NovoCacheMigracao()
	}
	in := l.In
	in.Codigo, in.CodigoBarras = strings.TrimSpace(in.Codigo), strings.TrimSpace(in.CodigoBarras)
	if strings.EqualFold(in.CodigoBarras, "SEM GTIN") {
		in.CodigoBarras = ""
	}
	id, achou, err := ItemPorChave(ctx, tx, tipo, in.Codigo, in.CodigoBarras)
	if err != nil {
		return false, uuid.Nil, err
	}
	if tipo == Produto && l.Unidade != "" {
		if in.UnidadeID, err = c.unidade(ctx, tx, l.Unidade); err != nil {
			return false, uuid.Nil, err
		}
	}
	if tipo == Produto && l.Grupo != "" {
		if in.GrupoID, err = c.grupo(ctx, tx, l.Grupo); err != nil {
			return false, uuid.Nil, err
		}
	}
	padrao, lojas, err := c.contexto(ctx, tx)
	if err != nil {
		return false, uuid.Nil, err
	}
	if !achou {
		if err := perms.Require(ctx, tipo.perm("criar")); err != nil {
			return false, uuid.Nil, err
		}
		if tipo == Produto {
			if v := strings.TrimSpace(l.ValorVenda); v != "" && padrao != nil {
				in.Precos = []PrecoInput{{TabelaID: *padrao, Valor: &v}}
			}
			if in.UnidadeID == nil {
				in.UnidadeID = c.unidadePadrao(ctx, tx)
			}
		} else {
			in.ValorVenda = l.ValorVenda
		}
		for _, loja := range lojas {
			in.Lojas = append(in.Lojas, EstoqueLoja{LojaID: loja}) // disponível em todas as lojas, sem saldo (o saldo vem pelo passo próprio)
		}
		it, err := s.salvarTx(ctx, tx, tipo, uuid.Nil, in)
		return true, it.ID, err
	}
	if err := perms.Require(ctx, tipo.perm("editar")); err != nil {
		return false, uuid.Nil, err
	}
	antes, err := obter(ctx, tx, tipo, id, false)
	if err != nil {
		return false, uuid.Nil, err
	}
	if antes.PossuiVariacoes || antes.PossuiComposicao {
		return false, uuid.Nil, apperr.InvalidMsg("O item tem variações ou composição; atualize-o pelo cadastro.")
	}
	if err := RecusarCustoItem(ctx, in); err != nil { // só o que a planilha trouxe: o gravado, que vem de inputDe, não conta
		return false, uuid.Nil, err
	}
	novo := sobreporItem(inputDe(antes), in)
	if v := strings.TrimSpace(l.ValorVenda); v != "" {
		if tipo == Servico {
			novo.ValorVenda = v
		} else if padrao != nil {
			trocado := false
			for i := range novo.Precos {
				if novo.Precos[i].TabelaID == *padrao {
					novo.Precos[i].Valor, novo.Precos[i].LucroPct = &v, nil
					trocado = true
				}
			}
			if !trocado {
				novo.Precos = append(novo.Precos, PrecoInput{TabelaID: *padrao, Valor: &v})
			}
		}
	}
	it, err := s.salvarTx(ctx, tx, tipo, id, novo)
	return false, it.ID, err
}

// ItemPorChave acha o item pelo código interno e, sem ele, pelo código de barras. Variações (itens-filho) ficam de fora.
func ItemPorChave(ctx context.Context, tx pgx.Tx, tipo Tipo, codigo, barras string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	var err error
	switch {
	case codigo != "":
		err = tx.QueryRow(ctx, `SELECT id FROM itens WHERE tipo = $1 AND codigo = $2 AND pai_id IS NULL AND deleted_at IS NULL LIMIT 1`, string(tipo), codigo).Scan(&id)
	case barras != "":
		err = tx.QueryRow(ctx, `SELECT id FROM itens WHERE tipo = $1 AND codigo_barras = $2 AND pai_id IS NULL AND deleted_at IS NULL LIMIT 1`, string(tipo), barras).Scan(&id)
	default:
		return uuid.Nil, false, nil
	}
	if err == pgx.ErrNoRows {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// ProdutoPorChave acha o produto (que pode ser uma variação, que tem saldo próprio) pelo código ou pelo código de barras.
func ProdutoPorChave(ctx context.Context, tx pgx.Tx, codigo, barras string) (uuid.UUID, string, bool, error) {
	var id uuid.UUID
	var nome string
	var err error
	switch {
	case strings.TrimSpace(codigo) != "":
		err = tx.QueryRow(ctx, `SELECT id, nome FROM itens WHERE tipo = 'produto' AND codigo = $1 AND deleted_at IS NULL LIMIT 1`, strings.TrimSpace(codigo)).Scan(&id, &nome)
	case strings.TrimSpace(barras) != "":
		err = tx.QueryRow(ctx, `SELECT id, nome FROM itens WHERE tipo = 'produto' AND codigo_barras = $1 AND deleted_at IS NULL LIMIT 1`, strings.TrimSpace(barras)).Scan(&id, &nome)
	default:
		return uuid.Nil, "", false, nil
	}
	if err == pgx.ErrNoRows {
		return uuid.Nil, "", false, nil
	}
	return id, nome, err == nil, err
}

// CacheMigracao guarda o que a migração consulta a cada linha (lojas, tabela de preço padrão, unidades e grupos), lido uma vez.
// Vale para uma transação só: quem desfaz a transação (prévia) precisa de um cache novo na seguinte, porque as unidades e os
// grupos criados no caminho deixam de existir.
type CacheMigracao struct {
	contextoItens
	carregado bool
}

func NovoCacheMigracao() *CacheMigracao { return &CacheMigracao{} }

func (c *CacheMigracao) carregar(ctx context.Context, tx pgx.Tx) error {
	if c.carregado {
		return nil
	}
	ci, err := carregarContextoItens(ctx, tx)
	if err != nil {
		return err
	}
	c.contextoItens, c.carregado = ci, true
	return nil
}

func (c *CacheMigracao) contexto(ctx context.Context, tx pgx.Tx) (*uuid.UUID, []uuid.UUID, error) {
	err := c.carregar(ctx, tx)
	return c.padrao, c.lojas, err
}

func (c *CacheMigracao) unidadePadrao(ctx context.Context, tx pgx.Tx) *uuid.UUID {
	_ = c.carregar(ctx, tx)
	return c.unPadrao
}

// unidade devolve a unidade pela sigla, criando-a (nome = sigla) se ainda não existir.
func (c *CacheMigracao) unidade(ctx context.Context, tx pgx.Tx, sigla string) (*uuid.UUID, error) {
	sigla = strings.ToUpper(strings.TrimSpace(sigla))
	if sigla == "" {
		return nil, nil
	}
	if err := c.carregar(ctx, tx); err != nil {
		return nil, err
	}
	if id, ok := c.unidades[sigla]; ok {
		return &id, nil
	}
	if err := perms.Require(ctx, "itens.auxiliares.criar"); err != nil {
		return nil, err
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO unidades (id, tenant_id, nome, sigla) VALUES ($1, app_tenant(), $2, $2)`, id, sigla); err != nil {
		return nil, err
	}
	c.unidades[sigla] = id
	return &id, nil
}

// Grupo acha o grupo de produtos pelo nome (sem diferença de acento e caixa) ou o cria (migração de categorias).
func (c *CacheMigracao) Grupo(ctx context.Context, tx pgx.Tx, nome string) (*uuid.UUID, error) {
	return c.grupo(ctx, tx, nome)
}

// grupo devolve o grupo de produtos pelo nome (sem acento nem caixa), criando-o se ainda não existir.
func (c *CacheMigracao) grupo(ctx context.Context, tx pgx.Tx, nome string) (*uuid.UUID, error) {
	nome = strings.TrimSpace(nome)
	if nome == "" {
		return nil, nil
	}
	if err := c.carregar(ctx, tx); err != nil {
		return nil, err
	}
	chave := br.Normalize(nome)
	if id, ok := c.grupos[chave]; ok {
		return &id, nil
	}
	if err := perms.Require(ctx, "itens.auxiliares.criar"); err != nil {
		return nil, err
	}
	pr := authctx.Atual(ctx)
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO grupos_produtos (id, tenant_id, nome, slug, regras_fiscais, created_by) VALUES ($1, app_tenant(), $2, $3, '[]', $4)`,
		id, nome, br.Slug(nome), pr.AtorID()); err != nil {
		return nil, err
	}
	c.grupos[chave] = id
	return &id, audit.Log(ctx, tx, "grupo_produto", id, "salvo", map[string]any{"nome": nome})
}

// inputDe transforma o item gravado no ItemInput equivalente (para atualizar só parte dos campos).
func inputDe(it Item) ItemInput {
	in := ItemInput{Nome: it.Nome, Codigo: it.Codigo, CodigoBarras: it.CodigoBarras, GrupoID: it.GrupoID, UnidadeID: it.UnidadeID, UnidadeCompraID: it.UnidadeCompraID,
		FatorCompra: it.FatorCompra, Ativo: &it.Ativo, MovimentaEstoque: &it.MovimentaEstoque, EmiteNota: &it.EmiteNota, VendidoSeparado: &it.VendidoSeparado,
		ComissaoPct: it.ComissaoPct, Custo: it.Custo, DespesasAcessorias: it.DespesasAcessorias, OutrasDespesas: it.OutrasDespesas, ValorVenda: it.ValorVenda,
		PesoBruto: it.PesoBruto, PesoLiquido: it.PesoLiquido, Largura: it.Largura, Altura: it.Altura, Comprimento: it.Comprimento, Descricao: it.Descricao,
		NCM: it.NCM, CEST: it.CEST, Origem: it.Origem, CodBeneficio: it.CodBeneficio, FCI: it.FCI, ProdutoEspecifico: it.ProdutoEspecifico,
		RegrasFiscais: it.RegrasFiscais, CamposExtras: it.CamposExtras, Lojas: it.Lojas, Fornecedores: it.Fornecedores}
	if it.Tipo == Servico {
		fs := it.FiscalServico
		in.FiscalServico = &fs
	}
	for _, p := range it.Precos {
		v := p.Valor
		in.Precos = append(in.Precos, PrecoInput{TabelaID: p.TabelaID, Valor: &v})
	}
	return in
}

// sobreporItem devolve a base com os campos preenchidos de novo por cima.
func sobreporItem(base, novo ItemInput) ItemInput {
	texto := func(dst *string, v string) {
		if strings.TrimSpace(v) != "" {
			*dst = v
		}
	}
	texto(&base.Nome, novo.Nome)
	texto(&base.CodigoBarras, novo.CodigoBarras)
	texto(&base.ComissaoPct, novo.ComissaoPct)
	texto(&base.Custo, novo.Custo)
	texto(&base.DespesasAcessorias, novo.DespesasAcessorias)
	texto(&base.OutrasDespesas, novo.OutrasDespesas)
	texto(&base.PesoBruto, novo.PesoBruto)
	texto(&base.PesoLiquido, novo.PesoLiquido)
	texto(&base.Largura, novo.Largura)
	texto(&base.Altura, novo.Altura)
	texto(&base.Comprimento, novo.Comprimento)
	texto(&base.Descricao, novo.Descricao)
	texto(&base.NCM, novo.NCM)
	texto(&base.CEST, novo.CEST)
	if novo.GrupoID != nil {
		base.GrupoID = novo.GrupoID
	}
	if novo.UnidadeID != nil {
		base.UnidadeID = novo.UnidadeID
	}
	if novo.Origem != nil {
		base.Origem = novo.Origem
	}
	if novo.Ativo != nil {
		base.Ativo = novo.Ativo
	}
	return base
}
