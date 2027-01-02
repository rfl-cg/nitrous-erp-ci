package itens

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/reserva"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/tags"
	"nitrous/api/internal/platform/texto"
)

// CondGrupoEDescendentes: o produto (alias i) é do grupo informado ou de um grupo abaixo dele, em qualquer nível.
// O UNION (e não UNION ALL) encerra um eventual ciclo na árvore. Usada também pelos relatórios.
const CondGrupoEDescendentes = "i.grupo_id IN (WITH RECURSIVE d(id) AS (SELECT CAST(? AS uuid) UNION SELECT g.id FROM grupos_produtos g JOIN d ON g.pai_id=d.id) SELECT id FROM d)"

type Filtro struct {
	Q               string
	Page, PerPage   int
	Sort, Order     string
	Ativo           string
	GrupoID         string
	LojaID          string
	FornecedorID    string
	TagID           string // tag do produto (TAG-01); a variação conta pela tag do produto pai
	SituacaoEstoque string // abaixo_minimo, zerado, negativo, acima_maximo, com_estoque
	CampoExtraID    string
	CampoExtraValor string
	Localizacao     string // trecho da localização no estoque; só vale com a chave ligada (a função devolve vazio com ela desligada)
	CamposExtras    string // objeto JSON {id do campo extra: trecho}; todos precisam bater (Marca e Modelo juntos)
	ValorDe         string // serviços: faixa do valor de venda
	ValorAte        string
	IDs             []uuid.UUID
	ComVariacoes    bool // CEL-09A: traz as variações dos pais desta página numa consulta só
	// IncluirSubgrupos estende o filtro de grupo a todos os níveis abaixo dele; sem ele valem o grupo e os filhos diretos.
	IncluirSubgrupos bool
	// idsInvalidos: o que a API HTTP não conseguiu ler em «ids»; restringir recusa.
	idsInvalidos apperr.Fields
	// Lojas limita o estoque somado às lojas a que o usuário tem acesso (nil = todas). Preenchido por restringir.
	Lojas []uuid.UUID
	// defs é a definição de cada campo extra (tipo e opções). Preenchido por tiparExtras; sem ele o filtro é por texto.
	defs map[string]cadastros.CampoExtra
}

// tiparExtras lê as definições dos campos extras quando o filtro usa algum, para «sim», «1,5» ou «31/12/2026» acharem o valor guardado.
func (f *Filtro) tiparExtras(ctx context.Context, tx pgx.Tx, tipo Tipo) (err error) {
	if f.CampoExtraID == "" && f.CamposExtras == "" {
		return nil
	}
	f.defs, err = cadastros.DefsExtras(ctx, tx, string(tipo))
	return err
}

// camposDoFiltro lê o filtro de vários campos extras; o que não for o objeto JSON esperado (conferido em restringir) não filtra.
func camposDoFiltro(s string) map[string]string {
	var m map[string]string
	if strings.TrimSpace(s) == "" || json.Unmarshal([]byte(s), &m) != nil {
		return nil
	}
	for k, v := range m {
		if strings.TrimSpace(v) == "" {
			delete(m, k)
		}
	}
	return m
}

// comIDs põe no filtro a lista de ids em texto (separados por vírgula); o que não é id é recusado em restringir.
func (f Filtro) comIDs(s string) Filtro {
	f.idsInvalidos = apperr.Fields{}
	f.IDs = db.IDsFiltro(f.idsInvalidos, "ids", s)
	return f
}

// valorDoFiltro lê «1.234,56» ou «1234.56»; vazio ou ilegível não filtra (ilegível é recusado em restringir).
func valorDoFiltro(s string) (decimal.Decimal, bool) {
	f := apperr.Fields{}
	if strings.TrimSpace(s) == "" {
		return decimal.Zero, false
	}
	v := num.Dec(f, "valor", s)
	return v, len(f) == 0
}

// restringir confere o filtro de loja e limita o estoque das listas às lojas do usuário.
func (s *Service) restringir(ctx context.Context, tipo Tipo, f *Filtro) error {
	campos := apperr.Fields{}
	for campo, v := range map[string]string{"valor_de": f.ValorDe, "valor_ate": f.ValorAte} {
		if _, ok := valorDoFiltro(v); !ok && strings.TrimSpace(v) != "" {
			campos.Add(campo, "Informe um valor, como 10,50.")
		}
	}
	if strings.TrimSpace(f.CamposExtras) != "" && camposDoFiltro(f.CamposExtras) == nil {
		campos.Add("campos_extras", "Filtro de campos extras inválido.")
	}
	// Id ou escolha ilegível é recusado aqui; montar() só lê o que já passou (antes era descartado e a lista voltava inteira).
	maps.Copy(campos, f.idsInvalidos)
	loja, temLoja := db.IDFiltro(campos, "loja_id", f.LojaID, db.TodasAsLojas)
	db.IDFiltro(campos, "grupo_id", f.GrupoID, "sem")
	db.IDFiltro(campos, "fornecedor_id", f.FornecedorID)
	db.IDFiltro(campos, "tag_id", f.TagID)
	db.OpcaoFiltro(campos, "ativo", f.Ativo, "true", "false")
	db.OpcaoFiltro(campos, "situacao_estoque", f.SituacaoEstoque, "abaixo_minimo", "zerado", "negativo", "acima_maximo", "com_estoque", "sem_estoque", "minimo_alcancado", "maximo_alcancado")
	if err := campos.Err(); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
		}
		if err := f.tiparExtras(ctx, tx, tipo); err != nil {
			return err
		}
		pedidas := f.Lojas // o painel já traz um subconjunto: vale a interseção com as lojas do usuário
		var err error
		f.Lojas, _, err = perms.Restrito(ctx, tx)
		if err != nil || pedidas == nil {
			return err
		}
		if f.Lojas == nil {
			f.Lojas = pedidas
			return nil
		}
		dentro := []uuid.UUID{}
		for _, l := range pedidas {
			if slices.Contains(f.Lojas, l) {
				dentro = append(dentro, l)
			}
		}
		f.Lojas = dentro
		return nil
	})
}

type ResumoEstoque struct {
	Total        int `json:"total"`
	AbaixoMinimo int `json:"abaixo_minimo"`
	Zerado       int `json:"zerado"`
	Negativo     int `json:"negativo"`
	AcimaMaximo  int `json:"acima_maximo"`
	SemEstoque   int `json:"sem_estoque"`
	ComEstoque   int `json:"com_estoque"`
	MinimoAlc    int `json:"minimo_alcancado"`
	MaximoAlc    int `json:"maximo_alcancado"`
	Inativos     int `json:"inativos"`
	SemGrupo     int `json:"sem_grupo"`
}

