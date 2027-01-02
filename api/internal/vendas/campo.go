package vendas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/lotesql"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/sincronia"
	"nitrous/api/internal/platform/texto"
)

// Vendas em campo (VC-01): o catálogo que o vendedor leva no celular e no tablet. É uma leitura em lote sobre os
// mesmos dados da linha do pedido (preço por tabela da loja, saldo, variações), com delta para o cache offline.

// permVisaoCompleta é a permissão de quem enxerga o catálogo inteiro no campo, com ou sem estoque. O grupo
// Administração («*») a tem; o Vendedor (só itens.produtos.ver) não: ele vê o que tem saldo ou é de grupo marcado.
const permVisaoCompleta = "itens.produtos.editar"

type FiltroCampo struct {
	Q            string `query:"q" doc:"Busca por nome, código ou código de barras: todas as palavras, em qualquer ordem"`
	LojaID       string `query:"loja_id" doc:"Padrão: loja atual (confere o acesso do usuário)"`
	GrupoID      string `query:"grupo_id" doc:"Apenas os itens deste grupo; «sem» retorna os itens sem grupo"`
	ComEstoque   bool   `query:"com_estoque" doc:"Apenas itens com saldo positivo na loja"`
	ComoVendedor bool   `query:"como_vendedor" doc:"Quem tem a visão completa vê o catálogo como o vendedor o veria"`
	ParaCliente  bool   `query:"para_cliente" doc:"Catálogo para exibir ao cliente na tela (VC-10): a regra de estoque do vendedor e nunca o custo, mesmo para quem tem relatorios.custos.ver"`
	IDs          string `query:"ids" maxLength:"20000" doc:"Apenas estes produtos (ids separados por vírgula), na mesma regra de visibilidade: usado para repetir um pedido ou adicionar itens da ficha do cliente"`
	Desde        string `query:"desde" doc:"Delta: apenas o que foi alterado depois deste instante (RFC 3339, o sincronizado_em da resposta anterior). Itens removidos do catálogo são retornados em removidos"`
	Sincronizar  bool   `query:"sincronizar" doc:"Modo sincronização (cache offline): ordem estável (atualizado_em, id), páginas por cursor (apos) até um corte fixo (ate); ignora page, sort e order. Sem grupos e sem total fora da primeira página. Nunca retorna custo, nem para quem tem relatorios.custos.ver: o cache do aparelho não armazena custo"`
	Apos         string `query:"apos" doc:"Sincronização: o proximo da página anterior (vazio na primeira)"`
	Ate          string `query:"ate" doc:"Sincronização: o ate da primeira página, repetido nas seguintes (vazio na primeira)"`
	Versao       int64  `query:"versao" doc:"Versão do catálogo que o cache conhece (a versao da resposta anterior). Se houve alteração, o servidor ignora desde, envia tudo e marca reiniciar. 0 = não conferir"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" default:"100" minimum:"1" maximum:"500"`
	Sort         string `query:"sort" enum:"nome,codigo,atualizado_em" default:"nome"`
	Order        string `query:"order" enum:"asc,desc" default:"asc"`
}

type CampoVariacao struct {
	VariacaoOpcao
	CodigoBarras string             `json:"codigo_barras,omitempty" required:"false" doc:"ROB-96: código de barras da própria variação (a busca do servidor também o localiza); o cache do aparelho o usa na busca sem conexão"`
	Precos       []PrecoTabelaVenda `json:"precos"`
	Embalagens   []CampoEmbalagem   `json:"embalagens" doc:"OE-10: embalagens de venda da variação, com o código de barras de cada uma"`
	Alternativas []CampoAlternativa `json:"alternativas,omitempty" required:"false" doc:"ALT-01b: alternativos da variação (apenas para quem pode ver alternativos)"`
	Validades    []CampoValidade    `json:"validades,omitempty" required:"false" doc:"ALT-01b: saldo por validade, apenas se o produto bloqueia vencido"`
}

// CampoEmbalagem é uma embalagem de venda (caixa, fardo) do produto no catálogo de campo: ler o código dela traz o produto com
// `fator` unidades. `preco` vazio = preço da unidade × fator.
type CampoEmbalagem struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Sigla        string    `json:"sigla"`
	Fator        string    `json:"fator"`
	CodigoBarras string    `json:"codigo_barras"`
	Preco        string    `json:"preco"`
}

// CampoAlternativa é um item que pode ser vendido no lugar (ALT-01b): o `item_id` de um produto ou de uma variação do catálogo.
type CampoAlternativa struct {
	ItemID     uuid.UUID `json:"item_id"`
	Observacao string    `json:"observacao,omitempty" required:"false"`
}

