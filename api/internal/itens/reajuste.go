package itens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
)

// PRC-01: reajuste de preços em massa («Reajustar preços» em Itens › Mais ações).
//
// Regra (percentual ou valor, com arredondamento) sobre o preço de venda de UMA tabela e/ou o custo do cadastro, para os itens que
// o filtro escolhe. A prévia mostra linha a linha o que mudaria; aplicar grava cada item pelo MESMO caminho da ficha
// (obter → inputDe → salvarTx), então a versão otimista (O-06), o histórico de valores (IT-01) e a auditoria do item enxergam a
// mudança. Item editado no meio da operação é pulado e listado. Desfazer grava os valores antigos de novo (nunca apaga) e só mexe
// no item que ninguém editou depois. Nesta primeira versão, itens com variações ou composição (kit) ficam de fora, listados.

const (
	// maxItensReajuste segura uma aplicação numa transação só; acima disso o filtro precisa ser mais estreito.
	maxItensReajuste = 2000
	// reajusteGrandeItens e reajusteGrandePct: acima disso o reajuste só é aplicado por uma pessoa logada, que confirma.
	reajusteGrandeItens = 200
	reajusteGrandePct   = 30
	maxPuladosGuardados = 200

	CodigoReajusteMudou  = "reajuste_mudou"
	CodigoReajusteGrande = "reajuste_grande"
	permEditarReajuste   = "itens.produtos.editar"
)

// FiltroReajuste escolhe os produtos do reajuste; o mesmo filtro das listas de itens.
type FiltroReajuste struct {
	GrupoID       *uuid.UUID  `json:"grupo_id,omitempty" required:"false" doc:"Apenas produtos deste grupo (e dos subgrupos)"`
	FornecedorID  *uuid.UUID  `json:"fornecedor_id,omitempty" required:"false" doc:"Apenas produtos deste fornecedor"`
	CampoMarcaID  string      `json:"campo_marca_id,omitempty" required:"false" doc:"Id do campo extra «Marca» (use com marca)"`
	Marca         string      `json:"marca,omitempty" required:"false" maxLength:"80" doc:"Texto da marca"`
	Q             string      `json:"q,omitempty" required:"false" maxLength:"120" doc:"Busca por nome, código ou código de barras"`
	SomenteAtivos *bool       `json:"somente_ativos,omitempty" required:"false" doc:"Padrão: verdadeiro"`
	IDs           []uuid.UUID `json:"ids,omitempty" required:"false" maxItems:"1000" doc:"Apenas estes produtos (a seleção da lista)"`
	// Filtros da referência (estoque-54). CompraNumero reajusta os produtos de uma compra; o número é por loja.
	CompraNumero    *int64     `json:"compra_numero,omitempty" required:"false" minimum:"1" doc:"Apenas os produtos desta compra (número da compra na loja do filtro; sem loja, na loja atual). Exige estoque.compras.ver"`
	LojaID          *uuid.UUID `json:"loja_id,omitempty" required:"false" doc:"Apenas produtos disponíveis nesta loja; a situação de estoque considera o saldo dela"`
	SituacaoEstoque string     `json:"situacao_estoque,omitempty" required:"false" enum:"sem_estoque,com_estoque,minimo_alcancado,maximo_alcancado," mcpenum:"sem_estoque,com_estoque,minimo_alcancado,maximo_alcancado" doc:"Saldo (nas suas lojas, ou na loja do filtro). Valores: sem_estoque (zero ou menos), com_estoque, minimo_alcancado, maximo_alcancado"`
	CampoModeloID   string     `json:"campo_modelo_id,omitempty" required:"false" doc:"Id do campo extra «Modelo» (use com modelo)"`
	Modelo          string     `json:"modelo,omitempty" required:"false" maxLength:"80" doc:"Texto do modelo"`
}

// RegraReajuste é a conta: o quanto muda, em que campos e como arredonda o preço.
type RegraReajuste struct {
	Modo       string     `json:"modo" enum:"percentual,valor" doc:"percentual: +8 ou -5 (%); valor: +2,50 ou -1 (R$) somado ao atual"`
	Valor      string     `json:"valor" doc:"Número com sinal. Ex.: 8, -5, 2,50"`
	Campos     []string   `json:"campos" minItems:"1" maxItems:"2" enum:"preco,custo" doc:"O que reajustar: preço de venda e/ou custo (custo apenas com relatorios.custos.ver). Valores: preco, custo"`
	Arredondar string     `json:"arredondar,omitempty" required:"false" enum:"nenhum,00,50,90,99," doc:"Termina o preço de venda em ,00 ,50 ,90 ou ,99 (o centavo mais próximo). Valores: nenhum, 00, 50, 90, 99"`
	TabelaID   *uuid.UUID `json:"tabela_id,omitempty" required:"false" doc:"Tabela do preço de venda (vazio: a tabela padrão)"`
}

type PreviaReajusteInput struct {
	Filtro  FiltroReajuste `json:"filtro" doc:"Quais produtos entram no reajuste"`
	Regra   RegraReajuste  `json:"regra" doc:"Cálculo: valor da alteração, campos afetados e arredondamento"`
	Pagina  int            `json:"pagina,omitempty" required:"false" minimum:"1" doc:"Página das linhas (1 = primeira)"`
	PorPag  int            `json:"por_pagina,omitempty" required:"false" minimum:"1" maximum:"500" doc:"Linhas por página (até 500)"`
	TodasAs bool           `json:"-"`
}

type AplicarReajusteInput struct {
	Descricao        string         `json:"descricao,omitempty" required:"false" maxLength:"200" doc:"Nome do reajuste no histórico. Ex.: Fornecedor X, +8%"`
	Filtro           FiltroReajuste `json:"filtro" doc:"Quais produtos entram no reajuste (o mesmo da prévia)"`
	Regra            RegraReajuste  `json:"regra" doc:"Cálculo: valor da alteração, campos afetados e arredondamento (a mesma da prévia)"`
	EsperadoAfetados *int           `json:"esperado_afetados,omitempty" required:"false" minimum:"0" doc:"Quantos produtos a prévia mostrou: se a lista mudou desde então, recusa (409) para ver a prévia novamente"`
	ConfirmarGrande  bool           `json:"confirmar_grande,omitempty" required:"false" doc:"Obrigatório quando a prévia indica exige_confirmacao: muitos produtos ou percentual alto"`
}

