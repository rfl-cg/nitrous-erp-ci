package itens

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// LinhaMigracao é um item vindo de planilha: os campos do item mais os nomes que precisam virar cadastro (grupo, unidade).
type LinhaMigracao struct {
	In         ItemInput
	Grupo      string // nome do grupo; criado se não existir
	Unidade    string // sigla da unidade; criada se não existir
	ValorVenda string // preço de venda da tabela padrão (produto)
	// Lojas onde o item novo fica disponível (vazio = todas as ativas).
	Lojas []uuid.UUID
	// Precos das outras tabelas (produto), além do da tabela padrão.
	Precos []PrecoInput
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
			in.Precos = sobreporPrecos(in.Precos, l.Precos)
			if in.UnidadeID == nil {
				in.UnidadeID = c.unidadePadrao(ctx, tx)
			}
		} else {
			in.ValorVenda = l.ValorVenda
		}
		if len(l.Lojas) > 0 {
			lojas = l.Lojas
		}
		for _, loja := range lojas {
			in.Lojas = append(in.Lojas, EstoqueLoja{LojaID: loja}) // disponível, sem saldo (o saldo vem pelo passo próprio)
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
	novo.Precos = sobreporPrecos(novo.Precos, l.Precos)
	for i := range novo.Lojas {
		novo.Lojas[i].Atual = ""
	}
	for _, loja := range l.Lojas {
		if !slices.ContainsFunc(novo.Lojas, func(e EstoqueLoja) bool { return e.LojaID == loja }) {
			novo.Lojas = append(novo.Lojas, EstoqueLoja{LojaID: loja})
		}
	}
	it, err := s.salvarTx(ctx, tx, tipo, id, novo)
	return false, it.ID, err
}

// sobreporPrecos troca, na base, o preço das tabelas informadas e acrescenta as que faltam.
func sobreporPrecos(base, novos []PrecoInput) []PrecoInput {
	for _, n := range novos {
		i := slices.IndexFunc(base, func(p PrecoInput) bool { return p.TabelaID == n.TabelaID })
		if i < 0 {
			base = append(base, n)
		} else {
			base[i] = n
		}
	}
	return base
}

// Complemento é o que um segundo registro da origem (o mesmo produto noutra loja) ou uma nova leitura acrescenta a um produto que
// já existe: preços de tabela, lojas onde fica disponível e variações que ainda faltam. Nada é apagado.
type Complemento struct {
	ValorVenda string // preço da tabela padrão (vazio = não mexe)
	Precos     []PrecoInput
	Lojas      []uuid.UUID
	Variacoes  []Variacao // entram as que o produto ainda não tem (comparadas pelo nome, sem acento nem caixa)
}

// ComplementarTx aplica o Complemento ao produto, inclusive com grade. Devolve false quando nada mudaria (não grava, para uma
// reexecução não tocar no cadastro).
func (s *Service) ComplementarTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, c Complemento, cache *CacheMigracao) (bool, error) {
	if err := perms.Require(ctx, Produto.perm("editar")); err != nil {
		return false, err
	}
	antes, err := obter(ctx, tx, Produto, id, false)
	if err != nil {
		return false, err
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return false, err
	}
	padrao, _, err := cache.contexto(ctx, tx)
	if err != nil {
		return false, err
	}
	casas := num.Casas(precisao.Valores, 2)
	precos := c.Precos
	if v := strings.TrimSpace(c.ValorVenda); v != "" && padrao != nil {
		precos = sobreporPrecos([]PrecoInput{{TabelaID: *padrao, Valor: &v}}, precos)
	}
	atual := map[uuid.UUID]decimal.Decimal{}
	for _, p := range antes.Precos {
		atual[p.TabelaID] = num.DecOuZero(p.Valor)
	}
	mudou := false
	for _, p := range precos {
		if p.Valor == nil {
			continue
		}
		v, ok := atual[p.TabelaID]
		mudou = mudou || !ok || !v.Equal(precisao.Unitario(apperr.Fields{}, "", *p.Valor).Round(casas))
	}
	in := inputDe(antes)
	in.PossuiVariacoes = antes.PossuiVariacoes
	for i := range in.Lojas {
		in.Lojas[i].Atual = ""
	}
	for _, loja := range c.Lojas {
		if !slices.ContainsFunc(in.Lojas, func(e EstoqueLoja) bool { return e.LojaID == loja }) {
			in.Lojas = append(in.Lojas, EstoqueLoja{LojaID: loja})
			mudou = true
		}
	}
	var padraoAntes decimal.Decimal
	if padrao != nil {
		padraoAntes = atual[*padrao]
	}
	nomes := map[string]bool{}
	for _, v := range antes.Variacoes {
		nomes[br.Normalize(v.Variacao)] = true
		// preço igual ao do produto: a variação segue o produto; preço próprio: fica como está
		if v.Valor != nil && num.DecOuZero(*v.Valor).Equal(padraoAntes) {
			v.Valor = nil
		}
		estoque := slices.Clone(v.Estoque)
		for i := range estoque {
			estoque[i].Atual = ""
		}
		v.Estoque = estoque
		in.Variacoes = append(in.Variacoes, v)
	}
	if antes.PossuiVariacoes {
		for _, v := range c.Variacoes {
			if k := br.Normalize(v.Variacao); k != "" && !nomes[k] {
				nomes[k] = true
				in.Variacoes = append(in.Variacoes, v)
				mudou = true
			}
		}
	}
	if !mudou {
		return false, nil
	}
	in.Precos = sobreporPrecos(in.Precos, precos)
	_, err = s.salvarTx(ctx, tx, Produto, id, in)
	return true, err
}