// CampoValidade é o saldo da loja que vence numa data, só de produto que bloqueia a venda de vencido: o aparelho compara com o dia de
// hoje, também sem sinal (ALT-01b).
type CampoValidade struct {
	Validade string `json:"validade" doc:"AAAA-MM-DD"`
	Saldo    string `json:"saldo"`
}

type CampoItem struct {
	ID              uuid.UUID          `json:"id"`
	Tipo            string             `json:"tipo"`
	Codigo          string             `json:"codigo"`
	CodigoBarras    string             `json:"codigo_barras"`
	Nome            string             `json:"nome"`
	GrupoID         *uuid.UUID         `json:"grupo_id"`
	GrupoNome       string             `json:"grupo_nome"`
	Unidade         string             `json:"unidade"`
	FotoID          *uuid.UUID         `json:"foto_id" doc:"Foto principal (anexo)"`
	FotoURL         string             `json:"foto_url,omitempty" required:"false" doc:"Caminho para baixar a foto principal"`
	PossuiVariacoes bool               `json:"possui_variacoes"`
	Composicao      bool               `json:"composicao"`
	Variacoes       []CampoVariacao    `json:"variacoes"`
	Precos          []PrecoTabelaVenda `json:"precos" doc:"Preço em cada tabela da loja"`
	Embalagens      []CampoEmbalagem   `json:"embalagens" doc:"OE-10: embalagens de venda do produto (caixa, fardo), cada uma com o próprio código de barras"`
	Estoque         string             `json:"estoque" doc:"Saldo na loja (nas variações, a soma delas)"`
	BuscaExtra      string             `json:"busca_extra,omitempty" required:"false" doc:"NCM e marca do item, apenas para a busca do aparelho sem conexão localizar o que o servidor localiza (o texto não é exibido na tela)"`
	SemSaldoOK      bool               `json:"sem_saldo_ok,omitempty" required:"false" doc:"O vendedor vê o item mesmo sem saldo: serviço, item que não movimenta estoque ou grupo liberado «sem estoque». O aparelho usa para ocultar, em «para o cliente», apenas o que o servidor ocultaria"`
	Custo           string             `json:"custo,omitempty" required:"false" doc:"Apenas para quem tem relatorios.custos.ver" sensivel:"custo"`
	Alternativas    []CampoAlternativa `json:"alternativas,omitempty" required:"false" doc:"ALT-01b: itens que podem ser vendidos no lugar (apenas para quem pode ver alternativos); o saldo e o preço de cada um são os do próprio catálogo"`
	Validades       []CampoValidade    `json:"validades,omitempty" required:"false" doc:"ALT-01b: saldo da loja por data de validade, apenas se o produto bloqueia vencido"`
	AtualizadoEm    time.Time          `json:"atualizado_em" doc:"Última alteração do item, de preço, de saldo na loja ou de variação"`
}

type CampoGrupo struct {
	ID         *uuid.UUID `json:"id"`
	Nome       string     `json:"nome"`
	Quantidade int        `json:"quantidade"`
}

type CatalogoCampo struct {
	Items          []CampoItem  `json:"items"`
	Total          int          `json:"total"`
	Page           int          `json:"page"`
	PerPage        int          `json:"per_page"`
	LojaID         uuid.UUID    `json:"loja_id"`
	VisaoCompleta  bool         `json:"visao_completa" doc:"Verdadeiro quando o usuário vê também o que está sem estoque e fora dos grupos liberados"`
	FiltrarEstoque bool         `json:"filtrar_estoque" doc:"Chave da empresa (padrão: ativada): desativada, todos veem tudo, com saldo ou sem, inclusive em «para o cliente». O aparelho sem conexão aplica a mesma regra; alterar a chave incrementa a versão do catálogo"`
	Grupos         []CampoGrupo `json:"grupos" doc:"Itens visíveis por grupo (com a busca e o filtro de estoque, sem o filtro de grupo)"`
	Removidos      []uuid.UUID  `json:"removidos" doc:"Apenas no delta (e, na sincronização, apenas na primeira página): itens alterados que não são mais exibidos a este usuário (excluídos, inativos, sem estoque fora de grupo liberado). Aplica-se apenas a visibilidade-base: busca, grupo e com_estoque não filtram removidos (o cache aplica os filtros localmente)"`
	SincronizadoEm time.Time    `json:"sincronizado_em" doc:"Use como desde na próxima sincronização. É o menor entre agora e o início da transação aberta mais antiga do banco, menos 10 s: uma alteração confirmada após a leitura ainda entra no próximo delta (um item pode ser retornado novamente)"`
	Versao         int64        `json:"versao" doc:"Versão do catálogo da empresa: é incrementada quando muda o que o delta não detecta (chave de estoque, tabelas de preço e suas lojas). Armazene e reenvie em versao"`
	Reiniciar      bool         `json:"reiniciar" doc:"A versao mudou: esta resposta contém o catálogo completo; o cache deve substituir tudo, não aplicar delta"`
	Ate            string       `json:"ate" doc:"Sincronização: o corte desta execução; envie o mesmo em ate nas páginas seguintes"`
	Proximo        string       `json:"proximo" doc:"Sincronização: cursor da próxima página (em apos); vazio na última (e fora do modo sincronização)"`
}