type LinhaReajuste struct {
	ItemID        uuid.UUID  `json:"item_id"`
	Codigo        string     `json:"codigo"`
	Nome          string     `json:"nome"`
	GrupoNome     string     `json:"grupo_nome"`
	PrecoAtual    string     `json:"preco_atual,omitempty" required:"false"`
	PrecoNovo     string     `json:"preco_novo,omitempty" required:"false"`
	PrecoVariacao string     `json:"preco_variacao_pct,omitempty" required:"false" doc:"Variação do preço, em %"`
	CustoAtual    string     `json:"custo_atual,omitempty" required:"false" doc:"Apenas com relatorios.custos.ver" sensivel:"custo"`
	CustoNovo     string     `json:"custo_novo,omitempty" required:"false"`
	CustoVariacao string     `json:"custo_variacao_pct,omitempty" required:"false"`
	MargemAtual   string     `json:"margem_atual_pct,omitempty" required:"false" doc:"Markup: acréscimo do preço sobre o custo final (preço ÷ custo − 1), em %. Não é a margem sobre a venda. Apenas com relatorios.custos.ver"`
	MargemNova    string     `json:"margem_nova_pct,omitempty" required:"false" doc:"Markup depois do reajuste (preço novo ÷ custo novo − 1), em %"`
	Avisos        []string   `json:"avisos" doc:"Ex.: margem negativa"`
	Pulado        bool       `json:"pulado" doc:"Sem alteração (ver motivo)"`
	Motivo        string     `json:"motivo,omitempty" required:"false"`
	FotoID        *uuid.UUID `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
}

type PreviaReajuste struct {
	Linhas            []LinhaReajuste `json:"linhas"`
	Total             int             `json:"total" doc:"Produtos localizados pelo filtro"`
	Afetados          int             `json:"afetados" doc:"Produtos com alteração de valor"`
	Pulados           int             `json:"pulados"`
	MargemNegativa    int             `json:"margem_negativa" doc:"Quantidade de produtos que passariam a ser vendidos abaixo do custo (apenas com custos.ver)"`
	TabelaID          *uuid.UUID      `json:"tabela_id,omitempty" required:"false"`
	TabelaNome        string          `json:"tabela_nome,omitempty" required:"false"`
	PodeVerCusto      bool            `json:"pode_ver_custo"`
	ExigeConfirmacao  bool            `json:"exige_confirmacao" doc:"Reajuste grande: apenas um usuário pode aplicar, marcando confirmar_grande"`
	MotivoConfirmacao string          `json:"motivo_confirmacao,omitempty" required:"false"`
	Excedeu           bool            `json:"excedeu_limite" doc:"Mais produtos que o limite por reajuste: estreite o filtro"`
	Limite            int             `json:"limite"`
	Pagina            int             `json:"pagina"`
	PorPagina         int             `json:"por_pagina"`
}

type PuladoReajuste struct {
	ItemID uuid.UUID `json:"item_id"`
	Codigo string    `json:"codigo"`
	Nome   string    `json:"nome"`
	Motivo string    `json:"motivo"`
}

type ResultadoReajuste struct {
	ID        uuid.UUID        `json:"id"`
	Aplicados int              `json:"aplicados" doc:"Produtos reajustados"`
	Pulados   []PuladoReajuste `json:"pulados" doc:"Produtos que ficaram como estavam, com o motivo (ex.: editado no meio da operação)"`
}

// ---------- Contas (centavos inteiros, nunca float) ----------

func divFloor(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// arredondarFinal leva o valor ao centavo final pedido (00, 50, 90 ou 99) mais próximo; no meio, sobe. Se der zero ou menos, devolve o valor como está.
func arredondarFinal(v decimal.Decimal, modo string) decimal.Decimal {
	if modo == "" || modo == "nenhum" {
		return v
	}
	var r int64
	switch modo {
	case "00":
		r = 0
	case "50":
		r = 50
	case "90":
		r = 90
	case "99":
		r = 99
	default:
		return v
	}
	cents := v.Mul(decimal.NewFromInt(100)).Round(0).IntPart()
	alvo := divFloor(cents-r+50, 100)*100 + r
	if alvo <= 0 {
		return v
	}
	return decimal.New(alvo, -2)
}

// novoValor aplica a regra a um valor. O arredondamento final só vale para o preço de venda.
func (r RegraReajuste) novoValor(atual decimal.Decimal, casas int32, preco bool, pct, valor decimal.Decimal) decimal.Decimal {
	var n decimal.Decimal
	if r.Modo == "percentual" {
		n = atual.Mul(decimal.NewFromInt(100).Add(pct)).Div(decimal.NewFromInt(100))
	} else {
		n = atual.Add(valor)
	}
	n = n.Round(casas)
	if preco {
		n = arredondarFinal(n, r.Arredondar)
	}
	return n
}

func variacaoPct(antes, depois decimal.Decimal) string {
	if !antes.IsPositive() {
		return ""
	}
	return depois.Sub(antes).Div(antes).Mul(decimal.NewFromInt(100)).Round(2).StringFixed(2)
}

func margemPct(preco, custoFinal decimal.Decimal) string {
	if !custoFinal.IsPositive() {
		return ""
	}
	return preco.Div(custoFinal).Sub(decimal.NewFromInt(1)).Mul(decimal.NewFromInt(100)).Round(2).StringFixed(2)
}

// ---------- Plano (prévia e aplicação usam o mesmo) ----------

type candidatoReajuste struct {
	ID                    uuid.UUID
	Codigo, Nome, Grupo   string
	Variacoes, Composicao bool
	Custo, Desp, Outras   decimal.Decimal
	Versao                time.Time
	Preco                 *decimal.Decimal
}

type valorMuda struct{ antes, depois decimal.Decimal }

type linhaPlano struct {
	c      candidatoReajuste
	preco  *valorMuda
	custo  *valorMuda
	avisos []string
	motivo string
}

func (l linhaPlano) muda() bool { return l.preco != nil || l.custo != nil }

type planoReajuste struct {
	compraLoja *uuid.UUID // loja da compra que escolheu os produtos
	linhas     []linhaPlano
	total      int
	afetados   int
	negativas  int
	tabelaID   *uuid.UUID
	tabelaNome string
	excedeu    bool
	grande     bool
	motivo     string
	precisao   num.Precisao
}

func (r *RegraReajuste) validar(ctx context.Context) (pct, valor decimal.Decimal, err error) {
	f := apperr.Fields{}
	n := num.Dec(f, "regra.valor", r.Valor)
	if strings.TrimSpace(r.Valor) == "" {
		f.Add("regra.valor", "Informe o valor do reajuste.")
	}
	if r.Modo == "percentual" {
		pct = n
		if pct.LessThanOrEqual(decimal.NewFromInt(-100)) || pct.GreaterThan(decimal.NewFromInt(1000)) {
			f.Add("regra.valor", "O percentual precisa ficar entre -100 e 1000.")
		}
	} else {
		valor = n
	}
	if n.IsZero() {
		f.Add("regra.valor", "O reajuste não pode ser zero.")
	}
	campos := map[string]bool{}
	for _, c := range r.Campos {
		campos[c] = true
	}
	if !campos["preco"] && !campos["custo"] {
		f.Add("regra.campos", "Selecione o que será reajustado: preço de venda e/ou custo.")
	}
	if campos["custo"] && !perms.PodeVerCustos(ctx) {
		f.Add("regra.campos", "Reajustar o custo exige a permissão de ver custos.")
	}
	return pct, valor, f.Err()
}

func (r RegraReajuste) tem(campo string) bool { return slices.Contains(r.Campos, campo) }

func (f FiltroReajuste) comum() Filtro {
	out := Filtro{Q: f.Q, IDs: f.IDs, Ativo: "true", CampoExtraID: f.CampoMarcaID, CampoExtraValor: strings.TrimSpace(f.Marca)}
	if f.SomenteAtivos != nil && !*f.SomenteAtivos {
		out.Ativo = ""
	}
	if f.GrupoID != nil {
		out.GrupoID = f.GrupoID.String()
	}
	if f.FornecedorID != nil {
		out.FornecedorID = f.FornecedorID.String()
	}
	if f.LojaID != nil {
		out.LojaID = f.LojaID.String()
	}
	out.SituacaoEstoque = f.SituacaoEstoque
	if f.CampoModeloID != "" && strings.TrimSpace(f.Modelo) != "" {
		b, _ := json.Marshal(map[string]string{f.CampoModeloID: strings.TrimSpace(f.Modelo)})
		out.CamposExtras = string(b)
	}
	return out
}

// conferirFiltroReajuste recusa o filtro que a lista de itens ignoraria: no reajuste, ignorar quer dizer «todos os produtos».
func conferirFiltroReajuste(f FiltroReajuste) error {
	c := apperr.Fields{}
	par := func(campoTexto, texto, campoID, id, nome string) {
		switch {
		case texto == "" && id == "":
		case strings.TrimSpace(texto) == "":
			c.Add("filtro."+campoTexto, "Informe o texto "+nome+" junto com o campo.")
		case id == "":
			c.Add("filtro."+campoID, "Informe o campo "+nome+" ("+campoID+") junto com o texto.")
		}
	}
	par("marca", f.Marca, "campo_marca_id", f.CampoMarcaID, "da marca")
	par("modelo", f.Modelo, "campo_modelo_id", f.CampoModeloID, "do modelo")
	if s := f.SituacaoEstoque; s != "" && !slices.Contains([]string{"sem_estoque", "com_estoque", "minimo_alcancado", "maximo_alcancado"}, s) {
		c.Add("filtro.situacao_estoque", "Situação de estoque desconhecida. Use sem_estoque, com_estoque, minimo_alcancado ou maximo_alcancado.")
	}
	if f.Q != "" && len(busca.Termos(f.Q)) == 0 {
		c.Add("filtro.q", "A busca não tem letras nem números.")
	}
	if f.IDs != nil && len(f.IDs) == 0 {
		c.Add("filtro.ids", "A lista de produtos veio vazia.")
	}
	return c.Err()
}

// filtroDoReajuste confere loja e compra e devolve o filtro da lista de itens: o saldo só soma as lojas que a pessoa acessa e
// «pela compra» vira a lista de ids dos produtos dela (nenhum produto: um id que não existe, para o filtro não sumir).
// Devolve também a loja da compra usada (nil sem filtro de compra), que vai para o histórico: o número só vale dentro dela.
func filtroDoReajuste(ctx context.Context, tx pgx.Tx, flt FiltroReajuste) (Filtro, *uuid.UUID, error) {
	if err := conferirFiltroReajuste(flt); err != nil {
		return Filtro{}, nil, err
	}
	out := flt.comum()
	if err := out.tiparExtras(ctx, tx, Produto); err != nil {
		return out, nil, err
	}
	if flt.LojaID != nil {
		if err := perms.RequireLoja(ctx, tx, *flt.LojaID); err != nil {
			return out, nil, err
		}
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "filtro.loja_id", "lojas", *flt.LojaID); err != nil {
			return out, nil, err
		}
		if err := f.Err(); err != nil {
			return out, nil, err
		}
	}
	var err error
	if out.Lojas, _, err = perms.Restrito(ctx, tx); err != nil {
		return out, nil, err
	}
	if flt.CompraNumero == nil {
		return out, nil, nil
	}
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return out, nil, err
	}
	var informada uuid.UUID
	if flt.LojaID != nil {
		informada = *flt.LojaID
	}
	loja, err := perms.LojaAlvo(ctx, tx, informada)
	if err != nil {
		return out, nil, err
	}
	naoAchou := apperr.Invalid(map[string]string{"filtro.compra_numero": fmt.Sprintf("Não há compra nº %d nesta loja.", *flt.CompraNumero)})
	var compra uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id FROM compras WHERE loja_id = $1 AND numero = $2 AND deleted_at IS NULL`, loja, *flt.CompraNumero).Scan(&compra); {
	case errors.Is(err, pgx.ErrNoRows):
		return out, nil, naoAchou
	case err != nil:
		return out, nil, err
	}
	// fora do escopo responde igual à compra que não existe
	if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCompras, acesso.OpVer, compra, ""); err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return out, nil, naoAchou
		}
		return out, nil, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT coalesce(i.pai_id, i.id) FROM compra_itens x JOIN itens i ON i.id = x.item_id WHERE x.compra_id = $1 AND x.tipo = 'produto'`, compra)
	if err != nil {
		return out, nil, err
	}
	daCompra, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return out, nil, err
	}
	if len(flt.IDs) > 0 { // a seleção da lista e a compra: valem os dois
		daCompra = slices.DeleteFunc(daCompra, func(id uuid.UUID) bool { return !slices.Contains(flt.IDs, id) })
	}
	if len(daCompra) == 0 {
		daCompra = []uuid.UUID{uuid.Nil}
	}
	out.IDs = daCompra
	return out, &loja, nil
}

// consultaCandidatosReajuste monta a consulta dos candidatos: o FROM com o WHERE do filtro (montar) mais o preço da tabela, que entra como o
// argumento seguinte aos do filtro. Função à parte para o teste dourado conferir o SQL sem banco.
func consultaCandidatosReajuste(from string, args []any, tabelaPreco *uuid.UUID) (string, []any) {
	c := db.NovasCondicoes().ComArgs(args...)
	q := `SELECT i.id, i.codigo, i.nome, coalesce(g.nome,''), i.possui_variacoes, i.possui_composicao, i.custo, i.despesas_acessorias, i.outras_despesas, i.updated_at,
		(SELECT p.valor FROM item_precos p WHERE p.item_id = i.id AND p.tabela_id = ` + c.Param(tabelaPreco) + `::uuid)` + from +
		fmt.Sprintf(` ORDER BY i.nome, i.codigo LIMIT %d`, maxItensReajuste+1)
	return q, c.Args
}

func (s *Service) planejar(ctx context.Context, tx pgx.Tx, flt FiltroReajuste, regra RegraReajuste) (planoReajuste, error) {
	var pl planoReajuste
	pct, valor, err := regra.validar(ctx)
	if err != nil {
		return pl, err
	}
	// grupo, fornecedor e tabela precisam ser da empresa (RLS): o de outra empresa não existe aqui
	f := apperr.Fields{}
	if flt.GrupoID != nil {
		if err := confere(ctx, tx, f, "filtro.grupo_id", "grupos_produtos", *flt.GrupoID); err != nil {
			return pl, err
		}
	}
	if flt.FornecedorID != nil {
		if err := confere(ctx, tx, f, "filtro.fornecedor_id", "fornecedores", *flt.FornecedorID); err != nil {
			return pl, err
		}
	}
	if regra.tem("preco") {
		var id uuid.UUID
		var nome string
		var e error
		if regra.TabelaID != nil {
			e = tx.QueryRow(ctx, `SELECT id, nome FROM tabelas_preco WHERE id = $1 AND ativo`, *regra.TabelaID).Scan(&id, &nome)
		} else {
			e = tx.QueryRow(ctx, `SELECT id, nome FROM tabelas_preco WHERE padrao AND ativo LIMIT 1`).Scan(&id, &nome)
		}
		switch {
		case errors.Is(e, pgx.ErrNoRows):
			f.Add("regra.tabela_id", "Tabela de preço não encontrada.")
		case e != nil:
			return pl, e
		default:
			pl.tabelaID, pl.tabelaNome = &id, nome
		}
	}
	if err := f.Err(); err != nil {
		return pl, err
	}
	if pl.precisao, err = num.LerPrecisao(ctx, tx); err != nil {
		return pl, err
	}
	casas := num.Casas(pl.precisao.Valores, 2)

	// o preço lido serve à margem e ao aviso de margem negativa; reajuste só de custo usa a tabela padrão, sem gravá-la no
	// histórico nem mexer em preço (pl.tabelaID segue vazio)
	tabelaPreco := pl.tabelaID
	if !regra.tem("preco") {
		var id uuid.UUID
		switch e := tx.QueryRow(ctx, `SELECT id FROM tabelas_preco WHERE padrao AND ativo LIMIT 1`).Scan(&id); {
		case e == nil:
			tabelaPreco = &id
		case !errors.Is(e, pgx.ErrNoRows):
			return pl, e
		}
	}
	filtro, compraLoja, err := filtroDoReajuste(ctx, tx, flt)
	pl.compraLoja = compraLoja
	if err != nil {
		return pl, err
	}
	from, args := s.montar(Produto, filtro, true)
	q, args := consultaCandidatosReajuste(from, args, tabelaPreco)
	// x:ok sql: q é literal de reajuste com fragmentos fixos e valores em $n
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return pl, err
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (candidatoReajuste, error) {
		var c candidatoReajuste
		return c, r.Scan(&c.ID, &c.Codigo, &c.Nome, &c.Grupo, &c.Variacoes, &c.Composicao, &c.Custo, &c.Desp, &c.Outras, &c.Versao, &c.Preco)
	})
	if err != nil {
		return pl, err
	}
	if len(cands) > maxItensReajuste {
		pl.excedeu = true
		//texto:ok fatia de candidatos, não texto
		cands = cands[:maxItensReajuste]
	}
	verCusto := perms.PodeVerCustos(ctx)
	pl.total = len(cands)
	for _, c := range cands {
		l := linhaPlano{c: c, avisos: []string{}}
		switch {
		case c.Variacoes:
			l.motivo = "Tem variações: reajuste pela ficha do produto."
		case c.Composicao:
			l.motivo = "É um kit (composição): reajuste pela ficha do produto."
		default:
			custoFinal := c.Custo.Add(c.Desp).Add(c.Outras)
			precoDepois := (*decimal.Decimal)(nil)
			var motivos []string
			if regra.tem("preco") {
				switch {
				case c.Preco == nil || !c.Preco.IsPositive():
					motivos = append(motivos, "Sem preço de venda nesta tabela.")
				default:
					if n := regra.novoValor(*c.Preco, casas, true, pct, valor); !n.IsPositive() {
						motivos = append(motivos, "O novo preço ficaria zero ou negativo.")
					} else if !n.Equal(*c.Preco) {
						l.preco = &valorMuda{*c.Preco, n}
					} else {
						motivos = append(motivos, "O preço não é alterado por esta regra.")
					}
				}
			}
			if regra.tem("custo") {
				switch {
				case !c.Custo.IsPositive():
					motivos = append(motivos, "Sem custo cadastrado.")
				default:
					if n := regra.novoValor(c.Custo, casas, false, pct, valor); !n.IsPositive() {
						motivos = append(motivos, "O novo custo ficaria zero ou negativo.")
					} else if !n.Equal(c.Custo) {
						l.custo = &valorMuda{c.Custo, n}
					} else {
						motivos = append(motivos, "O custo não é alterado por esta regra.")
					}
				}
			}
			if !l.muda() {
				l.motivo = strings.Join(motivos, " ")
			} else {
				custoDepois := custoFinal
				if l.custo != nil {
					custoDepois = l.custo.depois.Add(c.Desp).Add(c.Outras)
				}
				if l.preco != nil {
					precoDepois = &l.preco.depois
				} else if c.Preco != nil {
					precoDepois = c.Preco
				}
				if verCusto && precoDepois != nil && custoDepois.IsPositive() && precoDepois.LessThan(custoDepois) {
					l.avisos = append(l.avisos, "Margem negativa: o preço fica abaixo do custo.")
					pl.negativas++
				}
				if len(motivos) > 0 { // um dos campos não muda; o outro sim
					l.avisos = append(l.avisos, strings.Join(motivos, " "))
				}
			}
		}
		if l.muda() {
			pl.afetados++
		}
		pl.linhas = append(pl.linhas, l)
	}
	if pl.afetados > reajusteGrandeItens {
		pl.grande, pl.motivo = true, fmt.Sprintf("Mais de %d produtos serão alterados.", reajusteGrandeItens)
	} else if regra.Modo == "percentual" && pct.Abs().GreaterThan(decimal.NewFromInt(reajusteGrandePct)) {
		pl.grande, pl.motivo = true, fmt.Sprintf("O percentual excede %d%%.", reajusteGrandePct)
	}
	return pl, nil
}

func (pl planoReajuste) linhaWeb(l linhaPlano, verCusto bool) LinhaReajuste {
	t := pl.precisao.UnitarioTexto
	out := LinhaReajuste{ItemID: l.c.ID, Codigo: l.c.Codigo, Nome: l.c.Nome, GrupoNome: l.c.Grupo, Avisos: slices.Clone(l.avisos), Pulado: !l.muda(), Motivo: l.motivo}
	custoFinal := l.c.Custo.Add(l.c.Desp).Add(l.c.Outras)
	if l.c.Preco != nil {
		out.PrecoAtual = t(*l.c.Preco)
	}
	if l.preco != nil {
		out.PrecoNovo, out.PrecoVariacao = t(l.preco.depois), variacaoPct(l.preco.antes, l.preco.depois)
	}
	if verCusto {
		out.CustoAtual = t(l.c.Custo)
		if l.custo != nil {
			out.CustoNovo, out.CustoVariacao = t(l.custo.depois), variacaoPct(l.custo.antes, l.custo.depois)
			custoFinal = l.custo.depois.Add(l.c.Desp).Add(l.c.Outras)
		}
		if l.c.Preco != nil {
			out.MargemAtual = margemPct(*l.c.Preco, l.c.Custo.Add(l.c.Desp).Add(l.c.Outras))
			novo := *l.c.Preco
			if l.preco != nil {
				novo = l.preco.depois
			}
			out.MargemNova = margemPct(novo, custoFinal)
		}
	}
	return out
}

// PreviaReajuste mostra, sem gravar nada, o que o reajuste faria em cada produto.
func (s *Service) PreviaReajuste(ctx context.Context, in PreviaReajusteInput) (PreviaReajuste, error) {
	if err := perms.Require(ctx, permEditarReajuste); err != nil {
		return PreviaReajuste{}, err
	}
	var out PreviaReajuste
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		pl, err := s.planejar(ctx, tx, in.Filtro, in.Regra)
		if err != nil {
			return err
		}
		verCusto := perms.PodeVerCustos(ctx)
		out = PreviaReajuste{Linhas: []LinhaReajuste{}, Total: pl.total, Afetados: pl.afetados, Pulados: pl.total - pl.afetados, MargemNegativa: pl.negativas,
			TabelaID: pl.tabelaID, TabelaNome: pl.tabelaNome, PodeVerCusto: verCusto, ExigeConfirmacao: pl.grande, MotivoConfirmacao: pl.motivo,
			Excedeu: pl.excedeu, Limite: maxItensReajuste, Pagina: max(in.Pagina, 1), PorPagina: in.PorPag}
		if out.PorPagina <= 0 {
			out.PorPagina = 50
		}
		ini, fim := (out.Pagina-1)*out.PorPagina, out.Pagina*out.PorPagina //janela:ok fatia em memória das linhas da prévia, não é SQL
		if in.TodasAs {
			ini, fim = 0, len(pl.linhas)
		}
		for i, l := range pl.linhas {
			if i >= ini && i < fim {
				out.Linhas = append(out.Linhas, pl.linhaWeb(l, verCusto))
			}
		}
		return anexo.PreencherFotos(ctx, tx, out.Linhas, func(l *LinhaReajuste) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
	})
	return out, err
}

// ExportarPreviaReajuste gera a planilha da prévia (todas as linhas), pelo mesmo gerador das listas.
func (s *Service) ExportarPreviaReajuste(ctx context.Context, in PreviaReajusteInput, formato string) ([]byte, string, error) {
	in.TodasAs = true
	pv, err := s.PreviaReajuste(ctx, in)
	if err != nil {
		return nil, "", err
	}
	header := []string{"Código", "Produto", "Grupo", "Preço atual", "Preço novo", "Variação %"}
	if pv.PodeVerCusto {
		header = append(header, "Custo atual", "Custo novo", "Markup atual %", "Markup novo %")
	}
	header = append(header, "Situação")
	virg := br.Virgula
	var linhas [][]string
	for _, l := range pv.Linhas {
		x := []string{l.Codigo, l.Nome, l.GrupoNome, virg(l.PrecoAtual), virg(l.PrecoNovo), virg(l.PrecoVariacao)}
		if pv.PodeVerCusto {
			x = append(x, virg(l.CustoAtual), virg(l.CustoNovo), virg(l.MargemAtual), virg(l.MargemNova))
		}
		sit := strings.Join(l.Avisos, " ")
		if l.Pulado {
			sit = "Não alterado: " + l.Motivo
		}
		linhas = append(linhas, append(x, sit))
	}
	nome := "reajuste-previa-" + br.Hoje()
	if formato == "csv" {
		b, err := planilha.ToCSV(header, linhas)
		return b, nome + ".csv", err
	}
	b, err := planilha.ToXLSX("Reajuste", header, linhas)
	return b, nome + ".xlsx", err
}

// ---------- Gravar (pelo caminho da ficha) ----------

// reajustarItem grava os valores novos do produto como a ficha faria: lê o item travado, confere a versão, monta o mesmo
// ItemInput e chama salvarTx (que audita o de/para). Devolve o item gravado.
func (s *Service) reajustarItem(ctx context.Context, tx pgx.Tx, id uuid.UUID, versao time.Time, tabela *uuid.UUID, preco, custo *decimal.Decimal, precisao num.Precisao) (Item, error) {
	a, err := obter(ctx, tx, Produto, id, true)
	if err != nil {
		return Item{}, err
	}
	if err := edicao.Conferir(&versao, a.AtualizadoEm); err != nil {
		return Item{}, err
	}
	in := inputDe(a)
	for i := range in.Lojas {
		in.Lojas[i].Atual = "" // vazio mantém o saldo: o reajuste não mexe em estoque
	}
	if custo != nil {
		in.Custo = precisao.UnitarioTexto(*custo)
	}
	if preco != nil && tabela != nil {
		v := precisao.UnitarioTexto(*preco)
		achou := false
		for i := range in.Precos {
			if in.Precos[i].TabelaID == *tabela {
				in.Precos[i].Valor, achou = &v, true
			}
		}
		if !achou {
			return Item{}, apperr.InvalidMsg("O produto não tem preço nesta tabela.")
		}
	}
	in.versao = &versao
	return s.salvarTx(ctx, tx, Produto, id, in)
}

// motivoDeCusto marca os motivos de pulo que falam de custo: quem não vê custos não os lê (o custo não aparece nem por exclusão).
func motivoDeCusto(p PuladoReajuste) bool {
	return strings.Contains(strings.ToLower(p.Motivo), "custo")
}

func pular(l candidatoReajuste, motivo string) PuladoReajuste {
	return PuladoReajuste{ItemID: l.ID, Codigo: l.Codigo, Nome: l.Nome, Motivo: motivo}
}

// motivoDePulo diz por que um item não foi gravado, ou devolve false quando o erro não é do item (e deve parar tudo).
func motivoDePulo(err error) (string, bool) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return "", false
	}
	if ae.Code == edicao.CodigoVersaoDesatualizada {
		return "Foi editado durante o reajuste: não foi alterado.", true
	}
	if ae.Kind == apperr.KindNotFound {
		return "Foi excluído durante o reajuste.", true
	}
	if ae.Kind == apperr.KindInvalid || ae.Kind == apperr.KindConflict || ae.Kind == apperr.KindForbidden {
		return "Não foi possível regravar o produto: " + ae.Error(), true
	}
	return "", false
}

// errItemPulado faz o savepoint de um item do desfazer ser desfeito sem ser um erro: o motivo do pulo já está guardado.
var errItemPulado = errors.New("item pulado")

// AplicarReajuste aplica a regra aos produtos do filtro. Cada produto é gravado pela ficha, dentro de um ponto de salvamento:
// o que mudou no meio do caminho (ou não regrava) é pulado e listado, e o resto segue. Tudo numa transação só.
// Com Idempotency-Key, a repetição do envio devolve o resultado original, sem aplicar o percentual de novo.
func (s *Service) AplicarReajuste(ctx context.Context, in AplicarReajusteInput) (ResultadoReajuste, error) {
	if err := perms.Require(ctx, permEditarReajuste); err != nil {
		return ResultadoReajuste{}, err
	}
	res := ResultadoReajuste{Pulados: []PuladoReajuste{}}
	err := idempotencia.Tx(ctx, s.db, &res, func(tx pgx.Tx) error {
		pl, err := s.planejar(ctx, tx, in.Filtro, in.Regra)
		if err != nil {
			return err
		}
		if pl.tabelaID != nil { // só preenchida quando o reajuste mexe no preço
			if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, *pl.tabelaID, nil); err != nil {
				return err
			}
		}
		if pl.excedeu {
			return apperr.InvalidMsg(fmt.Sprintf("O filtro retornou mais de %d produtos. Restrinja o filtro (grupo, fornecedor, marca) e reajuste em partes.", maxItensReajuste))
		}
		if pl.afetados == 0 {
			return apperr.InvalidMsg("Nenhum produto é alterado por esta regra.")
		}
		if in.EsperadoAfetados != nil && *in.EsperadoAfetados != pl.afetados {
			return apperr.ConflictCode(CodigoReajusteMudou, fmt.Sprintf("A lista foi alterada desde a prévia (%d produtos antes, %d agora). Veja a prévia novamente.", *in.EsperadoAfetados, pl.afetados))
		}
		if pl.grande {
			if err := perms.RequireHumano(ctx, permEditarReajuste, "Reajuste grande (muitos produtos ou percentual alto) só é aplicado por um usuário, pela tela."); err != nil {
				return err
			}
			if !in.ConfirmarGrande {
				return apperr.ConflictCode(CodigoReajusteGrande, pl.motivo+" Confirme o reajuste para aplicar.")
			}
		}
		pr := authctx.Atual(ctx)
		// o histórico guarda o filtro como veio e, quando foi por compra, de que loja era o número
		filtroJSON, _ := json.Marshal(struct {
			FiltroReajuste
			CompraLojaID *uuid.UUID `json:"compra_loja_id,omitempty"`
		}{in.Filtro, pl.compraLoja})
		regraJSON, _ := json.Marshal(in.Regra)
		id := uuid.Must(uuid.NewV7())
		canal := pr.Canal
		if canal == "" {
			canal = "api"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO reajustes_preco (id, descricao, filtro, regra, tabela_id, aplicado_por, aplicado_por_nome, canal)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, strings.TrimSpace(in.Descricao), filtroJSON, regraJSON, pl.tabelaID, pr.AtorID(), pr.Nome, canal); err != nil {
			return err
		}
		res.ID = id
		for _, l := range pl.linhas {
			if !l.muda() {
				continue
			}
			var depois *decimal.Decimal
			if l.preco != nil {
				depois = &l.preco.depois
			}
			var custoDepois *decimal.Decimal
			if l.custo != nil {
				custoDepois = &l.custo.depois
			}
			err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
				saida, err := s.reajustarItem(ctx, sp, l.c.ID, l.c.Versao, pl.tabelaID, depois, custoDepois, pl.precisao)
				if err == nil {
					err = gravarLinhasReajuste(ctx, sp, id, l, saida.AtualizadoEm)
				}
				return err
			})
			if db.FalhaDoSavepoint(err) {
				return err
			}
			if err != nil {
				motivo, doItem := motivoDePulo(err)
				if !doItem {
					return err
				}
				res.Pulados = append(res.Pulados, pular(l.c, motivo))
				continue
			}
			res.Aplicados++
		}
		if res.Aplicados == 0 {
			// nada gravado: desfaz a transação inteira, para não ficar um reajuste vazio no histórico
			motivos := []string{}
			for _, x := range res.Pulados {
				if len(motivos) < 3 {
					motivos = append(motivos, x.Nome+": "+x.Motivo)
				}
			}
			return apperr.Conflict("Nenhum produto foi reajustado. " + strings.Join(motivos, " "))
		}
		for _, l := range pl.linhas { // o que a regra deixou como estava também entra na lista
			if !l.muda() {
				res.Pulados = append(res.Pulados, pular(l.c, l.motivo))
			}
		}
		guardados := res.Pulados
		if len(guardados) > maxPuladosGuardados {
			//texto:ok fatia de itens pulados, não texto
			guardados = guardados[:maxPuladosGuardados]
		}
		resumo, _ := json.Marshal(map[string]any{"aplicados": res.Aplicados, "pulados_total": len(res.Pulados), "pulados": guardados})
		if _, err := tx.Exec(ctx, `UPDATE reajustes_preco SET resumo = $2 WHERE id = $1`, id, resumo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "reajuste_preco", id, "aplicado", map[string]any{"descricao": strings.TrimSpace(in.Descricao), "aplicados": res.Aplicados, "pulados": len(res.Pulados)})
	})
	return res, err
}

func gravarLinhasReajuste(ctx context.Context, tx pgx.Tx, reajuste uuid.UUID, l linhaPlano, versao time.Time) error {
	ins := func(campo string, v *valorMuda) error {
		if v == nil {
			return nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO reajustes_preco_itens (id, reajuste_id, item_id, campo, valor_antes, valor_depois, versao_depois)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, uuid.Must(uuid.NewV7()), reajuste, l.c.ID, campo, v.antes, v.depois, versao)
		return err
	}
	if err := ins("preco", l.preco); err != nil {
		return err
	}
	return ins("custo", l.custo)
}

// ---------- Histórico e desfazer ----------

type ReajusteResumo struct {
	ID          uuid.UUID     `json:"id"`
	Descricao   string        `json:"descricao"`
	Regra       RegraReajuste `json:"regra"`
	TabelaNome  string        `json:"tabela_nome,omitempty" required:"false"`
	AplicadoPor string        `json:"aplicado_por"`
	AplicadoEm  time.Time     `json:"aplicado_em"`
	Aplicados   int           `json:"aplicados"`
	Pulados     int           `json:"pulados"`
	DesfeitoEm  *time.Time    `json:"desfeito_em"`
	DesfeitoPor string        `json:"desfeito_por,omitempty" required:"false"`
}

type ReajusteItem struct {
	ItemID      uuid.UUID `json:"item_id"`
	Codigo      string    `json:"codigo"`
	Nome        string    `json:"nome"`
	Campo       string    `json:"campo" enum:"preco,custo"`
	ValorAntes  string    `json:"valor_antes"`
	ValorDepois string    `json:"valor_depois"`
}

type ReajusteDetalhe struct {
	ReajusteResumo
	PuladosLista   []PuladoReajuste   `json:"pulados_lista"`
	Itens          []ReajusteItem     `json:"itens"`
	PodeDesfazer   bool               `json:"pode_desfazer"`
	DesfeitoResumo *ResultadoDesfazer `json:"desfeito_resumo,omitempty" required:"false"`
}

type ResultadoDesfazer struct {
	Restaurados int              `json:"restaurados" doc:"Produtos que voltaram aos valores de antes"`
	Pulados     []PuladoReajuste `json:"pulados" doc:"Produtos que não voltaram, com o motivo (ex.: editado depois do reajuste)"`
}

func lerResumoReajuste(raw []byte) (aplicados, pulados int, lista []PuladoReajuste, err error) {
	var r struct {
		Aplicados    int              `json:"aplicados"`
		PuladosTotal int              `json:"pulados_total"`
		Pulados      []PuladoReajuste `json:"pulados"`
	}
	if err := db.DecodificarJSON(raw, &r, "reajuste.resumo"); err != nil {
		return 0, 0, nil, err
	}
	return r.Aplicados, r.PuladosTotal, r.Pulados, nil
}

func (s *Service) ListarReajustes(ctx context.Context, pagina, porPagina int) ([]ReajusteResumo, int, error) {
	if err := perms.Require(ctx, permEditarReajuste); err != nil {
		return nil, 0, err
	}
	jan := db.NovaJanela(pagina, porPagina, 25, 200)
	out := []ReajusteResumo{}
	total := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM reajustes_preco`).Scan(&total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(1)
		rows, err := tx.Query(ctx, `SELECT r.id, r.descricao, r.regra, coalesce(t.nome,''), r.aplicado_por_nome, r.aplicado_em, r.resumo, r.desfeito_em, coalesce(r.desfeito_por_nome,'')
			FROM reajustes_preco r LEFT JOIN tabelas_preco t ON t.id = r.tabela_id ORDER BY r.aplicado_em DESC, r.id DESC`+limite, argsJ...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReajusteResumo, error) {
			var x ReajusteResumo
			var regra, resumo []byte
			if err := r.Scan(&x.ID, &x.Descricao, &regra, &x.TabelaNome, &x.AplicadoPor, &x.AplicadoEm, &resumo, &x.DesfeitoEm, &x.DesfeitoPor); err != nil {
				return x, err
			}
			// histórico: um reajuste ilegível aparece sem regra e sem totais, em vez de esconder os outros
			db.DecodificarJSONOuVazio(ctx, regra, &x.Regra, "reajuste.regra")
			if aplicados, pulados, _, err := lerResumoReajuste(resumo); err != nil {
				slog.WarnContext(ctx, "resumo do reajuste ilegível; seguindo sem os totais", "reajuste", x.ID, "err", err)
			} else {
				x.Aplicados, x.Pulados = aplicados, pulados
			}
			return x, nil
		})
		return err
	})
	if !perms.PodeVerCustos(ctx) {
		for i := range out {
			out[i].Regra.Campos = slices.DeleteFunc(out[i].Regra.Campos, func(c string) bool { return c == "custo" })
		}
	}
	return out, total, err
}