// estoqueJoin soma o saldo do produto (ou das variações) nas lojas do filtro e o que está reservado (OE-32: sem reserva é zero).
var estoqueJoin = `
	LEFT JOIN LATERAL (SELECT coalesce(sum(il.atual),0) atual, coalesce(sum(il.minimo),0) minimo, coalesce(sum(il.maximo),0) maximo,
			coalesce(sum(` + reserva.SQLReservado("il.item_id", "il.loja_id") + `),0) reservado
		FROM item_lojas il JOIN itens x ON x.id = il.item_id
		WHERE ((x.id = i.id AND NOT i.possui_variacoes) OR x.pai_id = i.id) AND x.deleted_at IS NULL AND (%s::uuid IS NULL OR il.loja_id = %s::uuid)
			AND (%s::uuid[] IS NULL OR il.loja_id = ANY(%s))) e ON true`

func (s *Service) montar(tipo Tipo, f Filtro, comSituacao bool) (string, []any) {
	return s.montarBusca(tipo, f, comSituacao, false, nil)
}

// montarBusca é o montar com a rodada tolerante a erro de digitação (fuzzy) da busca por texto (BUSCA-01) e o som parecido
// (motor-63): outra é o som guardado do item; nil = só o texto.
func (s *Service) montarBusca(tipo Tipo, f Filtro, comSituacao, fuzzy bool, outra busca.Outra) (string, []any) {
	var loja *uuid.UUID
	//filtro:ok restringir já recusou o id ilegível
	if id, err := uuid.Parse(f.LojaID); err == nil {
		loja = &id
	}
	c := db.NovasCondicoes("i.tipo = $1", "i.deleted_at IS NULL", "i.pai_id IS NULL").ComArgs(string(tipo), loja, f.Lojas)
	if loja != nil {
		c.Raw("EXISTS (SELECT 1 FROM item_lojas l WHERE l.item_id = i.id AND l.loja_id = $2)")
	}
	for _, term := range busca.Termos(f.Q) {
		var ci, cv string
		ci, c.Args = busca.Palavra("i.busca", term, fuzzy, c.Args)
		cv, c.Args = busca.Palavra("v.busca", term, fuzzy, c.Args)
		som := ""
		if outra != nil {
			if som, c.Args = outra(term, c.Args); som != "" {
				som = " OR " + som
			}
		}
		c.AddArgs(fmt.Sprintf("(%s OR EXISTS (SELECT 1 FROM itens v WHERE v.pai_id = i.id AND v.deleted_at IS NULL AND %s) OR i.id IN (SELECT eb.item_id FROM item_embalagens eb WHERE lower(eb.codigo_barras) LIKE ?1 UNION ALL SELECT v.pai_id FROM item_embalagens eb JOIN itens v ON v.id = eb.item_id WHERE v.deleted_at IS NULL AND v.pai_id IS NOT NULL AND lower(eb.codigo_barras) LIKE ?1)%s)", ci, cv, som), busca.Contem(term))
	}
	if f.Ativo == "true" || f.Ativo == "false" {
		c.Add("i.ativo = ?", f.Ativo == "true")
	}
	//filtro:ok restringir já recusou o id ilegível
	if f.GrupoID == "sem" {
		c.Raw("i.grupo_id IS NULL")
	} else if id, err := uuid.Parse(f.GrupoID); err == nil && f.IncluirSubgrupos {
		c.Add(CondGrupoEDescendentes, id)
	} else if err == nil {
		c.Add("(i.grupo_id = ? OR i.grupo_id IN (SELECT id FROM grupos_produtos WHERE pai_id = ?))", id) // "?" vira o mesmo $n
	}
	//filtro:ok restringir já recusou o id ilegível
	if id, err := uuid.Parse(f.FornecedorID); err == nil {
		c.Add("EXISTS (SELECT 1 FROM item_fornecedores fo WHERE fo.item_id = i.id AND fo.fornecedor_id = ?)", id)
	}
	//filtro:ok restringir já recusou o id ilegível
	if id, err := uuid.Parse(f.TagID); err == nil {
		c.Add(tags.Item.Existe("i.id", "?"), id)
	}
	if f.CampoExtraID != "" && strings.TrimSpace(f.CampoExtraValor) != "" {
		cadastros.ContemExtra(c, "i.campos_extras", f.CampoExtraID, f.defs[f.CampoExtraID], f.CampoExtraValor)
	}
	campos := camposDoFiltro(f.CamposExtras)
	for _, id := range slices.Sorted(maps.Keys(campos)) {
		cadastros.ContemExtra(c, "i.campos_extras", id, f.defs[id], campos[id])
	}
	if tipo == Servico {
		if v, ok := valorDoFiltro(f.ValorDe); ok {
			c.Add("i.valor_venda >= ?", v)
		}
		if v, ok := valorDoFiltro(f.ValorAte); ok {
			c.Add("i.valor_venda <= ?", v)
		}
	}
	if loc := strings.TrimSpace(f.Localizacao); loc != "" {
		c.Add("app_localizacao_estoque(i.id) ILIKE ?", busca.Contem(loc))
	}
	if len(f.IDs) > 0 {
		c.Add("i.id = ANY(?)", f.IDs)
	}
	if comSituacao {
		switch f.SituacaoEstoque {
		case "abaixo_minimo":
			c.Raw("i.movimenta_estoque AND e.minimo > 0 AND e.atual < e.minimo")
		case "zerado":
			c.Raw("i.movimenta_estoque AND e.atual = 0")
		case "negativo":
			c.Raw("i.movimenta_estoque AND e.atual < 0")
		case "acima_maximo":
			c.Raw("i.movimenta_estoque AND e.maximo > 0 AND e.atual > e.maximo")
		case "com_estoque":
			c.Raw("e.atual > 0")
		case "sem_estoque": // "Somente com estoque menor ou igual a zero"
			c.Raw("i.movimenta_estoque AND e.atual <= 0")
		case "minimo_alcancado":
			c.Raw("i.movimenta_estoque AND e.minimo > 0 AND e.atual <= e.minimo")
		case "maximo_alcancado":
			c.Raw("i.movimenta_estoque AND e.maximo > 0 AND e.atual >= e.maximo")
		}
	}
	from := ` FROM itens i LEFT JOIN grupos_produtos g ON g.id = i.grupo_id LEFT JOIN unidades u ON u.id = i.unidade_id` +
		fmt.Sprintf(estoqueJoin, "$2", "$2", "$3", "$3") + ` WHERE ` + strings.Join(c.Onde, " AND ")
	return from, c.Args
}

// ListaSQL devolve o FROM (com o WHERE) e os argumentos ($1 tipo, $2 loja, $3 lojas do usuário, depois os filtros) que a lista
// de itens usa, com o saldo somado em `e` (atual, minimo, maximo). Os relatórios de estoque reaproveitam as mesmas condições.
// O Filtro.Lojas já vem conferido por quem chama.
func ListaSQL(tipo Tipo, f Filtro) (string, []any) {
	return (&Service{}).montar(tipo, f, true)
}