// estoqueCampoSQL soma o saldo do item (e de suas variações) na loja do parâmetro $2.
const estoqueCampoSQL = `(SELECT app_casas(coalesce(sum(l.atual), 0), 3) FROM item_lojas l JOIN itens c ON c.id = l.item_id
	WHERE l.loja_id = $2 AND c.deleted_at IS NULL AND (c.id = i.id OR (c.pai_id = i.id AND c.ativo)))`

// semSaldoOKSQL é a única definição de «o vendedor vê o item mesmo sem saldo»: serviço, item que não movimenta estoque (não tem saldo) e
// item de grupo liberado «sem estoque». A visibilidade do vendedor (`vis`) e o campo `sem_saldo_ok` do item saem dela.
const semSaldoOKSQL = `(i.tipo = 'servico' OR NOT i.movimenta_estoque OR coalesce(g.campo_sem_estoque, false))`

// vendavelCampoSQL é o saldo que pode ser vendido em $5 (hoje): o de `estoqueCampoSQL` menos o que está em lote vencido de produto que
// bloqueia vencido (CAMPO-01). Decide o que o vendedor restrito vê e o filtro «Com estoque»; o aparelho faz a mesma conta (`saldoVendavel`).
var vendavelCampoSQL = `(SELECT coalesce(sum(l.atual - ` + movimento.VencidoBloqueadoSQL("c.id", "$2", "$5") + `), 0) FROM item_lojas l JOIN itens c ON c.id = l.item_id
	WHERE l.loja_id = $2 AND c.deleted_at IS NULL AND (c.id = i.id OR (c.pai_id = i.id AND c.ativo)))`

// vinculosDoProduto são os alternativos ativos (`a`) do produto `i` e das variações dele (`c`). Parte do produto e busca os vínculos de
// cada um por índice (LATERAL): com a tabela de vínculos inteira correlacionada por fora, o catálogo do vendedor restrito levava
// 20 s com 10 mil produtos (CAMPO-03).
var vinculosDoProduto = `itens c CROSS JOIN LATERAL (` + itens.VinculosDeSQL("c.id") + `) v JOIN itens a ON a.id = v.outro AND a.deleted_at IS NULL AND a.ativo
	WHERE c.deleted_at IS NULL AND (c.id = i.id OR (c.pai_id = i.id AND c.ativo))`

// temAlternativaSQL: algum alternativo tem saldo vendável na loja. O produto sem saldo continua na lista do vendedor restrito, para ele
// ver o chip «Alternativas com saldo»; o saldo desse produto vai zerado.
var temAlternativaSQL = `EXISTS (SELECT 1 FROM ` + vinculosDoProduto + `
	AND ` + movimento.SaldoLojaSQL("a.id", "$2") + ` - ` + movimento.VencidoBloqueadoSQL("a.id", "$2", "$5") + ` > 0)`

type campoConsulta struct {
	cte  string
	args []any
	// where do que o usuário pode ver e que passou na busca; sem o filtro de grupo nem o delta
	visiveis string
}

