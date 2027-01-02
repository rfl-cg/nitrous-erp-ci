package itens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-24: regras de preço por tabela.
//
// Uma regra diz «nesta tabela, para este alcance, a partir desta quantidade e dentro desta vigência, o preço é X (fixo) ou
// o preço da tabela ± N %». Vence a regra mais específica: item > variação > categoria > marca > geral; depois a de maior
// quantidade mínima; depois a feita para o cliente; por fim a de maior prioridade. Tabela sem regra vale como sempre
// (item_precos). A «marca» é o campo extra «Marca» do produto.

var escoposRegra = map[string]int{"item": 5, "variacao": 4, "categoria": 3, "marca": 2, "geral": 1}

type RegraPreco struct {
	ID           uuid.UUID  `json:"id"`
	TabelaID     uuid.UUID  `json:"tabela_id"`
	Escopo       string     `json:"escopo" enum:"item,variacao,categoria,marca,geral" doc:"Alcance: item (a linha exata), variacao (todas as variações de um produto), categoria (grupo de produtos), marca (campo extra «Marca» do produto) ou geral"`
	ItemID       *uuid.UUID `json:"item_id,omitempty"`
	ItemNome     string     `json:"item_nome,omitempty"`
	FotoID       *uuid.UUID `json:"foto_id,omitempty" doc:"Foto principal do produto da regra"`
	GrupoID      *uuid.UUID `json:"grupo_id,omitempty"`
	GrupoNome    string     `json:"grupo_nome,omitempty"`
	Marca        string     `json:"marca,omitempty"`
	ClienteID    *uuid.UUID `json:"cliente_id,omitempty"`
	ClienteNome  string     `json:"cliente_nome,omitempty"`
	QtdMinima    string     `json:"qtd_minima" doc:"Vale a partir desta quantidade (0 = sem mínimo)"`
	Inicio       string     `json:"inicio,omitempty" doc:"Primeiro dia de vigência (AAAA-MM-DD, horário de Brasília)"`
	Fim          string     `json:"fim,omitempty" doc:"Último dia de vigência, inclusive"`
	Prioridade   int        `json:"prioridade"`
	TipoAjuste   string     `json:"tipo_ajuste" enum:"valor,percentual"`
	Valor        string     `json:"valor" doc:"valor: preço unitário fixo; percentual: ajuste sobre o preço da tabela (-10 = 10% menor)"`
	Ativo        bool       `json:"ativo"`
	AtualizadoEm time.Time  `json:"atualizado_em"`
}

type RegraPrecoInput struct {
	edicao.Precondicao
	Escopo     string     `json:"escopo" enum:"item,variacao,categoria,marca,geral"`
	ItemID     *uuid.UUID `json:"item_id,omitempty" required:"false" doc:"Obrigatório nos alcances item e variacao (em variacao, o produto com grade)"`
	GrupoID    *uuid.UUID `json:"grupo_id,omitempty" required:"false" doc:"Obrigatório no alcance categoria"`
	Marca      string     `json:"marca,omitempty" required:"false" maxLength:"80" doc:"Obrigatório no alcance marca"`
	ClienteID  *uuid.UUID `json:"cliente_id,omitempty" required:"false" doc:"Vazio: qualquer cliente"`
	QtdMinima  string     `json:"qtd_minima,omitempty" required:"false"`
	Inicio     string     `json:"inicio,omitempty" required:"false" doc:"AAAA-MM-DD"`
	Fim        string     `json:"fim,omitempty" required:"false" doc:"AAAA-MM-DD"`
	Prioridade int        `json:"prioridade,omitempty" required:"false" minimum:"-1000" maximum:"1000"`
	TipoAjuste string     `json:"tipo_ajuste" enum:"valor,percentual"`
	Valor      string     `json:"valor"`
	Ativo      *bool      `json:"ativo,omitempty" required:"false"`
}

const regraSelect = `SELECT r.id, r.tabela_id, r.escopo, r.item_id, coalesce(i.nome,''), r.grupo_id, coalesce(g.nome,''), coalesce(r.marca,''),
	r.cliente_id, coalesce(p.nome,''), r.qtd_minima, r.inicio, r.fim, r.prioridade, r.tipo_ajuste, r.valor, r.ativo, r.updated_at
	FROM tabela_preco_regras r LEFT JOIN itens i ON i.id = r.item_id LEFT JOIN grupos_produtos g ON g.id = r.grupo_id LEFT JOIN pessoas p ON p.id = r.cliente_id`