func (s *Service) Listar(ctx context.Context, tipo Tipo, f Filtro) ([]ItemResumo, int, error) {
	if err := perms.Require(ctx, tipo.perm("ver")); err != nil {
		return nil, 0, err
	}
	return s.listar(ctx, tipo, f)
}

func (s *Service) listar(ctx context.Context, tipo Tipo, f Filtro) ([]ItemResumo, int, error) {
	verCustos := perms.PodeVerCustos(ctx)
	if err := s.restringir(ctx, tipo, &f); err != nil {
		return nil, 0, err
	}
	from, args := s.montar(tipo, f, true)
	termos := busca.Termos(f.Q)
	order := map[string]string{"nome": "i.nome", "codigo": "i.codigo", "estoque": "e.atual", "criado_em": "i.created_at", "grupo": "g.nome",
		"subgrupo":    "CASE WHEN g.pai_id IS NULL THEN '' ELSE g.nome END, i.nome",
		"localizacao": "nullif(app_localizacao_estoque(i.id), '')", "valor": "(SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = i.id AND t.ativo ORDER BY t.padrao DESC LIMIT 1)"}[f.Sort]
	porRelevancia := order == "" && len(termos) > 0 // sem ordenação pedida e com texto: o mais parecido primeiro
	if order == "" {
		order = "i.nome"
	}
	dir := db.DirecaoDe(f.Order)
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 0)
	f.Page, f.PerPage = jan.Page, jan.Per
	var som busca.Outra // motor-63: a forma falada do nome, guardada (itens_som)
	if busca.TemSom(termos) {
		som = busca.SomDoItem("i.id")
	}
	var out []ItemResumo
	total := 0
	desempate := ""
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if len(termos) > 0 { // MOTOR-63A: só a busca paga o JIT; a lista sem texto não ganha com a instrução a mais
			if err := db.SemJIT(ctx, tx); err != nil {
				return err
			}
		}
		// x:ok sql: from vem de montar (fragmentos fixos e filtros em $n)
		if err := tx.QueryRow(ctx, busca.ContaDoTexto(from, som), args...).Scan(&total); err != nil {
			return err
		}
		// Poucos achados com o texto: soma os parecidos (erro de digitação). Quem soa parecido entra sempre, abaixo na relevância.
		if fuzzy := busca.Tolera(termos) && busca.Poucos(total); fuzzy || som != nil {
			from2, args2 := s.montarBusca(tipo, f, true, fuzzy, som)
			if err := tx.QueryRow(ctx, "SELECT count(*)"+from2, args2...).Scan(&total); err != nil {
				return err
			}
			from, args = from2, args2
		}
		if porRelevancia {
			var rank string
			ca := db.NovasCondicoes().ComArgs(args...)
			pq := ca.Param(strings.TrimSpace(f.Q))
			rank, args = busca.RankCom("i.busca", "(i.codigo = "+pq+" OR i.codigo_barras = "+pq+" OR EXISTS (SELECT 1 FROM item_embalagens eb WHERE eb.item_id = i.id AND eb.codigo_barras = "+pq+"))", termos, som, ca.Args)
			order, dir, desempate = rank, "ASC", "i.nome, "
		}
		// gestaoclick-63: na loja com preço próprio, o valor de venda e a ordenação por valor seguem o preço dela
		loja := authctx.Atual(ctx).LojaID
		if id, err := uuid.Parse(f.LojaID); err == nil { //filtro:ok já validado em condicoes (db.IDFiltro); vazio ou «todas» segue a loja da sessão
			loja = id
		}
		propria, err := TabelaPropriaTx(ctx, tx, loja)
		if err != nil {
			return err
		}
		valorVenda, args := PrecoNaLojaSQL(propria, "i.id", "i.valor_venda", args)
		if f.Sort == "valor" && !porRelevancia {
			order, args = PrecoNaLojaSQL(propria, "i.id", order, args)
		}
		q := `SELECT i.id, i.tipo, i.codigo, coalesce(i.codigo_barras,''), i.nome, i.grupo_id, coalesce(g.nome,''), coalesce(u.sigla,''), i.ativo, i.possui_variacoes,
				(i.custo + i.despesas_acessorias + i.outras_despesas), ` + valorVenda + `,
				coalesce((SELECT json_object_agg(p.tabela_id, p.valor) FROM item_precos p WHERE p.item_id = i.id), '{}'),
				e.atual, e.minimo, e.maximo, e.reservado,
				(SELECT a.id FROM anexos a WHERE a.entidade = i.tipo || ':foto' AND a.entidade_id = i.id ORDER BY a.ordem, a.created_at LIMIT 1),
				i.created_at, app_localizacao_estoque(i.id)` + from + fmt.Sprintf(" ORDER BY %s %s NULLS LAST, %si.codigo", order, dir, desempate) + jan.SQL()
		comReserva, err := reserva.EmpresaReserva(ctx, tx) // OE-32: reservado e disponível só aparecem se alguma loja reserva
		if err != nil {
			return err
		}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		// x:ok sql: q é literal de listagem com fragmentos fixos e filtros em $n
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ItemResumo, error) {
			var it ItemResumo
			var custo decimal.Decimal
			var vv *decimal.Decimal
			var precos []byte
			var atual, minimo, maximo, reservado decimal.Decimal
			err := r.Scan(&it.ID, &it.Tipo, &it.Codigo, &it.CodigoBarras, &it.Nome, &it.GrupoID, &it.GrupoNome, &it.UnidadeSigla, &it.Ativo, &it.PossuiVariacoes,
				&custo, &vv, &precos, &atual, &minimo, &maximo, &reservado, &it.FotoID, &it.CriadoEm, &it.Localizacao)
			if verCustos {
				it.CustoFinal = precisao.UnitarioTexto(custo)
			}
			if vv != nil {
				it.ValorVenda = precisao.UnitarioTexto(*vv)
			}
			if err == nil {
				it.Precos = precosDaLista(ctx, precos, precisao)
			}
			it.Estoque, it.Minimo, it.Maximo = qtd(atual), qtd(minimo), qtd(maximo)
			if comReserva {
				it.Reservado, it.Disponivel = qtd(reservado), qtd(atual.Sub(reservado))
			}
			return it, err
		})
		if err != nil {
			return err
		}
		// preço "principal" = tabela padrão; na loja com tabela própria, o dela quando o item tem preço ali (gestaoclick-63)
		padrao := tabelaPrecoPadrao(ctx, tx)
		if padrao != nil {
			for i := range out {
				v, ok := out[i].Precos[padrao.String()]
				if propria != nil {
					if daLoja, tem := out[i].Precos[propria.String()]; tem {
						v, ok = daLoja, true
					}
				}
				if ok && out[i].Tipo == Produto {
					out[i].ValorVenda = v
				}
			}
		}
		if f.ComVariacoes && tipo == Produto {
			var lojaFiltro *uuid.UUID
			if id, err := uuid.Parse(f.LojaID); err == nil { //filtro:ok já validado em condicoes (db.IDFiltro); vazio ou «todas» não filtra por loja
				lojaFiltro = &id
			}
			if err := preencherVariacoesResumo(ctx, tx, out, lojaFiltro, f.Lojas, propria, precisao); err != nil {
				return err
			}
		}
		return nil
	})
	if out == nil {
		out = []ItemResumo{}
	}
	return out, total, err
}