// campoCTE monta a consulta-base (um registro por produto, sem variações) com a regra de visibilidade e a busca.
// $1 = texto da busca, $2 = loja, $3 = desde, $4 = ate (corte da sincronização), $5 = hoje. `alternativas`: o vendedor restrito vê também
// o produto sem saldo que tem alternativo com saldo. O instante da última mudança do item (`ts`) é o maior
// entre `itens.catalogo_atualizado_em` (o item, as variações, o grupo e a unidade, mantido por triggers da 0092) e o `updated_at` do
// saldo na loja e dos preços do item e das variações. Saldo e preço NÃO atualizam `itens` (migration 0093): uma venda em duas lojas
// não disputa a linha do produto.
func campoCTE(texto string, loja uuid.UUID, desde, ate *time.Time, restrito, alternativas bool) campoConsulta {
	args := []any{texto, loja, desde, ate, br.Hoje()}
	achou := "true"
	if t := strings.TrimSpace(texto); t != "" {
		var ci, cv string
		ci, args = itens.FiltroBusca("i", t, itens.BuscaTodas, args)
		cv, args = itens.FiltroBusca("v", t, itens.BuscaTodas, args)
		achou = "(" + ci + " OR EXISTS (SELECT 1 FROM itens v WHERE v.pai_id = i.id AND v.deleted_at IS NULL AND " + cv + "))"
	}
	// serviço e item que não movimenta estoque não têm saldo: nunca ficam de fora por falta dele
	// «disponivel» falso só para o vendedor restrito: o produto entra pelo alternativo e não mostra saldo
	vis, disponivel := "true", "true"
	// o saldo dos alternativos muda o que este vendedor vê: entra no instante do item, para o delta trazer ou tirar o produto
	altTS, altMudou := "", ""
	if restrito {
		disponivel = "(" + semSaldoOKSQL + " OR " + vendavelCampoSQL + " > 0)"
		vis = disponivel
		if alternativas {
			vis = "(" + disponivel + " OR " + temAlternativaSQL + ")"
			altTS = `,
					(SELECT max((SELECT l.updated_at FROM item_lojas l WHERE l.item_id = a.id AND l.loja_id = $2)) FROM ` + vinculosDoProduto + `)`
			altMudou = `
				UNION SELECT coalesce(c.pai_id, c.id) FROM item_lojas l JOIN (` + itens.VinculosSQL() + `) v ON v.outro = l.item_id JOIN itens c ON c.id = v.de
					WHERE l.loja_id = $2 AND l.updated_at > $3`
		}
	}
	// no delta, os candidatos são um conjunto só, calculado uma vez e procurado pela chave (CAMPO-05); com `ts > $3` por cima
	mudou := "true"
	if desde != nil {
		mudou = `i.id = ANY(ARRAY(SELECT id FROM itens WHERE pai_id IS NULL AND catalogo_atualizado_em > $3
				UNION SELECT coalesce(c.pai_id, c.id) FROM item_lojas l JOIN itens c ON c.id = l.item_id WHERE l.loja_id = $2 AND l.updated_at > $3
				UNION SELECT coalesce(c.pai_id, c.id) FROM item_precos p JOIN itens c ON c.id = p.item_id WHERE p.updated_at > $3` + altMudou + `))`
	}
	cte := `WITH b AS (SELECT * FROM (
			SELECT i.id, i.tipo, i.codigo, coalesce(i.codigo_barras, '') AS codigo_barras, i.nome, i.grupo_id, coalesce(g.nome, '') AS grupo_nome,
				coalesce(u.sigla, '') AS unidade, i.foto_key, i.possui_variacoes, i.possui_composicao,
				` + movimento.CustoLojaSQL("$2") + ` AS custo, ` + estoqueCampoSQL + ` AS estq, ` + semSaldoOKSQL + ` AS sem_saldo_ok,
				concat_ws(' ', nullif(i.ncm, ''), nullif(i.campos_extras->>'marca', '')) AS busca_extra,
				greatest(i.catalogo_atualizado_em,
					(SELECT max(l.updated_at) FROM item_lojas l JOIN itens c ON c.id = l.item_id WHERE l.loja_id = $2 AND (c.id = i.id OR c.pai_id = i.id)),
					(SELECT max(p.updated_at) FROM item_precos p JOIN itens c ON c.id = p.item_id WHERE c.id = i.id OR c.pai_id = i.id)` + altTS + `) AS ts,
				(i.deleted_at IS NULL AND i.ativo AND ` + vis + `) AS visivel,
				` + vendavelCampoSQL + ` AS vendavel, ` + disponivel + ` AS disponivel, ` + achou + ` AS achou, $1::text AS texto, $3::timestamptz AS desde
			FROM itens i LEFT JOIN grupos_produtos g ON g.id = i.grupo_id LEFT JOIN unidades u ON u.id = i.unidade_id
			WHERE i.pai_id IS NULL AND ` + mudou + `
		) x WHERE ($3::timestamptz IS NULL OR ts > $3) AND ($4::timestamptz IS NULL OR ts <= $4)) `
	return campoConsulta{cte: cte, args: args, visiveis: "visivel AND achou"}
}