func lerRegras(rows pgx.Rows) ([]RegraPreco, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RegraPreco, error) {
		var x RegraPreco
		var qtd, valor decimal.Decimal
		var ini, fim *time.Time
		err := r.Scan(&x.ID, &x.TabelaID, &x.Escopo, &x.ItemID, &x.ItemNome, &x.GrupoID, &x.GrupoNome, &x.Marca, &x.ClienteID, &x.ClienteNome,
			&qtd, &ini, &fim, &x.Prioridade, &x.TipoAjuste, &valor, &x.Ativo, &x.AtualizadoEm)
		x.QtdMinima, x.Valor = qtd.String(), valor.String()
		if ini != nil {
			x.Inicio = ini.Format("2006-01-02")
		}
		if fim != nil {
			x.Fim = fim.Format("2006-01-02")
		}
		return x, err
	})
}

// fotosDasRegras põe a foto do produto nas regras que apontam para um produto.
func fotosDasRegras(ctx context.Context, tx pgx.Tx, regras []RegraPreco) error {
	return anexo.PreencherFotos(ctx, tx, regras, func(x *RegraPreco) (uuid.UUID, **uuid.UUID) {
		if x.ItemID == nil {
			return uuid.Nil, &x.FotoID
		}
		return *x.ItemID, &x.FotoID
	})
}