func precosDaLista(ctx context.Context, precos []byte, precisao num.Precisao) map[string]string {
	var raw map[string]decimal.Decimal
	db.DecodificarJSONOuVazio(ctx, precos, &raw, "itens.precos")
	out := map[string]string{}
	for k, v := range raw {
		out[k] = precisao.UnitarioTexto(v)
	}
	return out
}

// qtd formata quantidades sem zeros à direita (3.000 → 3; 2.500 → 2.5).
func qtd(d decimal.Decimal) string {
	return d.String()
}

func (s *Service) Resumo(ctx context.Context, tipo Tipo, lojaID string) (ResumoEstoque, error) {
	if err := perms.Require(ctx, tipo.perm("ver")); err != nil {
		return ResumoEstoque{}, err
	}
	fl := Filtro{LojaID: lojaID}
	if err := s.restringir(ctx, tipo, &fl); err != nil {
		return ResumoEstoque{}, err
	}
	from, args := s.montar(tipo, fl, false)
	var r ResumoEstoque
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.minimo > 0 AND e.atual < e.minimo),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.atual = 0),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.atual < 0),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.maximo > 0 AND e.atual > e.maximo),
			count(*) FILTER (WHERE NOT i.ativo),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.atual <= 0),
			count(*) FILTER (WHERE e.atual > 0),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.minimo > 0 AND e.atual <= e.minimo),
			count(*) FILTER (WHERE i.movimenta_estoque AND e.maximo > 0 AND e.atual >= e.maximo),
			count(*) FILTER (WHERE i.grupo_id IS NULL)`+from, args...).Scan(&r.Total, &r.AbaixoMinimo, &r.Zerado, &r.Negativo, &r.AcimaMaximo, &r.Inativos, &r.SemEstoque, &r.ComEstoque, &r.MinimoAlc, &r.MaximoAlc, &r.SemGrupo)
	})
	return r, err
}

// preencherVariacoesResumo busca numa consulta só as variações dos produtos pais desta página (preço, estoque, mínimo e foto).
func preencherVariacoesResumo(ctx context.Context, tx pgx.Tx, out []ItemResumo, loja *uuid.UUID, lojas []uuid.UUID, propria *uuid.UUID, precisao num.Precisao) error {
	var pais []uuid.UUID
	porPai := map[uuid.UUID]int{}
	for i := range out {
		if out[i].PossuiVariacoes {
			pais = append(pais, out[i].ID)
			porPai[out[i].ID] = i
		}
	}
	if len(pais) == 0 {
		return nil
	}
	args := []any{pais, loja, lojas}
	valorBase := `coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = v.id AND t.ativo ORDER BY t.padrao DESC LIMIT 1), v.valor_venda)`
	valorSQL, args := PrecoNaLojaSQL(propria, "v.id", valorBase, args)
	rows, err := tx.Query(ctx, `SELECT v.id, v.pai_id, coalesce(v.variacao,''), v.codigo, coalesce(v.codigo_barras,''), `+valorSQL+`,
			coalesce((SELECT sum(il.atual) FROM item_lojas il WHERE il.item_id = v.id AND ($2::uuid IS NULL OR il.loja_id = $2::uuid) AND ($3::uuid[] IS NULL OR il.loja_id = ANY($3))), 0),
			coalesce((SELECT sum(il.minimo) FROM item_lojas il WHERE il.item_id = v.id AND ($2::uuid IS NULL OR il.loja_id = $2::uuid) AND ($3::uuid[] IS NULL OR il.loja_id = ANY($3))), 0)
		FROM itens v WHERE v.pai_id = ANY($1) AND v.deleted_at IS NULL ORDER BY v.variacao, v.codigo`, args...)
	if err != nil {
		return err
	}
	type linhaVar struct {
		pai uuid.UUID
		v   ItemVariacaoResumo
	}
	var linhas []linhaVar
	for rows.Next() {
		var lv linhaVar
		var vv *decimal.Decimal
		var atual, minimo decimal.Decimal
		if err := rows.Scan(&lv.v.ID, &lv.pai, &lv.v.Variacao, &lv.v.Codigo, &lv.v.CodigoBarras, &vv, &atual, &minimo); err != nil {
			rows.Close()
			return err
		}
		if vv != nil {
			lv.v.ValorVenda = precisao.UnitarioTexto(*vv)
		} else if idx, ok := porPai[lv.pai]; ok {
			lv.v.ValorVenda = out[idx].ValorVenda
		}
		lv.v.Estoque, lv.v.Minimo = qtd(atual), qtd(minimo)
		linhas = append(linhas, lv)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := anexo.PreencherFotos(ctx, tx, linhas, func(l *linhaVar) (uuid.UUID, **uuid.UUID) { return l.v.ID, &l.v.FotoID }); err != nil {
		return err
	}
	for _, l := range linhas {
		if idx, ok := porPai[l.pai]; ok {
			out[idx].Variacoes = append(out[idx].Variacoes, l.v)
		}
	}
	return nil
}

// ---------- Ações em massa ----------

// AcoesEmMassaItens: ações aceitas pela ação em massa de itens (HTTP e MCP usam esta lista).
// A tag enum de AcaoEmMassaItens.Acao repete os mesmos valores (a tag exige literal); o teste de enum confere os dois.
var AcoesEmMassaItens = []string{"ativar", "inativar", "trocar_grupo", "ajustar", "excluir"}

// ValidarAcaoEmMassaItens recusa ação fora de AcoesEmMassaItens.
func ValidarAcaoEmMassaItens(acao string) error {
	if !slices.Contains(AcoesEmMassaItens, acao) {
		return apperr.InvalidMsg("acao inválida: use " + texto.ListaOu(AcoesEmMassaItens...))
	}
	return nil
}

type AcaoEmMassaItens struct {
	IDs     []uuid.UUID `json:"ids" minItems:"1" maxItems:"1000"`
	Acao    string      `json:"acao" enum:"ativar,inativar,excluir,trocar_grupo,ajustar"`
	GrupoID *uuid.UUID  `json:"grupo_id,omitempty" required:"false"`
	// Campos da ação «ajustar» (ITM-21): só os informados mudam; ao menos um é obrigatório. Só para produtos.
	UnidadeID        *uuid.UUID `json:"unidade_id,omitempty" required:"false" doc:"ajustar: nova unidade de venda"`
	NCM              string     `json:"ncm,omitempty" required:"false" doc:"ajustar: novo NCM (8 dígitos)"`
	CEST             string     `json:"cest,omitempty" required:"false" doc:"ajustar: novo CEST (7 dígitos)"`
	Origem           *int       `json:"origem,omitempty" required:"false" minimum:"0" maximum:"8" doc:"ajustar: nova origem da mercadoria (0 a 8)"`
	MovimentaEstoque *bool      `json:"movimenta_estoque,omitempty" required:"false" doc:"ajustar: recusado em produto com saldo ou com variações"`
	EmiteNota        *bool      `json:"emite_nota,omitempty" required:"false" doc:"ajustar: o produto é incluído na nota fiscal"`
	VendidoSeparado  *bool      `json:"vendido_separado,omitempty" required:"false" doc:"ajustar: pode ser vendido separado, fora do kit"`
}

func (s *Service) EmMassa(ctx context.Context, tipo Tipo, in AcaoEmMassaItens) (int, error) {
	ids, err := s.EmMassaIDs(ctx, tipo, in)
	return len(ids), err
}

// PermAcaoEmMassa é a permissão que a ação em massa pede. Fica num lugar só: o service confere e a ferramenta MCP usa a mesma para recusar
// o pedido de aprovação de quem não pode (SEG-54).
func PermAcaoEmMassa(t Tipo, acao string) string {
	return t.perm(map[string]string{"ativar": "editar", "inativar": "editar", "trocar_grupo": "editar", "ajustar": "editar", "excluir": "excluir"}[acao])
}

// loteEmMassa: os itens pedidos em $1 que são produtos (pai_id nulo) e as variações deles. Um id de variação
// pedido sozinho não casa: a variação não muda e fica fora dos afetados (MCP-30b; a tela só manda produtos).
// p é o prefixo da tabela na consulta («» ou «i.»).
func loteEmMassa(p string) string {
	return "((" + p + "id = ANY($1) AND " + p + "pai_id IS NULL) OR " + p + "pai_id = ANY($1))"
}

// EmMassaIDs faz o mesmo que EmMassa e devolve os ids dos itens afetados (a ferramenta MCP mostra o que ficou de fora).
func (s *Service) EmMassaIDs(ctx context.Context, tipo Tipo, in AcaoEmMassaItens) ([]uuid.UUID, error) {
	if err := perms.Require(ctx, PermAcaoEmMassa(tipo, in.Acao)); err != nil {
		return nil, err
	}
	if err := ValidarAcaoEmMassaItens(in.Acao); err != nil {
		return nil, err
	}
	if in.Acao == "ajustar" {
		if tipo != Produto {
			return nil, apperr.Invalid(map[string]string{"acao": "O ajuste em massa vale só para produtos."})
		}
		in.IDs = num.Unicos(in.IDs)
		f := apperr.Fields{}
		in.NCM, in.CEST = validarNCMCEST(f, in.NCM, in.CEST)
		if in.UnidadeID == nil && in.NCM == "" && in.CEST == "" && in.Origem == nil && in.MovimentaEstoque == nil && in.EmiteNota == nil && in.VendidoSeparado == nil {
			f.Add("acao", "Informe ao menos um campo para ajustar.")
		}
		if err := f.Err(); err != nil {
			return nil, err
		}
	}
	var feitos []uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var q string
		args := []any{in.IDs, string(tipo)}
		switch in.Acao {
		case "ajustar":
			f := apperr.Fields{}
			if err := confere(ctx, tx, f, "unidade_id", "unidades", unicoID(in.UnidadeID)...); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
			// DUP-67b: o ajuste só vale para produto (tipo != Produto já voltou acima) e in.IDs já vem sem repetidos
			todos, err := db.ExistemTodos(ctx, tx, produtosRaiz, in.IDs)
			if err != nil {
				return err
			}
			if !todos {
				return apperr.NotFound("Algum dos produtos não foi encontrado.")
			}
			if in.MovimentaEstoque != nil {
				// Trava os produtos e os saldos antes de conferir: um movimento de estoque que chegue
				// entre a conferência e o UPDATE (estoque/movimento trava item_lojas FOR UPDATE) espera
				// este ajuste terminar, e a conferência abaixo já enxerga o saldo confirmado.
				if err := travarItens(ctx, tx, loteEmMassa(""), in.IDs); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `SELECT 1 FROM item_lojas il JOIN itens i ON i.id = il.item_id WHERE `+loteEmMassa("i.")+` FOR SHARE OF il`, in.IDs); err != nil {
					return err
				}
				rows, err := tx.Query(ctx, `SELECT i.nome FROM itens i WHERE `+loteEmMassa("i.")+` AND i.tipo = $2 AND i.deleted_at IS NULL
					AND i.movimenta_estoque IS DISTINCT FROM $3
					AND (i.possui_variacoes OR EXISTS (SELECT 1 FROM item_lojas il WHERE il.item_id = i.id AND il.atual <> 0))
					ORDER BY i.nome LIMIT 10`, in.IDs, string(tipo), *in.MovimentaEstoque)
				if err != nil {
					return err
				}
				nomes, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					return err
				}
				if len(nomes) > 0 {
					return apperr.Conflict("Não é possível alterar «Movimenta estoque» em produto com saldo ou com variações. Não alterados: " + strings.Join(nomes, ", ") + ". Nada foi alterado.")
				}
			}
			q = `UPDATE itens SET unidade_id = coalesce($3::uuid, unidade_id), ncm = coalesce(nullif($4, ''), ncm), cest = coalesce(nullif($5, ''), cest),
				origem = coalesce($6::int, origem), movimenta_estoque = coalesce($7::bool, movimenta_estoque), emite_nota = coalesce($8::bool, emite_nota),
				vendido_separado = coalesce($9::bool, vendido_separado), updated_at = now()`
			args = append(args, in.UnidadeID, in.NCM, in.CEST, in.Origem, in.MovimentaEstoque, in.EmiteNota, in.VendidoSeparado)
		case "ativar":
			q = `UPDATE itens SET ativo = true, updated_at = now()`
		case "inativar":
			q = `UPDATE itens SET ativo = false, updated_at = now()`
		case "excluir":
			// ITM-24: trava as linhas que a exclusão vai apagar antes do kitVivo (veja travarItens)
			if err := travarItens(ctx, tx, loteEmMassa(""), in.IDs); err != nil {
				return err
			}
			usado, err := emKitVivo(ctx, tx, in.IDs)
			if err != nil {
				return err
			}
			if usado {
				return apperr.Conflict("Algum dos itens faz parte de um kit. Remova-o da composição antes de excluir.")
			}
			q = `UPDATE itens SET deleted_at = now(), ativo = false`
		case "trocar_grupo":
			q = `UPDATE itens SET grupo_id = $3, updated_at = now()`
			args = append(args, in.GrupoID)
		}
		type par struct {
			ID  uuid.UUID
			Pai *uuid.UUID
		}
		var afetados []par
		for _, passo := range PaisPrimeiro("") {
			rows, err := tx.Query(ctx, q+` WHERE `+loteEmMassa("")+` AND `+passo+` AND tipo = $2 AND deleted_at IS NULL RETURNING id, pai_id`, args...)
			if err != nil {
				return err
			}
			doPasso, err := pgx.CollectRows(rows, pgx.RowToStructByPos[par])
			if err != nil {
				return err
			}
			afetados = append(afetados, doPasso...)
		}
		for _, a := range afetados {
			if a.Pai != nil {
				continue
			}
			feitos = append(feitos, a.ID)
			if err := audit.Log(ctx, tx, string(tipo), a.ID, "em_massa:"+in.Acao, nil); err != nil {
				return err
			}
		}
		return nil
	})
	return feitos, err
}

// ---------- Ajuste de preços em massa ----------

type AjustePrecos struct {
	TabelaID   uuid.UUID   `json:"tabela_id"`
	Base       string      `json:"base" enum:"valor_atual,custo" doc:"valor_atual: aplica o % sobre o preço de hoje; custo: define a margem sobre o custo"`
	Percentual string      `json:"percentual" doc:"Ex.: 10 (aumenta 10%), -5 (reduz 5%) ou a margem desejada quando base=custo"`
	GrupoID    *uuid.UUID  `json:"grupo_id,omitempty" required:"false" doc:"Apenas itens deste grupo"`
	IDs        []uuid.UUID `json:"ids,omitempty" maxItems:"1000" required:"false" doc:"Apenas estes itens"`
	Arredondar bool        `json:"arredondar,omitempty" required:"false" doc:"Termina em ,90"`
}

// RecusarAjusteSobreCusto barra a margem sobre o custo de quem não o vê: os preços novos o entregariam.
func RecusarAjusteSobreCusto(ctx context.Context, in AjustePrecos) error {
	if in.Base == "custo" && !perms.PodeVerCustoItem(ctx) {
		return acesso.ErrCustoOculto
	}
	return nil
}

func (s *Service) AjustarPrecos(ctx context.Context, in AjustePrecos) (int, error) {
	if err := perms.Require(ctx, "itens.produtos.editar"); err != nil {
		return 0, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "ids", len(in.IDs), texto.MaxIDsLote, "A lista de produtos") {
		return 0, f.Err()
	}
	pct := num.Dec(f, "percentual", in.Percentual)
	if err := f.Err(); err != nil {
		return 0, err
	}
	if err := RecusarAjusteSobreCusto(ctx, in); err != nil {
		return 0, err
	}
	if in.Base == "valor_atual" && pct.LessThanOrEqual(decimal.NewFromInt(-100)) {
		return 0, apperr.Invalid(map[string]string{"percentual": "A redução não pode exceder 100%."})
	}
	n := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, in.TabelaID, nil); err != nil {
			return err
		}
		precisao, err := num.LerPrecisao(ctx, tx)
		if err != nil {
			return err
		}
		where := `p.tabela_id = $1 AND i.deleted_at IS NULL`
		ca := db.NovasCondicoes().ComArgs(in.TabelaID)
		if in.GrupoID != nil {
			where += ` AND coalesce(i.grupo_id, (SELECT grupo_id FROM itens x WHERE x.id = i.pai_id)) = ` + ca.Param(*in.GrupoID)
		}
		if len(in.IDs) > 0 {
			p := ca.Param(in.IDs)
			where += ` AND (i.id = ANY(` + p + `) OR i.pai_id = ANY(` + p + `))`
		}
		args := ca.Args
		// x:ok sql: fragmento de preço literal; ids em $n
		rows, err := tx.Query(ctx, `SELECT i.id, i.pai_id, p.valor, (i.custo + i.despesas_acessorias + i.outras_despesas) FROM item_precos p JOIN itens i ON i.id = p.item_id WHERE `+where, args...)
		if err != nil {
			return err
		}
		type linha struct {
			ID         uuid.UUID
			Pai        *uuid.UUID
			Valor      decimal.Decimal
			CustoFinal decimal.Decimal
		}
		linhas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[linha])
		if err != nil {
			return err
		}
		cem := decimal.NewFromInt(100)
		for _, l := range linhas {
			var valor decimal.Decimal
			if in.Base == "custo" {
				valor = l.CustoFinal.Mul(decimal.NewFromInt(1).Add(pct.Div(cem)))
			} else {
				valor = l.Valor.Mul(decimal.NewFromInt(1).Add(pct.Div(cem)))
			}
			valor = valor.Round(num.Casas(precisao.Valores, 2))
			if in.Arredondar && valor.GreaterThanOrEqual(decimal.NewFromInt(1)) {
				valor = valor.Floor().Add(decimal.RequireFromString("0.90"))
			}
			lucro := margemDe(valor, l.CustoFinal)
			if _, err := tx.Exec(ctx, `UPDATE item_precos SET valor = $3, lucro_pct = $4 WHERE item_id = $1 AND tabela_id = $2`, l.ID, in.TabelaID, valor, lucro); err != nil {
				return err
			}
			if l.Pai == nil {
				n++
				if err := audit.Log(ctx, tx, "produto", l.ID, "preco_ajustado", map[string]any{"tabela_id": in.TabelaID, "valor": precisao.UnitarioTexto(valor)}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return n, err
}

// ---------- Fotos (até 10; a primeira é a principal) ----------

const maxFotos = 10
const maxFoto = 5 << 20

type FotoEnviada struct {
	Foto
	AtualizadoEm time.Time `json:"atualizado_em"`
}

// bloquearItemFotos trava o item que recebe a foto: o produto, o serviço ou a variação (que só vale enquanto o produto dela existe).
func bloquearItemFotos(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (time.Time, error) {
	var atual time.Time
	err := tx.QueryRow(ctx, `SELECT i.updated_at FROM itens i WHERE i.id = $1 AND i.tipo = $2 AND i.deleted_at IS NULL
		AND (i.pai_id IS NULL OR EXISTS (SELECT 1 FROM itens p WHERE p.id = i.pai_id AND p.deleted_at IS NULL)) FOR UPDATE OF i`, id, string(tipo)).Scan(&atual)
	return atual, err
}

func (s *Service) EnviarFoto(ctx context.Context, tipo Tipo, id uuid.UUID, nome string, data []byte, versao *time.Time) (FotoEnviada, error) {
	return s.EnviarFotoCom(ctx, tipo, id, nome, data, versao, nil)
}

// EnviarFotoCom é o EnviarFoto com um passo na mesma transação da gravação (a migração anota de onde veio a foto: ou entram os dois,
// ou nenhum).
func (s *Service) EnviarFotoCom(ctx context.Context, tipo Tipo, id uuid.UUID, nome string, data []byte, versao *time.Time, depois func(tx pgx.Tx, foto uuid.UUID) error) (FotoEnviada, error) {
	if err := perms.Require(ctx, tipo.perm("editar")); err != nil {
		return FotoEnviada{}, err
	}
	if len(data) == 0 {
		return FotoEnviada{}, apperr.InvalidMsg("Arquivo vazio.")
	}
	if len(data) > maxFoto {
		return FotoEnviada{}, apperr.InvalidMsg("A foto excede 5 MB.")
	}
	mime := http.DetectContentType(data)
	if !strings.HasPrefix(mime, "image/") {
		return FotoEnviada{}, apperr.InvalidMsg("A foto precisa ser uma imagem (JPG, PNG, GIF ou WEBP).")
	}
	pr := authctx.Atual(ctx)
	f := FotoEnviada{Foto: Foto{ID: uuid.Must(uuid.NewV7()), Nome: texto.NomeEnviado(nome)}}
	ent := string(tipo) + ":foto"
	key := pr.TenantID.String() + "/" + string(tipo) + "/" + id.String() + "/" + f.ID.String()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atual, err := bloquearItemFotos(ctx, tx, tipo, id)
		if err == pgx.ErrNoRows {
			return apperr.NotFound(tipo.nome())
		}
		if err != nil {
			return err
		}
		if err := edicao.Conferir(versao, atual); err != nil {
			return err
		}
		var qtd int
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(max(ordem)+1, 0) FROM anexos WHERE entidade = $1 AND entidade_id = $2`, ent, id).Scan(&qtd, &f.Ordem); err != nil {
			return err
		}
		if qtd >= maxFotos {
			return apperr.InvalidMsg(fmt.Sprintf("Cada item aceita até %d fotos.", maxFotos))
		}
		if err := s.st.Put(ctx, key, data); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO anexos (id, tenant_id, entidade, entidade_id, nome, mime, tamanho, storage_key, ordem, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`,
			f.ID, ent, id, f.Nome, mime, len(data), key, f.Ordem, pr.AtorID()); err != nil {
			return err
		}
		if err := atualizarFotoPrincipal(ctx, tx, tipo, id, versao != nil, &f.AtualizadoEm); err != nil {
			return err
		}
		if depois != nil {
			if err := depois(tx, f.ID); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, string(tipo), id, "foto_adicionada", map[string]any{"arquivo": f.Nome})
	})
	return f, err
}

func atualizarFotoPrincipal(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID, versionado bool, atualizado *time.Time) error {
	return tx.QueryRow(ctx, `UPDATE itens SET foto_key = (SELECT a.id::text FROM anexos a WHERE a.entidade = $2 AND a.entidade_id = $1 ORDER BY a.ordem, a.created_at LIMIT 1), updated_at = CASE WHEN $3 THEN now() ELSE updated_at END WHERE id = $1 RETURNING updated_at`,
		id, string(tipo)+":foto", versionado).Scan(atualizado)
}

// OrdenarFotos define a ordem das fotos; a primeira vira a principal.
func (s *Service) OrdenarFotos(ctx context.Context, tipo Tipo, id uuid.UUID, ids []uuid.UUID, versao *time.Time) ([]Foto, time.Time, error) {
	if err := perms.Require(ctx, tipo.perm("editar")); err != nil {
		return nil, time.Time{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "ids", len(ids), texto.MaxIDsLote, "A lista de fotos") {
		return nil, time.Time{}, f.Err()
	}
	out := []Foto{}
	var atualizado time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, created_at) AS posicao FROM anexos WHERE entidade = $1 AND entidade_id = $2`, string(tipo)+":foto", id)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, string(tipo), id, "fotos_ordenadas", nil)
			}
		}()
		atual, err := bloquearItemFotos(ctx, tx, tipo, id)
		if err == pgx.ErrNoRows {
			return apperr.NotFound(tipo.nome())
		}
		if err != nil {
			return err
		}
		if err := edicao.Conferir(versao, atual); err != nil {
			return err
		}
		for i, fid := range ids {
			if _, err := tx.Exec(ctx, `UPDATE anexos SET ordem = $3 WHERE id = $1 AND entidade_id = $2 AND entidade = $4`, fid, id, i, string(tipo)+":foto"); err != nil {
				return err
			}
		}
		if err := atualizarFotoPrincipal(ctx, tx, tipo, id, versao != nil, &atualizado); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, nome, ordem FROM anexos WHERE entidade = $1 AND entidade_id = $2 ORDER BY ordem, created_at`, string(tipo)+":foto", id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Foto])
		return err
	})
	if out == nil {
		out = []Foto{}
	}
	return out, atualizado, err
}

// ---------- Busca para seletores ----------

type Sugestao struct {
	ID           uuid.UUID `json:"id"`
	Tipo         Tipo      `json:"tipo"`
	Codigo       string    `json:"codigo"`
	CodigoBarras string    `json:"codigo_barras"`
	Nome         string    `json:"nome"`
	UnidadeSigla string    `json:"unidade_sigla"`
	Valor        string    `json:"valor"`
	Estoque      string    `json:"estoque"`
	// OE-10: quando o texto digitado é exatamente o código de barras de uma embalagem, vem qual e quanto ela contém
	EmbalagemID    *uuid.UUID `json:"embalagem_id" doc:"Embalagem cujo código de barras foi digitado"`
	EmbalagemSigla string     `json:"embalagem_sigla"`
	EmbalagemFator string     `json:"embalagem_fator" doc:"Unidades base da embalagem (1 se não veio de embalagem)"`
	FotoID         *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto (GET /campo/foto/{id})"`
}