// ObterCatalogoCampo devolve o catálogo para vender em campo. O custo só vai para quem tem relatorios.custos.ver.
func (s *Service) ObterCatalogoCampo(ctx context.Context, f FiltroCampo) (CatalogoCampo, error) {
	if err := perms.Require(ctx, "vendas.orcamentos.ver|vendas.vendas.ver"); err != nil {
		return CatalogoCampo{}, err
	}
	var desde *time.Time
	campos := apperr.Fields{}
	if f.Desde != "" {
		t, err := time.Parse(time.RFC3339, f.Desde)
		if err != nil {
			return CatalogoCampo{}, apperr.Invalid(map[string]string{"desde": "Use data e hora no formato AAAA-MM-DDTHH:MM:SSZ."})
		}
		desde = &t
	}
	cur := sincronia.LerCursor(f.Sincronizar, f.Ate, f.Apos, campos)
	so := db.IDsFiltro(campos, "ids", f.IDs)
	if err := campos.Err(); err != nil {
		return CatalogoCampo{}, err
	}
	jan := db.NovaJanela(f.Page, f.PerPage, 100, 500)
	page, per := jan.Page, jan.Per
	out := CatalogoCampo{Items: []CampoItem{}, Grupos: []CampoGrupo{}, Removidos: []uuid.UUID{}, Page: page, PerPage: per}
	completa := perms.Has(ctx, permVisaoCompleta) && !f.ComoVendedor && !f.ParaCliente
	out.VisaoCompleta = completa
	// o cache do aparelho nunca guarda custo (vendas-campo.md §9): na sincronização o servidor não manda, nem a quem tem a permissão
	verCustos := perms.PodeVerCustos(ctx) && !f.ParaCliente && !f.Sincronizar
	primeira := cur.Primeira

	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, f.LojaID)
		if err != nil {
			return err
		}
		// quem acessa todas as lojas pode mandar qualquer id: a loja precisa ser desta empresa
		fl := apperr.Fields{}
		if err := confere(ctx, tx, fl, "loja_id", "lojas", loja); err != nil {
			return err
		}
		if err := fl.Err(); err != nil {
			return err
		}
		out.LojaID = loja
		// o interruptor geral desliga a regra na empresa (padrão: ligada); lido sempre, o aparelho precisa dele mesmo com a visão completa.
		// Uma só leitura da configuração (com a versão do catálogo); sem linha: ligado e versão 1
		out.FiltrarEstoque, out.Versao = true, 1
		if err := tx.QueryRow(ctx, `SELECT filtrar_estoque, versao_catalogo FROM campo_config`).Scan(&out.FiltrarEstoque, &out.Versao); err != nil && err != pgx.ErrNoRows {
			return err
		}
		restrito := !completa && out.FiltrarEstoque
		// REGRAS-78: promoção que começou ou venceu também muda a versão, sem ninguém ter gravado nada
		fronteiras, err := itens.FronteirasDeRegrasTx(ctx, tx, br.Hoje())
		if err != nil {
			return err
		}
		out.Versao += fronteiras * 1_000_000_000
		// o cache está numa versão antiga: mudou algo que o delta não enxerga; manda tudo e pede para substituir
		if desde != nil && f.Versao != 0 && f.Versao != out.Versao {
			desde, out.Reiniciar = nil, true
		}
		// o cursor não passa do início da transação aberta mais antiga do banco (platform/sincronia): quem confirma depois desta
		// leitura ainda cai no próximo delta
		if out.SincronizadoEm, err = sincronia.InstanteSeguro(ctx, s.db, tx); err != nil {
			return err
		}
		if f.Sincronizar {
			if out.Ate, err = cur.FixarCorte(ctx, tx); err != nil {
				return err
			}
		}
		// para o cliente não entra o que só está na lista por causa do alternativo
		q := campoCTE(f.Q, loja, desde, cur.Ate, restrito, !f.ParaCliente && itens.PodeLerAlternativos(ctx))

		itensWhere := q.visiveis
		gruposWhere := q.visiveis
		ps := (&db.Condicoes{}).ComArgs(q.args...)
		if len(so) > 0 {
			pIDs := ps.Param(so)
			itensWhere += " AND id = ANY(" + pIDs + ")"
		}
		if f.ComEstoque {
			itensWhere += " AND vendavel > 0"
			gruposWhere += " AND vendavel > 0"
		}
		campos := apperr.Fields{}
		id, temGrupo := db.IDFiltro(campos, "grupo_id", f.GrupoID, "sem") // «sem» = itens sem grupo, tratado abaixo
		if err := campos.Err(); err != nil {
			return err
		}
		if f.GrupoID == "sem" {
			itensWhere += " AND grupo_id IS NULL"
		} else if temGrupo {
			f := apperr.Fields{}
			if err := confere(ctx, tx, f, "grupo_id", "grupos_produtos", id); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
			itensWhere += " AND grupo_id = " + ps.Param(id)
		}

		// o total e os grupos só na primeira página (a sincronização nem precisa de grupos)
		if !f.Sincronizar || primeira {
			// x:ok sql: itensWhere é montado com fragmentos literais e $n; cte é constante da consulta
			if err := tx.QueryRow(ctx, q.cte+`SELECT count(*) FROM b WHERE `+itensWhere, ps.Args...).Scan(&out.Total); err != nil {
				return err
			}
		}
		if !f.Sincronizar && page == 1 {
			rows, err := tx.Query(ctx, q.cte+`SELECT grupo_id, grupo_nome, count(*) FROM b WHERE `+gruposWhere+` GROUP BY grupo_id, grupo_nome ORDER BY grupo_nome = '', grupo_nome`, q.args...)
			if err != nil {
				return err
			}
			out.Grupos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CampoGrupo, error) {
				var g CampoGrupo
				err := r.Scan(&g.ID, &g.Nome, &g.Quantidade)
				if g.Nome == "" {
					g.Nome = "Sem grupo"
				}
				return g, err
			})
			if err != nil {
				return err
			}
		}

		var ordem, limite string
		if f.Sincronizar {
			// ordem estável: (atualizado_em, id) até o corte `ate`; o cursor é a última linha entregue
			if !primeira {
				pTs, pID := ps.Param(cur.AposTs), ps.Param(cur.AposID)
				itensWhere += fmt.Sprintf(" AND (ts, id) > (%s::timestamptz, %s::uuid)", pTs, pID)
			}
			ordem = "ORDER BY ts, id"
			limite = fmt.Sprintf("LIMIT %d", per+1)
		} else {
			col := map[string]string{"nome": "nome", "codigo": "codigo", "atualizado_em": "ts"}[f.Sort]
			if col == "" {
				col = "nome"
			}
			dir := db.DirecaoDe(f.Order)
			ordem = fmt.Sprintf("ORDER BY %s %s, id", col, dir)
			limite = strings.TrimSpace(jan.SQL())
		}
		// x:ok sql: ordem é literal ou col/dir de lista fechada local; limite por inteiros; itensWhere com $n
		rows, err := tx.Query(ctx, q.cte+`SELECT id, tipo, codigo, codigo_barras, nome, grupo_id, grupo_nome, unidade, foto_key, possui_variacoes, possui_composicao, custo, CASE WHEN disponivel THEN estq ELSE app_casas(0, 3) END::text, sem_saldo_ok, busca_extra, ts, disponivel
			FROM b WHERE `+itensWhere+" "+ordem+" "+limite, ps.Args...)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		semSaldo := map[uuid.UUID]bool{}
		for rows.Next() {
			var it CampoItem
			var foto *string
			var custo decimal.Decimal
			var disponivel bool
			if err := rows.Scan(&it.ID, &it.Tipo, &it.Codigo, &it.CodigoBarras, &it.Nome, &it.GrupoID, &it.GrupoNome, &it.Unidade, &foto, &it.PossuiVariacoes, &it.Composicao, &custo, &it.Estoque, &it.SemSaldoOK, &it.BuscaExtra, &it.AtualizadoEm, &disponivel); err != nil {
				rows.Close()
				return err
			}
			if foto != nil {
				if fid, err := uuid.Parse(*foto); err == nil {
					it.FotoID, it.FotoURL = &fid, "/v1/anexos/"+fid.String()
				}
			}
			if verCustos {
				it.Custo = dinheiro(custo)
			}
			it.Variacoes, it.Precos, it.Embalagens = []CampoVariacao{}, []PrecoTabelaVenda{}, []CampoEmbalagem{}
			semSaldo[it.ID] = !disponivel
			out.Items = append(out.Items, it)
			ids = append(ids, it.ID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if f.Sincronizar && len(out.Items) > per {
			out.Items, ids = out.Items[:per], ids[:per]
			ult := out.Items[per-1]
			out.Proximo = sincronia.Proximo(ult.AtualizadoEm, ult.ID)
		}
		if len(ids) > 0 {
			if err := s.completarCatalogo(ctx, tx, out.Items, ids, loja); err != nil {
				return err
			}
			for i := range out.Items {
				if semSaldo[out.Items[i].ID] {
					ocultarSaldo(&out.Items[i])
				}
			}
		}
		// removidos: só a visibilidade-base (excluído, inativo, sem saldo fora de grupo liberado) entre desde e o corte; busca, grupo e
		// com_estoque não valem aqui (o cache aplica esses filtros localmente). Na sincronização, só na primeira página.
		if desde != nil && (!f.Sincronizar || primeira) {
			rows, err := tx.Query(ctx, q.cte+`SELECT id FROM b WHERE NOT visivel ORDER BY id`, q.args...)
			if err != nil {
				return err
			}
			if out.Removidos, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
				return err
			}
			if out.Removidos == nil {
				out.Removidos = []uuid.UUID{}
			}
		}
		return nil
	})
	return out, err
}