func (s *Service) ListarRegrasPreco(ctx context.Context, tabela uuid.UUID) ([]RegraPreco, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []RegraPreco
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabelas_preco WHERE id = $1)`, tabela).Scan(&ok); err != nil || !ok {
			return apperr.NotFound("Tabela de preço")
		}
		// regra feita para um cliente só aparece para quem vê as opções auxiliares (quem só vê produtos não vê a negociação)
		rows, err := tx.Query(ctx, regraSelect+` WHERE r.tabela_id = $1 AND (r.cliente_id IS NULL OR $2) ORDER BY r.ativo DESC, r.prioridade DESC, r.created_at`, tabela, perms.Has(ctx, "itens.auxiliares.ver"))
		if err != nil {
			return err
		}
		if out, err = lerRegras(rows); err != nil {
			return err
		}
		return fotosDasRegras(ctx, tx, out)
	})
	return nonNil(out), err
}

func (s *Service) SalvarRegraPreco(ctx context.Context, tabela, id uuid.UUID, in RegraPrecoInput) (RegraPreco, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("itens.auxiliares", id)); err != nil {
		return RegraPreco{}, err
	}
	f := apperr.Fields{}
	if _, ok := escoposRegra[in.Escopo]; !ok {
		f.Add("escopo", "Escolha o alcance da regra.")
	}
	in.Marca = strings.TrimSpace(in.Marca)
	switch in.Escopo {
	case "item", "variacao":
		if in.ItemID == nil {
			f.Add("item_id", "Escolha o produto.")
		}
		in.GrupoID, in.Marca = nil, ""
	case "categoria":
		if in.GrupoID == nil {
			f.Add("grupo_id", "Escolha a categoria.")
		}
		in.ItemID, in.Marca = nil, ""
	case "marca":
		if in.Marca == "" {
			f.Add("marca", "Informe a marca.")
		}
		in.ItemID, in.GrupoID = nil, nil
	default:
		in.ItemID, in.GrupoID, in.Marca = nil, nil, ""
	}
	qtd := decimal.Zero
	if strings.TrimSpace(in.QtdMinima) != "" {
		qtd = num.DecimalOperacional(f, "qtd_minima", in.QtdMinima)
		if qtd.IsNegative() {
			f.Add("qtd_minima", "A quantidade mínima não pode ser negativa.")
		}
	}
	ini, fim := num.Data(f, "inicio", in.Inicio, false), num.Data(f, "fim", in.Fim, false)
	if ini != nil && fim != nil && fim.Before(*ini) {
		f.Add("fim", "O fim da vigência não pode ser antes do início.")
	}
	valor := num.DecimalOperacional(f, "valor", in.Valor)
	switch in.TipoAjuste {
	case "valor":
		if valor.IsNegative() {
			f.Add("valor", "O preço não pode ser negativo.")
		}
	case "percentual":
		if valor.LessThanOrEqual(decimal.NewFromInt(-100)) || valor.GreaterThan(decimal.NewFromInt(1000)) {
			f.Add("valor", "O ajuste deve ficar entre -100% e 1000%.")
		}
	default:
		f.Add("tipo_ajuste", "Escolha preço fixo ou ajuste em %.")
	}
	if err := f.Err(); err != nil {
		return RegraPreco{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ok bool
		var err error
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabelas_preco WHERE id = $1)`, tabela).Scan(&ok); err != nil || !ok {
			return apperr.NotFound("Tabela de preço")
		}
		if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, tabela, nil); err != nil {
			return err
		}
		for _, c := range []struct {
			campo, sql string
			id         *uuid.UUID
		}{{"item_id", `SELECT EXISTS(SELECT 1 FROM itens WHERE id = $1 AND deleted_at IS NULL)`, in.ItemID},
			{"grupo_id", `SELECT EXISTS(SELECT 1 FROM grupos_produtos WHERE id = $1)`, in.GrupoID},
			{"cliente_id", `SELECT EXISTS(SELECT 1 FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL)`, in.ClienteID}} { // ordem fixa: o erro do banco é sempre o do primeiro que falhar (ROB-78)
			campo := c.campo
			if c.id == nil {
				continue
			}
			if err := tx.QueryRow(ctx, c.sql, *c.id).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f.Add(campo, "Não encontrado.")
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		ativo := boolOr(in.Ativo, true)
		if id == uuid.Nil {
			if id, err = inserirRegraTx(ctx, tx, tabela, in, qtd, ini, fim, valor, ativo); err != nil {
				return err
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Regra de preço", `SELECT updated_at FROM tabela_preco_regras WHERE id = $1 AND tabela_id = $2 FOR UPDATE`, id, tabela); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE tabela_preco_regras SET escopo=$3, item_id=$4, grupo_id=$5, marca=$6, cliente_id=$7, qtd_minima=$8, inicio=$9, fim=$10,
				prioridade=$11, tipo_ajuste=$12, valor=$13, ativo=$14, updated_at=now() WHERE id = $1 AND tabela_id = $2`,
				id, tabela, in.Escopo, in.ItemID, in.GrupoID, num.Nz(in.Marca), in.ClienteID, qtd, ini, fim, in.Prioridade, in.TipoAjuste, valor, ativo); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "tabela_preco_regra", id, "salva", map[string]any{"tabela_id": tabela, "escopo": in.Escopo, "tipo": in.TipoAjuste, "valor": valor.String()})
	})
	if err != nil {
		return RegraPreco{}, err
	}
	var out RegraPreco
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, regraSelect+` WHERE r.id = $1`, id)
		if err != nil {
			return err
		}
		l, err := lerRegras(rows)
		if err == nil && len(l) == 1 {
			err = fotosDasRegras(ctx, tx, l)
			out = l[0]
		}
		return err
	})
	return out, err
}

// inserirRegraTx é o único ponto que cria uma linha de regra (a tela e a migração).
func inserirRegraTx(ctx context.Context, tx pgx.Tx, tabela uuid.UUID, in RegraPrecoInput, qtd decimal.Decimal, ini, fim *time.Time, valor decimal.Decimal, ativo bool) (uuid.UUID, error) {
	id := uuid.New()
	_, err := tx.Exec(ctx, `INSERT INTO tabela_preco_regras (id, tabela_id, escopo, item_id, grupo_id, marca, cliente_id, qtd_minima, inicio, fim, prioridade, tipo_ajuste, valor, ativo)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		id, tabela, in.Escopo, in.ItemID, in.GrupoID, num.Nz(in.Marca), in.ClienteID, qtd, ini, fim, in.Prioridade, in.TipoAjuste, valor, ativo)
	return id, err
}

// prioridadePrecoDaLoja é a menor prioridade possível: a regra que só diz «o preço desta loja é o desta tabela» perde para qualquer
// outra regra do mesmo alcance.
const prioridadePrecoDaLoja = -1000

// TabelaPropriaSQL diz, para a tabela de preço de apelido t, se ela é a tabela de preço própria de uma loja: de uso «por regras», de uma
// loja só, com a regra geral de 0% na menor prioridade. É como a migração guarda o preço da segunda loja (gestaoclick-63). Nessa loja ela
// vale como a padrão; sem loja informada, ela não se aplica.
func TabelaPropriaSQL(t string) string {
	return `(` + t + `.forma_utilizacao = 'regras' AND ` + t + `.ativo
		AND (SELECT count(*) FROM tabela_preco_lojas tpl WHERE tpl.tabela_id = ` + t + `.id) = 1
		AND EXISTS (SELECT 1 FROM tabela_preco_regras tpr WHERE tpr.tabela_id = ` + t + `.id AND tpr.ativo AND tpr.escopo = 'geral' AND tpr.tipo_ajuste = 'percentual'
			AND tpr.valor = 0 AND tpr.prioridade = -1000 AND tpr.cliente_id IS NULL AND tpr.qtd_minima = 0 AND tpr.inicio IS NULL AND tpr.fim IS NULL))`
}

// TabelaPropriaTx devolve a tabela de preço própria da loja (nil = a loja segue a padrão).
func TabelaPropriaTx(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT t.id FROM tabelas_preco t WHERE `+TabelaPropriaSQL("t")+`
		AND EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = t.id AND tl.loja_id = $1) ORDER BY t.created_at, t.id LIMIT 1`, loja).Scan(&id)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (s *Service) ExcluirRegraPreco(ctx context.Context, tabela, id uuid.UUID) error {
	if err := perms.Require(ctx, "itens.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojasDe(ctx, tx, lojasDaTabelaPreco, tabela, nil); err != nil {
			return err
		}
		ct, err := tx.Exec(ctx, `DELETE FROM tabela_preco_regras WHERE id = $1 AND tabela_id = $2`, id, tabela)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return apperr.NotFound("Regra de preço")
		}
		return audit.Log(ctx, tx, "tabela_preco_regra", id, "excluida", map[string]any{"tabela_id": tabela})
	})
}

// ---------- Resolução ----------

type ResolverPrecoIn struct {
	ItemID     uuid.UUID
	ClienteID  *uuid.UUID
	Quantidade decimal.Decimal
	TabelaID   *uuid.UUID // vazio: a tabela padrão e as de uso «por regras»
	LojaID     *uuid.UUID
	Data       string // AAAA-MM-DD; vazio = hoje em Brasília
}

type PrecoResolvido struct {
	ItemID     uuid.UUID  `json:"item_id"`
	TabelaID   *uuid.UUID `json:"tabela_id,omitempty" doc:"Tabela de onde veio o preço"`
	TabelaNome string     `json:"tabela_nome,omitempty"`
	Valor      string     `json:"valor" doc:"Preço unitário resolvido (na unidade do item)"`
	PrecoBase  string     `json:"preco_base" doc:"Preço da tabela padrão sem regra, para comparar"`
	RegraID    *uuid.UUID `json:"regra_id,omitempty" doc:"Regra aplicada; vazio: o preço da tabela, sem regra"`
	Origem     string     `json:"origem,omitempty" doc:"Texto para mostrar no pedido, ex.: «Tabela Atacado · a partir de 12 un»"`
	Encontrado bool       `json:"encontrado" doc:"Falso quando o item não tem preço em nenhuma tabela (vale o valor de venda do cadastro)"`
}

// ResolverPreco é a leitura (tela e MCP): qual preço o item teria para este cliente e esta quantidade.
//
// Quem monta pedido (criar ou editar orçamento ou venda) também pode ler: a tela do pedido e o servidor precisam concordar.
//
// Recebe os textos da API e do MCP (ParseResolverPreco): a loja pedida é conferida antes dos demais campos, para a loja sem
// acesso dar 403 (S-04) qualquer que seja o resto do pedido.
func (s *Service) ResolverPreco(ctx context.Context, item, cliente, qtd, tabela, loja, data string) (PrecoResolvido, error) {
	if !(perms.Has(ctx, "vendas.orcamentos.criar") || perms.Has(ctx, "vendas.orcamentos.editar") || perms.Has(ctx, "vendas.vendas.criar") || perms.Has(ctx, "vendas.vendas.editar")) {
		if err := podeVerAux(ctx); err != nil {
			return PrecoResolvido{}, err
		}
	}
	var out PrecoResolvido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := perms.LojaDoFiltro(ctx, tx, strings.TrimSpace(loja)); err != nil {
			return err
		}
		in, err := ParseResolverPreco(item, cliente, qtd, tabela, loja, data)
		if err != nil {
			return err
		}
		out, err = ResolverPrecoTx(ctx, tx, in)
		return err
	})
	return out, err
}

type regraCand struct {
	id        uuid.UUID
	tabela    uuid.UUID
	nome      string
	tipo      string
	valor     decimal.Decimal
	qtdMin    decimal.Decimal
	fim       *time.Time
	padraoTb  bool
	doCliente bool
	escopo    string
	item      *uuid.UUID
	grupo     *uuid.UUID
	marca     string
}

// ContextoPreco é o que vale para o lote inteiro: o cliente, a loja e a data (vazia = hoje).
type ContextoPreco struct {
	ClienteID, LojaID *uuid.UUID
	Data              string
}

// ConsultaPreco é uma linha do lote: o item, a tabela escolhida (nil = nenhuma) e a quantidade.
type ConsultaPreco struct {
	ItemID     uuid.UUID
	TabelaID   *uuid.UUID
	Quantidade decimal.Decimal
}

type itemDoPreco struct {
	pai, grupo   *uuid.UUID
	marca, sigla string
	valorVenda   *decimal.Decimal
}

type tabelaDoPreco struct {
	nome                   string
	padrao, ativa, propria bool
	semEscolha             bool // entra quando ninguém escolhe tabela: a padrão e as «por regras» da loja
}

// ResolverPrecoTx aplica as regras de preço. Sem regra que valha, devolve o preço da tabela como o pedido sempre usou
// (RegraID vazio), para quem chama continuar com o caminho de antes.
func ResolverPrecoTx(ctx context.Context, tx pgx.Tx, in ResolverPrecoIn) (PrecoResolvido, error) {
	out, err := ResolverPrecosTx(ctx, tx, ContextoPreco{ClienteID: in.ClienteID, LojaID: in.LojaID, Data: in.Data},
		[]ConsultaPreco{{ItemID: in.ItemID, TabelaID: in.TabelaID, Quantidade: in.Quantidade}})
	if err != nil {
		return PrecoResolvido{ItemID: in.ItemID}, err
	}
	return out[0], nil
}

// ResolverPrecosTx é o resolvedor de preço, em lote: o mesmo número de consultas para um item ou para a página inteira do
// catálogo. Devolve um resultado por consulta, na mesma ordem.
func ResolverPrecosTx(ctx context.Context, tx pgx.Tx, c ContextoPreco, qs []ConsultaPreco) ([]PrecoResolvido, error) {
	data := strings.TrimSpace(c.Data)
	if data == "" {
		data = br.Hoje()
	}
	if _, ok := br.DataISO(data); !ok {
		return nil, apperr.Invalid(map[string]string{"data": "Data inválida (use AAAA-MM-DD)."})
	}
	if len(qs) == 0 {
		return []PrecoResolvido{}, nil
	}
	ids := make([]uuid.UUID, 0, len(qs))
	maxQtd := decimal.Zero
	for _, q := range qs {
		ids = append(ids, q.ItemID)
		maxQtd = decimal.Max(maxQtd, q.Quantidade)
	}
	itensDoLote, err := itensDoPreco(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	daHierarquia := ids
	for _, q := range qs {
		it, ok := itensDoLote[q.ItemID]
		if !ok {
			return nil, apperr.NotFound("Item")
		}
		if it.pai != nil {
			daHierarquia = append(daHierarquia, *it.pai)
		}
	}
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return nil, err
	}
	tabelas, err := tabelasDoPreco(ctx, tx, c.LojaID)
	if err != nil {
		return nil, err
	}
	var propria *uuid.UUID // a tabela própria da loja, se houver
	if c.LojaID != nil {
		if propria, err = TabelaPropriaTx(ctx, tx, *c.LojaID); err != nil {
			return nil, err
		}
	}
	precos, err := precosDoLote(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	regras, err := regrasCandidatas(ctx, tx, c.ClienteID, data, maxQtd, daHierarquia)
	if err != nil {
		return nil, err
	}
	out := make([]PrecoResolvido, len(qs))
	for i, q := range qs {
		out[i] = resolverUm(q, itensDoLote[q.ItemID], precos[q.ItemID], tabelas, propria, regras, num.Casas(precisao.Valores, 2), precisao)
	}
	return out, nil
}

// resolverUm escolhe o preço de uma consulta com o que o lote já leu; não vai ao banco.
func resolverUm(q ConsultaPreco, it itemDoPreco, precos map[uuid.UUID]decimal.Decimal, tabelas map[uuid.UUID]tabelaDoPreco,
	propria *uuid.UUID, regras []regraCand, casas int32, precisao num.Precisao) PrecoResolvido {
	out := PrecoResolvido{ItemID: q.ItemID}
	escolhida := q.TabelaID
	// REGRAS-78: a loja tem preço próprio para o item; com a própria ou sem escolha, ela faz o papel da padrão
	var daLoja decimal.Decimal
	temPrecoProprio := false
	if propria != nil {
		daLoja, temPrecoProprio = precos[*propria]
	}
	usaALoja := temPrecoProprio && (escolhida == nil || *escolhida == *propria)
	if usaALoja {
		escolhida = nil
	}
	var base decimal.Decimal
	var baseTab *uuid.UUID
	var baseNome string
	switch {
	case usaALoja:
		base, baseTab, baseNome, out.Encontrado = daLoja, propria, tabelas[*propria].nome, true
	case escolhida != nil:
		if v, ok := precos[*escolhida]; ok {
			base, baseTab, baseNome, out.Encontrado = v, escolhida, tabelas[*escolhida].nome, true
		} else {
			if it.valorVenda != nil {
				base = *it.valorVenda
			}
			// gestaoclick-63: a tabela própria de loja sem preço para o item segue a padrão
			if tabelas[*escolhida].propria {
				if _, v, ok := precoDaPadrao(precos, tabelas, func(t tabelaDoPreco) bool { return t.padrao && t.ativa }); ok {
					base, baseTab, baseNome, out.Encontrado = v, escolhida, tabelas[*escolhida].nome, true
				}
			}
		}
	default:
		if id, v, ok := precoDaPadrao(precos, tabelas, func(t tabelaDoPreco) bool { return t.ativa }); ok {
			base, baseTab, baseNome, out.Encontrado = v, &id, tabelas[id].nome, true
		} else if it.valorVenda != nil {
			base = *it.valorVenda
		}
	}
	out.TabelaID, out.TabelaNome, out.Valor, out.PrecoBase = baseTab, baseNome, precisao.UnitarioTexto(base), precisao.UnitarioTexto(base)

	// regras candidatas: só as da tabela pedida (tabela explícita nunca é trocada por regra de outra); sem tabela pedida, as da
	// padrão e das de uso «por regras» da loja. A lista já vem na ordem de preferência.
	for _, r := range regras {
		if escolhida != nil && r.tabela != *escolhida || escolhida == nil && !tabelas[r.tabela].semEscolha {
			continue
		}
		if r.qtdMin.GreaterThan(q.Quantidade) || !r.alcanca(q.ItemID, it) {
			continue
		}
		// REGRAS-78: na loja com preço próprio, o preço promocional fixo da tabela padrão não vale, nem com ela escolhida. O preço
		// combinado com um cliente não é promoção e continua.
		if temPrecoProprio && r.padraoTb && r.tipo == "valor" && !r.doCliente {
			continue
		}
		// REGRAS-78: a promoção em percentual da padrão vale sobre o preço da loja
		sobreALoja := usaALoja && r.padraoTb
		preco := r.valor
		if r.tipo == "percentual" {
			// o ajuste é sobre o preço da própria tabela da regra; sem preço nela, vale o da base
			ref := base
			if v, ok := precos[r.tabela]; ok && !sobreALoja && r.tabela != num.Val(baseTab) {
				ref = v
			}
			if !ref.IsPositive() {
				continue
			}
			preco = ref.Mul(decimal.NewFromInt(100).Add(r.valor)).Div(decimal.NewFromInt(100))
		}
		preco = preco.Round(casas)
		if preco.IsNegative() {
			continue
		}
		id, tab, nome := r.id, r.tabela, r.nome
		if sobreALoja && r.tipo == "percentual" { // o preço é o da tabela da loja; a origem diz qual promoção o reduziu
			tab, nome = *propria, tabelas[*propria].nome
		}
		out.RegraID, out.TabelaID, out.TabelaNome, out.Valor, out.Encontrado = &id, &tab, nome, precisao.UnitarioTexto(preco), true
		out.Origem = origemRegra(r, it.sigla)
		break
	}
	return out
}

// precoDaPadrao é o preço do item entre as tabelas aceitas, com a padrão na frente.
func precoDaPadrao(precos map[uuid.UUID]decimal.Decimal, tabelas map[uuid.UUID]tabelaDoPreco, aceita func(tabelaDoPreco) bool) (uuid.UUID, decimal.Decimal, bool) {
	var achada uuid.UUID
	var valor decimal.Decimal
	ok := false
	for id, v := range precos {
		t := tabelas[id]
		if !aceita(t) {
			continue
		}
		if !ok || t.padrao && !tabelas[achada].padrao || t.padrao == tabelas[achada].padrao && id.String() < achada.String() {
			achada, valor, ok = id, v, true
		}
	}
	return achada, valor, ok
}

// alcanca: o escopo da regra pega o item.
func (r regraCand) alcanca(item uuid.UUID, it itemDoPreco) bool {
	switch r.escopo {
	case "item":
		return num.Val(r.item) == item
	case "variacao":
		return it.pai != nil && num.Val(r.item) == *it.pai
	case "categoria":
		return it.grupo != nil && num.Val(r.grupo) == *it.grupo
	case "marca":
		return it.marca != "" && r.marca == it.marca
	}
	return true
}

func itensDoPreco(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]itemDoPreco, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.pai_id, coalesce(i.grupo_id, p.grupo_id), lower(coalesce(nullif(i.campos_extras ->> m.id::text,''), nullif(p.campos_extras ->> m.id::text,''), '')),
			coalesce(u.sigla, pu.sigla, ''), i.valor_venda
		FROM itens i LEFT JOIN itens p ON p.id = i.pai_id
		LEFT JOIN LATERAL (SELECT c.id FROM campos_extras c WHERE c.entidade = 'produto' AND lower(c.nome) = 'marca' ORDER BY c.nome, c.id LIMIT 1) m ON true
		LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN unidades pu ON pu.id = p.unidade_id
		WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]itemDoPreco{}
	for rows.Next() {
		var id uuid.UUID
		var it itemDoPreco
		if err := rows.Scan(&id, &it.pai, &it.grupo, &it.marca, &it.sigla, &it.valorVenda); err != nil {
			return nil, err
		}
		out[id] = it
	}
	return out, rows.Err()
}

func tabelasDoPreco(ctx context.Context, tx pgx.Tx, loja *uuid.UUID) (map[uuid.UUID]tabelaDoPreco, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, t.nome, t.padrao, t.ativo, `+TabelaPropriaSQL("t")+`,
			coalesce(t.padrao OR (t.forma_utilizacao = 'regras' AND ($1::uuid IS NULL AND NOT `+TabelaPropriaSQL("t")+`
				OR EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = t.id AND tl.loja_id = $1))), false)
		FROM tabelas_preco t`, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]tabelaDoPreco{}
	for rows.Next() {
		var id uuid.UUID
		var t tabelaDoPreco
		if err := rows.Scan(&id, &t.nome, &t.padrao, &t.ativa, &t.propria, &t.semEscolha); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// precosDoLote: por item, o preço em cada tabela.
func precosDoLote(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]map[uuid.UUID]decimal.Decimal, error) {
	rows, err := tx.Query(ctx, `SELECT item_id, tabela_id, valor FROM item_precos WHERE item_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]map[uuid.UUID]decimal.Decimal{}
	for rows.Next() {
		var item, tabela uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&item, &tabela, &v); err != nil {
			return nil, err
		}
		if out[item] == nil {
			out[item] = map[uuid.UUID]decimal.Decimal{}
		}
		out[item][tabela] = v
	}
	return out, rows.Err()
}

// regrasCandidatas lê, de uma vez, as regras que podem valer para o lote, na ordem de preferência.
func regrasCandidatas(ctx context.Context, tx pgx.Tx, cliente *uuid.UUID, data string, maxQtd decimal.Decimal, ids []uuid.UUID) ([]regraCand, error) {
	rows, err := tx.Query(ctx, `SELECT r.id, r.tabela_id, t.nome, r.tipo_ajuste, r.valor, r.qtd_minima, r.fim, t.padrao, r.cliente_id IS NOT NULL,
			r.escopo, r.item_id, r.grupo_id, lower(coalesce(r.marca, ''))
		FROM tabela_preco_regras r JOIN tabelas_preco t ON t.id = r.tabela_id
		WHERE r.ativo AND t.ativo
		  AND (r.inicio IS NULL OR r.inicio <= $1::date) AND (r.fim IS NULL OR r.fim >= $1::date)
		  AND r.qtd_minima <= $2::numeric
		  AND (r.cliente_id IS NULL OR r.cliente_id = $3)
		  AND (r.escopo NOT IN ('item', 'variacao') OR r.item_id = ANY($4))
		ORDER BY CASE r.escopo WHEN 'item' THEN 5 WHEN 'variacao' THEN 4 WHEN 'categoria' THEN 3 WHEN 'marca' THEN 2 ELSE 1 END DESC,
		         r.qtd_minima DESC, (r.cliente_id IS NOT NULL) DESC, r.prioridade DESC, r.created_at, r.id`,
		data, maxQtd.String(), cliente, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (regraCand, error) {
		var c regraCand
		err := r.Scan(&c.id, &c.tabela, &c.nome, &c.tipo, &c.valor, &c.qtdMin, &c.fim, &c.padraoTb, &c.doCliente, &c.escopo, &c.item, &c.grupo, &c.marca)
		return c, err
	})
}

// FronteirasDeRegrasTx conta as regras ativas que já começaram ou já venceram em `data`: muda quando uma regra passa a valer ou
// deixa de valer sem ninguém gravar nada (a cópia do catálogo no aparelho precisa saber).
func FronteirasDeRegrasTx(ctx context.Context, tx pgx.Tx, data string) (int64, error) {
	var n int64
	err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE inicio <= $1::date) + count(*) FILTER (WHERE fim < $1::date)
		FROM tabela_preco_regras WHERE ativo`, data).Scan(&n)
	return n, err
}