func (s *Service) ObterReajuste(ctx context.Context, id uuid.UUID) (ReajusteDetalhe, error) {
	if err := perms.Require(ctx, permEditarReajuste); err != nil {
		return ReajusteDetalhe{}, err
	}
	d := ReajusteDetalhe{PuladosLista: []PuladoReajuste{}, Itens: []ReajusteItem{}}
	verCusto := perms.PodeVerCustos(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var regra, resumo, desf []byte
		err := tx.QueryRow(ctx, `SELECT r.id, r.descricao, r.regra, coalesce(t.nome,''), r.aplicado_por_nome, r.aplicado_em, r.resumo, r.desfeito_em, coalesce(r.desfeito_por_nome,''), r.desfeito_resumo
			FROM reajustes_preco r LEFT JOIN tabelas_preco t ON t.id = r.tabela_id WHERE r.id = $1`, id).
			Scan(&d.ID, &d.Descricao, &regra, &d.TabelaNome, &d.AplicadoPor, &d.AplicadoEm, &resumo, &d.DesfeitoEm, &d.DesfeitoPor, &desf)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Reajuste")
		}
		if err != nil {
			return err
		}
		if err := db.DecodificarJSON(regra, &d.Regra, "reajuste.regra"); err != nil {
			return err
		}
		if d.Aplicados, d.Pulados, d.PuladosLista, err = lerResumoReajuste(resumo); err != nil {
			return err
		}
		d.PodeDesfazer = d.DesfeitoEm == nil
		if len(desf) > 0 {
			var r ResultadoDesfazer
			if json.Unmarshal(desf, &r) == nil {
				d.DesfeitoResumo = &r
			}
		}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT x.item_id, i.codigo, i.nome, x.campo, x.valor_antes, x.valor_depois
			FROM reajustes_preco_itens x JOIN itens i ON i.id = x.item_id WHERE x.reajuste_id = $1 AND ($2 OR x.campo <> 'custo') ORDER BY i.nome, i.codigo, x.campo`, id, verCusto)
		if err != nil {
			return err
		}
		d.Itens, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReajusteItem, error) {
			var x ReajusteItem
			var a, b decimal.Decimal
			if err := r.Scan(&x.ItemID, &x.Codigo, &x.Nome, &x.Campo, &a, &b); err != nil {
				return x, err
			}
			x.ValorAntes, x.ValorDepois = precisao.UnitarioTexto(a), precisao.UnitarioTexto(b)
			return x, nil
		})
		return err
	})
	if !verCusto {
		d.Regra.Campos = slices.DeleteFunc(d.Regra.Campos, func(c string) bool { return c == "custo" })
		d.PuladosLista = slices.DeleteFunc(d.PuladosLista, motivoDeCusto)
		if d.DesfeitoResumo != nil {
			d.DesfeitoResumo.Pulados = slices.DeleteFunc(d.DesfeitoResumo.Pulados, motivoDeCusto)
		}
	}
	return d, err
}

type linhaDesfazer struct {
	campo         string
	antes, depois decimal.Decimal
	versao        time.Time
}

// DesfazerReajuste devolve os valores de antes, só dos produtos que ninguém editou depois do reajuste. Grava valor novo pela ficha
// (nada é apagado) e só vale uma vez.
func (s *Service) DesfazerReajuste(ctx context.Context, id uuid.UUID) (ResultadoDesfazer, error) {
	if err := perms.Require(ctx, permEditarReajuste); err != nil {
		return ResultadoDesfazer{}, err
	}
	res := ResultadoDesfazer{Pulados: []PuladoReajuste{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var tabela *uuid.UUID
		var desfeito *time.Time
		err := tx.QueryRow(ctx, `SELECT tabela_id, desfeito_em FROM reajustes_preco WHERE id = $1 FOR UPDATE`, id).Scan(&tabela, &desfeito)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Reajuste")
		}
		if err != nil {
			return err
		}
		if desfeito != nil {
			return apperr.Conflict("Este reajuste já foi desfeito.")
		}
		if tabela != nil {
			if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, *tabela, nil); err != nil {
				return err
			}
		}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT x.item_id, i.codigo, i.nome, x.campo, x.valor_antes, x.valor_depois, x.versao_depois
			FROM reajustes_preco_itens x JOIN itens i ON i.id = x.item_id WHERE x.reajuste_id = $1 ORDER BY i.nome, i.codigo, x.item_id`, id)
		if err != nil {
			return err
		}
		type linha struct {
			PuladoReajuste
			linhaDesfazer
		}
		todas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			return l, r.Scan(&l.ItemID, &l.Codigo, &l.Nome, &l.campo, &l.antes, &l.depois, &l.versao)
		})
		if err != nil {
			return err
		}
		if !perms.PodeVerCustos(ctx) {
			for _, l := range todas {
				if l.campo == "custo" {
					return apperr.Forbidden("Este reajuste alterou o custo: somente quem tem a permissão de ver custos pode desfazê-lo.")
				}
			}
		}
		porItem := map[uuid.UUID][]linha{}
		var ordem []uuid.UUID
		for _, l := range todas {
			if _, ok := porItem[l.ItemID]; !ok {
				ordem = append(ordem, l.ItemID)
			}
			porItem[l.ItemID] = append(porItem[l.ItemID], l)
		}
		for _, itemID := range ordem {
			ls := porItem[itemID]
			cand := candidatoReajuste{ID: itemID, Codigo: ls[0].Codigo, Nome: ls[0].Nome}
			var motivo string
			err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
				m, err := desfazerItem(ctx, s, sp, itemID, tabela, ls[0].versao, precisao, func() (preco, custo *valorMuda) {
					for _, l := range ls {
						v := &valorMuda{antes: l.depois, depois: l.antes}
						if l.campo == "preco" {
							preco = v
						} else {
							custo = v
						}
					}
					return
				})
				if err != nil {
					return err
				}
				if motivo = m; motivo != "" {
					return errItemPulado // o item não volta: desfaz o savepoint, sem ser erro
				}
				return nil
			})
			if db.FalhaDoSavepoint(err) {
				return err
			}
			if err == nil {
				res.Restaurados++
				continue
			}
			if !errors.Is(err, errItemPulado) {
				m, doItem := motivoDePulo(err)
				if !doItem {
					return err
				}
				motivo = m
			}
			res.Pulados = append(res.Pulados, pular(cand, motivo))
		}
		pr := authctx.Atual(ctx)
		resumo, _ := json.Marshal(res)
		if _, err := tx.Exec(ctx, `UPDATE reajustes_preco SET desfeito_em = now(), desfeito_por = $2, desfeito_por_nome = $3, desfeito_resumo = $4 WHERE id = $1`,
			id, pr.AtorID(), pr.Nome, resumo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "reajuste_preco", id, "desfeito", map[string]any{"restaurados": res.Restaurados, "pulados": len(res.Pulados)})
	})
	return res, err
}