// aplicarRegrasAosPrecos troca, no preço de cada tabela, o que uma regra de preço muda para 1 unidade e sem cliente (REGRAS-78),
// num lote só. A tabela marcada como padrão responde como a venda sem tabela escolhida; as demais, como quando escolhidas.
func aplicarRegrasAosPrecos(ctx context.Context, tx pgx.Tx, precos map[uuid.UUID][]PrecoTabelaVenda, loja uuid.UUID) error {
	tem, err := itens.TemRegrasPreco(ctx, tx)
	if err != nil || !tem {
		return err
	}
	var qs []itens.ConsultaPreco
	var alvos []*PrecoTabelaVenda
	for item, ps := range precos {
		for i := range ps {
			q := itens.ConsultaPreco{ItemID: item, Quantidade: decimal.NewFromInt(1)}
			if !ps[i].Padrao {
				q.TabelaID = &ps[i].TabelaID
			}
			qs, alvos = append(qs, q), append(alvos, &ps[i])
		}
	}
	rs, err := itens.ResolverPrecosTx(ctx, tx, itens.ContextoPreco{LojaID: &loja}, qs)
	if err != nil {
		return err
	}
	for i, r := range rs {
		if r.RegraID != nil {
			alvos[i].Valor = dinheiro(num.DecOuZero(r.Valor))
		}
	}
	return nil
}

