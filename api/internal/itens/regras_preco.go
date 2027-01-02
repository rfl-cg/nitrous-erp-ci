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
	"nitrous/api/internal/platform/db"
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
}

// ResolverPrecoTx aplica as regras de preço. Sem regra que valha, devolve o preço da tabela como o pedido sempre usou
// (RegraID vazio), para quem chama continuar com o caminho de antes.
func ResolverPrecoTx(ctx context.Context, tx pgx.Tx, in ResolverPrecoIn) (PrecoResolvido, error) {
	out := PrecoResolvido{ItemID: in.ItemID}
	data := strings.TrimSpace(in.Data)
	if data == "" {
		data = br.Hoje()
	}
	if _, ok := br.DataISO(data); !ok {
		return out, apperr.Invalid(map[string]string{"data": "Data inválida (use AAAA-MM-DD)."})
	}
	var paiID, grupo *uuid.UUID
	var marca, sigla string
	var valorVenda *decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT i.pai_id, coalesce(i.grupo_id, p.grupo_id), lower(coalesce(nullif(i.campos_extras ->> m.id::text,''), nullif(p.campos_extras ->> m.id::text,''), '')),
			coalesce(u.sigla, pu.sigla, ''), i.valor_venda
		FROM itens i LEFT JOIN itens p ON p.id = i.pai_id
		LEFT JOIN LATERAL (SELECT c.id FROM campos_extras c WHERE c.entidade = 'produto' AND lower(c.nome) = 'marca' ORDER BY c.nome, c.id LIMIT 1) m ON true
		LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN unidades pu ON pu.id = p.unidade_id
		WHERE i.id = $1`, in.ItemID).Scan(&paiID, &grupo, &marca, &sigla, &valorVenda)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Item")
	}
	if err != nil {
		return out, err
	}
	// preço sem regra: a tabela pedida ou a padrão (o mesmo critério de sempre)
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return out, err
	}
	casas := num.Casas(precisao.Valores, 2)
	daLoja, err := precoDaLojaTx(ctx, tx, in)
	if err != nil {
		return out, err
	}
	if daLoja != nil { // a tabela própria faz o papel da padrão na loja: escolhê-la é o mesmo que não escolher tabela
		in.TabelaID = nil
	}
	var base decimal.Decimal
	var baseTab *uuid.UUID
	var baseNome string
	err = tx.QueryRow(ctx, `SELECT p.valor, p.tabela_id, t.nome FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = $1 AND ($2::uuid IS NULL AND t.ativo OR p.tabela_id = $2) ORDER BY t.padrao DESC LIMIT 1`, in.ItemID, in.TabelaID).Scan(&base, &baseTab, &baseNome)
	switch {
	case err == nil:
		out.Encontrado = true
	case err == pgx.ErrNoRows:
		base = decimal.Zero
		if valorVenda != nil {
			base = *valorVenda
		}
		if in.TabelaID != nil { // gestaoclick-63: a tabela própria de loja sem preço para o item segue a padrão
			v, _, achou, err := PrecoNaTabela(ctx, tx, in.ItemID, in.TabelaID)
			if err != nil {
				return out, err
			}
			if achou {
				if err := tx.QueryRow(ctx, `SELECT nome FROM tabelas_preco WHERE id = $1`, *in.TabelaID).Scan(&baseNome); err != nil {
					return out, err
				}
				base, baseTab, out.Encontrado = v, in.TabelaID, true
			}
		}
	default:
		return out, err
	}
	out.TabelaID, out.TabelaNome, out.Valor, out.PrecoBase = baseTab, baseNome, precisao.UnitarioTexto(base), precisao.UnitarioTexto(base)

	// regras candidatas: só as da tabela pedida (tabela explícita nunca é trocada por regra de outra); sem tabela pedida, as da
	// padrão e das de uso «por regras» da loja
	rows, err := tx.Query(ctx, `SELECT r.id, r.tabela_id, t.nome, r.tipo_ajuste, r.valor, r.qtd_minima, r.fim, t.padrao, r.cliente_id IS NOT NULL
		FROM tabela_preco_regras r JOIN tabelas_preco t ON t.id = r.tabela_id
		WHERE r.ativo AND t.ativo
		  AND ($1::uuid IS NOT NULL AND t.id = $1 OR $1::uuid IS NULL AND (t.padrao OR (t.forma_utilizacao = 'regras'
		       AND ($2::uuid IS NULL AND NOT `+TabelaPropriaSQL("t")+` OR EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = t.id AND tl.loja_id = $2)))))
		  AND (r.inicio IS NULL OR r.inicio <= $3::date) AND (r.fim IS NULL OR r.fim >= $3::date)
		  AND r.qtd_minima <= $4::numeric
		  AND (r.cliente_id IS NULL OR r.cliente_id = $5)
		  AND CASE r.escopo
		        WHEN 'item' THEN r.item_id = $6
		        WHEN 'variacao' THEN r.item_id = $7
		        WHEN 'categoria' THEN r.grupo_id = $8
		        WHEN 'marca' THEN lower(r.marca) = $9 AND $9 <> ''
		        ELSE true END
		ORDER BY CASE r.escopo WHEN 'item' THEN 5 WHEN 'variacao' THEN 4 WHEN 'categoria' THEN 3 WHEN 'marca' THEN 2 ELSE 1 END DESC,
		         r.qtd_minima DESC, (r.cliente_id IS NOT NULL) DESC, r.prioridade DESC, r.created_at, r.id`,
		in.TabelaID, in.LojaID, data, in.Quantidade.String(), in.ClienteID, in.ItemID, paiID, grupo, marca)
	if err != nil {
		return out, err
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (regraCand, error) {
		var c regraCand
		err := r.Scan(&c.id, &c.tabela, &c.nome, &c.tipo, &c.valor, &c.qtdMin, &c.fim, &c.padraoTb, &c.doCliente)
		return c, err
	})
	if err != nil {
		return out, err
	}
	for _, c := range cands {
		// REGRAS-78: na loja com preço próprio, a promoção em percentual da tabela padrão vale sobre o preço dela e o preço
		// promocional fixo não vale. O preço fixo combinado com um cliente não é promoção e continua.
		sobreALoja := daLoja != nil && c.padraoTb
		if sobreALoja && c.tipo == "valor" && !c.doCliente {
			continue
		}
		preco := c.valor
		if c.tipo == "percentual" {
			// o ajuste é sobre o preço da própria tabela da regra; sem preço nela, vale o da base
			ref := base
			if sobreALoja {
				ref = daLoja.valor
			} else if c.tabela != num.Val(baseTab) {
				var v decimal.Decimal
				if err := tx.QueryRow(ctx, `SELECT valor FROM item_precos WHERE item_id = $1 AND tabela_id = $2`, in.ItemID, c.tabela).Scan(&v); err == nil {
					ref = v
				} else if err != pgx.ErrNoRows {
					return out, err
				}
			}
			if !ref.IsPositive() {
				continue
			}
			preco = ref.Mul(decimal.NewFromInt(100).Add(c.valor)).Div(decimal.NewFromInt(100))
		}
		preco = preco.Round(casas)
		if preco.IsNegative() {
			continue
		}
		id, tab, nome := c.id, c.tabela, c.nome
		if sobreALoja && c.tipo == "percentual" { // o preço é o da tabela da loja; a origem diz qual promoção o reduziu
			tab, nome = daLoja.tabela, daLoja.nome
		}
		out.RegraID, out.TabelaID, out.TabelaNome, out.Valor, out.Encontrado = &id, &tab, nome, precisao.UnitarioTexto(preco), true
		out.Origem = origemRegra(c, sigla)
		break
	}
	return out, nil
}

// precoLojaDoItem é o preço próprio de uma loja para o item.
type precoLojaDoItem struct {
	tabela uuid.UUID
	nome   string
	valor  decimal.Decimal
}

// precoDaLojaTx devolve o preço da loja quando ela tem tabela própria com preço para o item e nenhuma outra tabela foi escolhida.
// nil: o item segue a tabela padrão (ou a escolhida).
func precoDaLojaTx(ctx context.Context, tx pgx.Tx, in ResolverPrecoIn) (*precoLojaDoItem, error) {
	if in.LojaID == nil {
		return nil, nil
	}
	propria, err := TabelaPropriaTx(ctx, tx, *in.LojaID)
	if err != nil || propria == nil || in.TabelaID != nil && *in.TabelaID != *propria {
		return nil, err
	}
	out := precoLojaDoItem{tabela: *propria}
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT t.nome, p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = $1 AND p.tabela_id = $2`, in.ItemID, *propria), &out.nome, &out.valor)
	if err != nil || !achou {
		return nil, err
	}
	return &out, nil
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