// TabelaMigracaoTx acha a tabela de preço pelo nome (sem acento nem caixa) ou a cria, ligada à loja. Quem já existe só ganha o
// vínculo com a loja. A tabela nova nasce como as criadas pela tela: ativa, sem lucro sugerido e sem ser a padrão.
func (s *Service) TabelaMigracaoTx(ctx context.Context, tx pgx.Tx, nome string, loja uuid.UUID) (uuid.UUID, error) {
	nome = strings.TrimSpace(nome)
	rows, err := tx.Query(ctx, `SELECT id, nome FROM tabelas_preco ORDER BY created_at, id`)
	if err != nil {
		return uuid.Nil, err
	}
	type tab struct {
		ID   uuid.UUID
		Nome string
	}
	todas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tab])
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	for _, t := range todas {
		if br.Normalize(t.Nome) == br.Normalize(nome) {
			id = t.ID
			break
		}
	}
	nova := id == uuid.Nil
	if nova {
		if err := perms.Require(ctx, "itens.auxiliares.criar"); err != nil {
			return uuid.Nil, err
		}
		if id, err = inserirTabelaTx(ctx, tx, nome, decimal.Zero, "ilimitada", false, true); err != nil {
			return uuid.Nil, err
		}
	}
	ligada := false
	if loja != uuid.Nil {
		tag, err := tx.Exec(ctx, `INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id) VALUES (app_tenant(), $1, $2) ON CONFLICT DO NOTHING`, id, loja)
		if err != nil {
			return uuid.Nil, err
		}
		ligada = tag.RowsAffected() > 0
	}
	if !nova && !ligada {
		return id, nil
	}
	return id, audit.Log(ctx, tx, "tabela_preco", id, "salva", map[string]any{"nome": nome, "loja_id": loja, "origem": "migracao"})
}

// TabelaPropriaDaLojaTx faz da tabela o preço da loja: uso «por regras» e a regra geral de 0% (TabelaPropriaSQL). Só numa tabela ligada
// a essa loja e a nenhuma outra, que não seja a padrão nem tenha regra própria; devolve false quando não dá (as duas lojas usam a mesma
// tabela, por exemplo).
func (s *Service) TabelaPropriaDaLojaTx(ctx context.Context, tx pgx.Tx, tabela, loja uuid.UUID) (bool, error) {
	var serve bool
	if err := tx.QueryRow(ctx, `SELECT NOT t.padrao AND t.ativo AND NOT EXISTS (SELECT 1 FROM tabela_preco_regras r WHERE r.tabela_id = t.id)
			AND EXISTS (SELECT 1 FROM tabela_preco_lojas l WHERE l.tabela_id = t.id AND l.loja_id = $2)
			AND NOT EXISTS (SELECT 1 FROM tabela_preco_lojas l WHERE l.tabela_id = t.id AND l.loja_id <> $2)
		FROM tabelas_preco t WHERE t.id = $1 FOR UPDATE`, tabela, loja).Scan(&serve); err != nil || !serve {
		return false, err
	}
	if err := perms.Require(ctx, "itens.auxiliares.criar"); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE tabelas_preco SET forma_utilizacao = 'regras' WHERE id = $1`, tabela); err != nil {
		return false, err
	}
	regra := RegraPrecoInput{Escopo: "geral", TipoAjuste: "percentual", Prioridade: prioridadePrecoDaLoja}
	id, err := inserirRegraTx(ctx, tx, tabela, regra, decimal.Zero, nil, nil, decimal.Zero, true)
	if err != nil {
		return false, err
	}
	return true, audit.Log(ctx, tx, "tabela_preco_regra", id, "salva", map[string]any{"tabela_id": tabela, "escopo": "geral", "tipo": "percentual", "valor": "0", "origem": "migracao"})
}

// LimitesMigracaoTx põe o estoque mínimo e máximo da origem na loja, só quando o produto ainda não tem nenhum dos dois (o que a
// pessoa ajustar no Nitrous nunca é sobrescrito).
func LimitesMigracaoTx(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID, minimo, maximo decimal.Decimal) error {
	if !minimo.IsPositive() && !maximo.IsPositive() {
		return nil
	}
	mi, ma := decimal.Max(decimal.Zero, minimo).String(), decimal.Max(decimal.Zero, maximo).String()
	tag, err := tx.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id, minimo, maximo) VALUES (app_tenant(), $1, $2, $3::numeric, $4::numeric)
		ON CONFLICT (item_id, loja_id) DO UPDATE SET minimo = EXCLUDED.minimo, maximo = EXCLUDED.maximo WHERE item_lojas.minimo = 0 AND item_lojas.maximo = 0`,
		item, loja, mi, ma)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return audit.Log(ctx, tx, string(Produto), item, "limites_de_estoque", map[string]any{"loja_id": loja, "minimo": mi, "maximo": ma, "origem": "migracao"})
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