// ocultarSaldo tira as quantidades do produto que o vendedor restrito só vê por causa do alternativo.
func ocultarSaldo(it *CampoItem) {
	it.Validades = nil
	for i := range it.Variacoes {
		it.Variacoes[i].Estoque, it.Variacoes[i].Validades = "0", nil
	}
}

// completarCatalogo acrescenta a cada item (em lote) as variações e os preços por tabela da loja.
func (s *Service) completarCatalogo(ctx context.Context, tx pgx.Tx, lista []CampoItem, ids []uuid.UUID, loja uuid.UUID) error {
	vars, err := variacoesDosPais(ctx, tx, ids, loja)
	if err != nil {
		return err
	}
	todos := append([]uuid.UUID{}, ids...)
	for _, vs := range vars {
		for _, v := range vs {
			todos = append(todos, v.ItemID)
		}
	}
	precos, err := precosDosItens(ctx, tx, todos, loja)
	if err != nil {
		return err
	}
	if err := aplicarRegrasAosPrecos(ctx, tx, precos, loja); err != nil {
		return err
	}
	embs, err := embalagensDosItens(ctx, tx, todos)
	if err != nil {
		return err
	}
	barras, err := barrasDosItens(ctx, tx, todos[len(ids):]) // só as variações: `todos` é os pais e depois elas
	if err != nil {
		return err
	}
	validades, err := validadesDosItens(ctx, tx, todos, loja)
	if err != nil {
		return err
	}
	alts := map[uuid.UUID][]itens.Vinculo{}
	if itens.PodeLerAlternativos(ctx) {
		if alts, err = itens.VinculosDe(ctx, tx, todos); err != nil {
			return err
		}
	}
	for i := range lista {
		it := &lista[i]
		it.Alternativas, it.Validades = campoAlternativas(alts[it.ID]), validades[it.ID]
		if ps := precos[it.ID]; ps != nil {
			it.Precos = ps
		}
		if es := embs[it.ID]; es != nil {
			it.Embalagens = es
		}
		for _, v := range vars[it.ID] {
			cv := CampoVariacao{VariacaoOpcao: v, CodigoBarras: barras[v.ItemID], Precos: precos[v.ItemID], Embalagens: embs[v.ItemID],
				Alternativas: campoAlternativas(alts[v.ItemID]), Validades: validades[v.ItemID]}
			if cv.Precos == nil {
				cv.Precos = []PrecoTabelaVenda{}
			}
			if cv.Embalagens == nil {
				cv.Embalagens = []CampoEmbalagem{}
			}
			it.Variacoes = append(it.Variacoes, cv)
		}
	}
	return nil
}

// ---------- Configuração da visibilidade do estoque ----------

type ConfigCampo struct {
	AtualizadoEm     *time.Time  `json:"atualizado_em,omitempty" readOnly:"true"`
	FiltrarEstoque   bool        `json:"filtrar_estoque" doc:"Ativado: o vendedor vê apenas produto com saldo na loja ou de grupo liberado. Desativado: vê tudo"`
	GruposSemEstoque []uuid.UUID `json:"grupos_sem_estoque" maxItems:"500" doc:"Grupos de produtos que aparecem no campo mesmo sem estoque"`
}

func (s *Service) ObterConfigCampo(ctx context.Context) (ConfigCampo, error) {
	if err := podeVerAux(ctx); err != nil {
		return ConfigCampo{}, err
	}
	var c ConfigCampo
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		c, err = lerConfigCampo(ctx, tx)
		return err
	})
	return c, err
}