// Modos da busca por texto: qualquer palavra (OU, o padrão da busca de seletores) ou todas elas (E, o do catálogo de campo).
const (
	BuscaQualquer = "qualquer"
	BuscaTodas    = "todas"
)

// FiltroBusca monta a condição de busca de itens (tabela com o alias dado) por código, código de barras e palavras do índice `busca`.
// O texto cru do código exato tem que ser o parâmetro $1 (já em args); os termos entram a partir de $2. O código de uma embalagem
// de qualquer uso acha o produto (o código tem um dono só); quem decide se a embalagem vale na linha é o `uso` de quem chama.
func FiltroBusca(alias, texto, modo string, args []any) (string, []any) {
	return FiltroBuscaTolerante(alias, texto, modo, false, args)
}

// FiltroBuscaTolerante é o FiltroBusca com a rodada que aceita erro de digitação nas palavras (fuzzy), para quando a exata achou pouco.
func FiltroBuscaTolerante(alias, texto, modo string, fuzzy bool, args []any) (string, []any) {
	return filtroSom(alias, texto, modo, fuzzy, nil, args)
}

// filtroSom é o FiltroBuscaTolerante com o som parecido (motor-63); outra = nil, só o texto.
func filtroSom(alias, texto, modo string, fuzzy bool, outra busca.Outra, args []any) (string, []any) {
	c := "(" + alias + ".codigo = $1 OR " + alias + ".codigo_barras = $1 OR EXISTS (SELECT 1 FROM item_embalagens eb WHERE eb.item_id = " + alias + ".id AND eb.codigo_barras = $1)"
	var termos []string
	for _, term := range busca.Termos(texto) {
		var pc string
		pc, args = busca.PalavraCom(alias+".busca", term, fuzzy, outra, args)
		termos = append(termos, pc)
	}
	if len(termos) > 0 {
		sep := " OR "
		if modo == BuscaTodas {
			sep = " AND "
		}
		c += " OR (" + strings.Join(termos, sep) + ")"
	}
	return c + ")", args
}