// origemRegra: «Tabela Atacado · a partir de 12 un · até 30/11».
func origemRegra(c regraCand, sigla string) string {
	o := "Tabela " + c.nome
	if c.qtdMin.IsPositive() {
		o += fmt.Sprintf(" · a partir de %s", c.qtdMin.String())
		if sigla != "" {
			o += " " + strings.ToLower(sigla)
		}
	}
	if c.fim != nil {
		o += " · até " + c.fim.Format("02/01")
	}
	return o
}

// ParseResolverPreco lê os textos da API e do MCP (ids, quantidade e data) para ResolverPrecoIn.
func ParseResolverPreco(item, cliente, qtd, tabela, loja, data string) (ResolverPrecoIn, error) {
	f := apperr.Fields{}
	out := ResolverPrecoIn{Quantidade: decimal.NewFromInt(1), Data: strings.TrimSpace(data)}
	id, err := uuid.Parse(strings.TrimSpace(item))
	if err != nil {
		f.Add("item_id", "Informe o item.")
	}
	out.ItemID = id
	for campo, p := range map[string]struct {
		txt string
		dst **uuid.UUID
	}{"cliente_id": {cliente, &out.ClienteID}, "tabela_id": {tabela, &out.TabelaID}, "loja_id": {loja, &out.LojaID}} {
		if strings.TrimSpace(p.txt) == "" {
			continue
		}
		u, err := uuid.Parse(strings.TrimSpace(p.txt))
		if err != nil {
			f.Add(campo, "Id inválido.")
			continue
		}
		*p.dst = &u
	}
	if strings.TrimSpace(qtd) != "" {
		out.Quantidade, _ = num.LerQuantidadePositiva(f, "quantidade", qtd)
	}
	return out, f.Err()
}

// TemRegrasPreco diz se a empresa tem alguma regra de preço ativa. Sem nenhuma, quem monta pedido nem chama o resolvedor
// (o pedido segue o caminho de sempre); o pedido pergunta uma vez por gravação, não por linha.
func TemRegrasPreco(ctx context.Context, tx pgx.Tx) (bool, error) {
	var tem bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabela_preco_regras WHERE ativo)`).Scan(&tem)
	return tem, err
}