// lerConfigCampo lê a configuração na transação dada, sem conferir permissão (quem chama já conferiu a sua).
func lerConfigCampo(ctx context.Context, tx pgx.Tx) (ConfigCampo, error) {
	var c ConfigCampo
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT filtrar_estoque FROM campo_config), true),
		coalesce((SELECT edicao_atualizado_em FROM campo_config), 'epoch'),
		ARRAY(SELECT id FROM grupos_produtos WHERE campo_sem_estoque ORDER BY nome)`).
		Scan(&c.FiltrarEstoque, &c.AtualizadoEm, &c.GruposSemEstoque)
	return c, err
}

// SalvarConfigCampo grava o interruptor e a lista de grupos liberados (substitui a lista inteira). Mudar o interruptor sobe a
// versão do catálogo (trigger da 0092): os caches fazem a sincronização completa. Mudar a marca de um grupo atualiza os itens dele.
// A resposta é lida na mesma transação: quem só tem vendas.auxiliares.editar não pode ver depois de gravar o que não pode ler.
func (s *Service) SalvarConfigCampo(ctx context.Context, c ConfigCampo, versao *time.Time) (ConfigCampo, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar"); err != nil {
		return ConfigCampo{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "grupos_sem_estoque", len(c.GruposSemEstoque), texto.MaxOpcoes, "A lista de grupos") {
		return ConfigCampo{}, f.Err()
	}
	var out ConfigCampo
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT filtrar_estoque, (SELECT array_agg(id ORDER BY id) FROM grupos_produtos WHERE campo_sem_estoque) AS grupos FROM campo_config`)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "campo_config", authctx.Atual(ctx).TenantID, "alterada", map[string]any{"filtrar_estoque": c.FiltrarEstoque, "grupos_sem_estoque": len(c.GruposSemEstoque)})
			}
		}()
		if err := edicao.TravarColecao(ctx, tx, "campo_config"); err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, versao, "Configuração", `SELECT coalesce((SELECT edicao_atualizado_em FROM campo_config), 'epoch')`); err != nil {
			return err
		}
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "grupos_sem_estoque", "grupos_produtos", c.GruposSemEstoque...); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO campo_config (tenant_id, filtrar_estoque, versao_catalogo, edicao_atualizado_em) VALUES (app_tenant(), $1, CASE WHEN $1 THEN 1 ELSE 2 END, clock_timestamp())
			ON CONFLICT (tenant_id) DO UPDATE SET filtrar_estoque = EXCLUDED.filtrar_estoque,
			edicao_atualizado_em = greatest(clock_timestamp(), campo_config.edicao_atualizado_em + interval '1 microsecond')`, c.FiltrarEstoque); err != nil {
			return err
		}
		// só toca no grupo que mudou: o trigger do grupo atualiza os itens dele para o delta
		if _, err := tx.Exec(ctx, `UPDATE grupos_produtos SET campo_sem_estoque = (id = ANY($1)) WHERE campo_sem_estoque IS DISTINCT FROM (id = ANY($1))`, c.GruposSemEstoque); err != nil {
			return err
		}
		out, err = lerConfigCampo(ctx, tx)
		return err
	})
	return out, err
}

// barrasDosItens lê, em uma consulta só, o código de barras de cada item da lista (as variações da página do catálogo); sem barras, fica fora do mapa.
func barrasDosItens(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, coalesce(codigo_barras, '') FROM itens WHERE id = ANY($1) AND coalesce(codigo_barras, '') <> ''`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var b string
		if err := rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}

// embalagensDosItens lê, em lote, as embalagens de venda (uso venda ou ambos) dos itens do catálogo.
func embalagensDosItens(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]CampoEmbalagem, error) {
	rows, err := tx.Query(ctx, `SELECT item_id, id, nome, sigla, fator::text, coalesce(codigo_barras, ''), coalesce(preco_venda::text, '')
		FROM item_embalagens WHERE item_id = ANY($1) AND uso IN ('venda', 'ambos') ORDER BY fator, nome`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]CampoEmbalagem{}
	for rows.Next() {
		var item uuid.UUID
		var e CampoEmbalagem
		if err := rows.Scan(&item, &e.ID, &e.Nome, &e.Sigla, &e.Fator, &e.CodigoBarras, &e.Preco); err != nil {
			return nil, err
		}
		e.Fator = num.SemZeros(e.Fator)
		out[item] = append(out[item], e)
	}
	return out, rows.Err()
}

func campoAlternativas(vs []itens.Vinculo) []CampoAlternativa {
	var out []CampoAlternativa
	for _, v := range vs {
		out = append(out, CampoAlternativa{ItemID: v.ItemID, Observacao: v.Observacao})
	}
	return out
}

// validadesDosItens lê, em uma consulta só, o saldo por validade na loja dos itens que bloqueiam a venda de vencido.
func validadesDosItens(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, loja uuid.UUID) (map[uuid.UUID][]CampoValidade, error) {
	rows, err := tx.Query(ctx, `SELECT item_id, validade::text, sum(saldo)::text FROM (`+lotesql.Bloqueavel+`) v
		WHERE item_id = ANY($1) AND loja_id = $2 GROUP BY item_id, validade ORDER BY item_id, validade`, ids, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]CampoValidade{}
	for rows.Next() {
		var item uuid.UUID
		var v CampoValidade
		if err := rows.Scan(&item, &v.Validade, &v.Saldo); err != nil {
			return nil, err
		}
		v.Saldo = num.SemZeros(v.Saldo)
		out[item] = append(out[item], v)
	}
	return out, rows.Err()
}