const maxSugeridosPorID = 50

// Sugerir busca produtos (inclusive variações) e serviços pelo nome, código ou código de barras.
// modo "todas" exige todas as palavras (em qualquer ordem); vazio ou "qualquer" aceita qualquer uma.
// uso ("compra" ou "venda", vazio = sem filtro) diz onde a busca será usada: o código de uma embalagem de outro uso acha o
// produto, mas sem a embalagem (a caixa só de compra não vira caixa numa venda).
// ids (separados por vírgula, até maxSugeridosPorID) confere registros já conhecidos, os recentes do campo: valem as mesmas
// condições e permissões da busca, e o limite passa a ser o total pedido.
func (s *Service) Sugerir(ctx context.Context, q string, limite int, modo, uso, ids string) ([]Sugestao, error) {
	if !perms.Has(ctx, "itens.produtos.ver") && !perms.Has(ctx, "itens.servicos.ver") {
		return nil, apperr.SemPermissao()
	}
	if limite <= 0 || limite > 50 {
		limite = 15
	}
	campos := apperr.Fields{}
	var so []uuid.UUID
	if ids != "" {
		so = db.IDsFiltro(campos, "ids", ids)
		if len(so) > maxSugeridosPorID {
			campos.Add("ids", fmt.Sprintf("Informe no máximo %d registros.", maxSugeridosPorID))
		}
		limite = len(so)
	}
	if err := campos.Err(); err != nil {
		return nil, err
	}
	var out []Sugestao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		t := strings.TrimSpace(q)
		termos := busca.Termos(t)
		restrito, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		onde := func(fuzzy bool, som busca.Outra) ([]string, []any) {
			ca := db.NovasCondicoes("i.deleted_at IS NULL", "i.ativo", "NOT i.possui_variacoes").ComArgs(t)
			if so != nil {
				ca.Add("i.id = ANY(?)", so)
			}
			if t != "" {
				var c string
				c, ca.Args = filtroSom("i", t, modo, fuzzy, som, ca.Args)
				ca.Raw(c)
			}
			return ca.Onde, ca.Args
		}
		consulta := func(fuzzy bool, som busca.Outra) ([]Sugestao, error) {
			cond, args := onde(fuzzy, som)
			ca := db.NovasCondicoes().ComArgs(args...)
			pos, upos := ca.Param(restrito), ca.Param(uso)
			args = ca.Args
			ordem := "(i.codigo_barras = $1 OR i.codigo = $1 OR eb.id IS NOT NULL) DESC NULLS LAST, i.nome"
			if len(termos) > 0 { // relevância: código exato, prefixo do nome, palavra, trecho, aproximado
				var rank string
				rank, args = busca.RankCom("i.busca", "(i.codigo_barras = $1 OR i.codigo = $1 OR eb.id IS NOT NULL)", termos, som, args)
				ordem = rank + ", " + ordem
			}
			propria, err := TabelaPropriaTx(ctx, tx, authctx.Atual(ctx).LojaID)
			if err != nil {
				return nil, err
			}
			valor, args := PrecoNaLojaSQL(propria, "i.id", `coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = i.id AND t.ativo ORDER BY t.padrao DESC LIMIT 1), i.valor_venda, 0)`, args)
			// x:ok sql: pos/upos são os $n de db.Condicoes.Param; ordem é rank de busca.Rank + literal; LIMIT %d recebe inteiro
			rows, err := tx.Query(ctx, `SELECT i.id, i.tipo, i.codigo, coalesce(i.codigo_barras,''), i.nome, coalesce(u.sigla,''),
				app_casas(`+valor+`,2)::text,
				app_casas(coalesce((SELECT sum(atual) FROM item_lojas WHERE item_id = i.id AND (`+pos+`::uuid[] IS NULL OR loja_id = ANY(`+pos+`))), 0),3)::text,
				eb.id, coalesce(eb.sigla, ''), coalesce(eb.fator, 1)::text, `+anexo.FotoItem("i.id", "i.pai_id")+`
			FROM itens i LEFT JOIN item_embalagens eb ON eb.item_id = i.id AND eb.codigo_barras = $1 AND (`+upos+` = '' OR eb.uso IN ('ambos', `+upos+`))
				LEFT JOIN unidades u ON u.id = coalesce(i.unidade_id, (SELECT unidade_id FROM itens x WHERE x.id = i.pai_id))
			WHERE `+strings.Join(cond, " AND ")+fmt.Sprintf(` ORDER BY %s LIMIT %d`, ordem, limite), args...)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowToStructByPos[Sugestao])
		}
		var som busca.Outra // motor-63
		if busca.TemSom(termos) {
			som = busca.SomDoItem("i.id")
		}
		// A rodada tolerante só roda quando o texto achou pouco; o som entra sempre, abaixo na relevância.
		achados := 0
		if som == nil {
			if out, err = consulta(false, nil); err != nil {
				return err
			}
			achados = len(out)
		} else if busca.Tolera(termos) { // só a conta, para não montar a lista duas vezes
			cond, args := onde(false, nil)
			// x:ok sql: cond vem de filtroSom (palavras em $n); o limite é inteiro
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM itens i WHERE "+strings.Join(cond, " AND ")+fmt.Sprintf(" LIMIT %d) x", min(limite, busca.LimiarPoucos)), args...).Scan(&achados); err != nil {
				return err
			}
		}
		if fuzzy := busca.Tolera(termos) && achados < busca.LimiarPoucos && achados < limite; fuzzy || som != nil {
			if out, err = consulta(fuzzy, som); err != nil {
				return err
			}
		}
		for i := range out {
			out[i].EmbalagemFator = num.SemZeros(out[i].EmbalagemFator)
		}
		return nil
	})
	if out == nil {
		out = []Sugestao{}
	}
	return out, err
}

func unicoID(id *uuid.UUID) []uuid.UUID {
	if id == nil {
		return nil
	}
	return []uuid.UUID{*id}
}