// desfazerItem confere que o item continua como o reajuste o deixou (mesma versão e mesmos valores) e regrava os de antes.
// Devolve o motivo (não vazio) quando o item não volta.
func desfazerItem(ctx context.Context, s *Service, tx pgx.Tx, id uuid.UUID, tabela *uuid.UUID, versao time.Time, precisao num.Precisao,
	valores func() (preco, custo *valorMuda)) (string, error) {
	a, err := obter(ctx, tx, Produto, id, true)
	if err != nil {
		return "", err
	}
	if !a.AtualizadoEm.Equal(versao) {
		return "Foi editado após o reajuste: foi mantido.", nil
	}
	preco, custo := valores()
	var precoAtual decimal.Decimal
	if preco != nil {
		achou := false
		for _, p := range a.Precos {
			if tabela != nil && p.TabelaID == *tabela {
				f := apperr.Fields{}
				precoAtual, achou = num.Dec(f, "", p.Valor), true
			}
		}
		if !achou || !precoAtual.Equal(preco.antes) {
			return "O preço foi alterado após o reajuste: foi mantido.", nil
		}
	}
	if custo != nil && !num.Dec(apperr.Fields{}, "", a.Custo).Equal(custo.antes) {
		return "O custo foi alterado após o reajuste: foi mantido.", nil
	}
	var p, c *decimal.Decimal
	if preco != nil {
		p = &preco.depois
	}
	if custo != nil {
		c = &custo.depois
	}
	_, err = s.reajustarItem(ctx, tx, id, versao, tabela, p, c, precisao)
	return "", err
}
