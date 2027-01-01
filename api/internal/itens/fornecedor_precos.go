package itens

// FOR-01: preço do fornecedor com vigência, desconto e histórico.
//
// A linha item × fornecedor (item_fornecedores, OE-12) guarda o preço por unidade de estoque, o prazo e a quantidade mínima; o FOR-01
// acrescenta o período em que o preço vale (valido_de/valido_ate; sem datas vale sempre, como antes) e o desconto percentual. O preço
// líquido é preço × (1 − desconto/100). Cada mudança de preço, desconto ou vigência vira uma linha em item_fornecedor_precos (valor
// antigo, novo e origem), nunca duplicada quando nada mudou.
//
// Este arquivo é o único dono dessa regra: a ficha do produto (salvar), o XML de entrada (estoque/compras), a tela e o MCP chamam as
// mesmas funções, e a sugestão de reposição usa PrecosVigentes + MelhorPreco (um só lugar para «o melhor preço de hoje»).

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

const (
	OrigemPrecoManual = "manual"
	OrigemPrecoXML    = "xml"
	OrigemPrecoCompra = "compra"
)

// hojeBR é o dia de hoje em Brasília, no SQL (a vigência é por dia, não por instante).
const hojeBR = `(now() AT TIME ZONE 'America/Sao_Paulo')::date`

// SQLPrecoVigente é a condição «o preço da linha `a` (item_fornecedores) existe e vale hoje».
func SQLPrecoVigente(a string) string {
	return `(` + a + `.preco IS NOT NULL AND (` + a + `.valido_de IS NULL OR ` + a + `.valido_de <= ` + hojeBR + `) AND (` + a + `.valido_ate IS NULL OR ` + a + `.valido_ate >= ` + hojeBR + `))`
}

// SQLPrecoLiquido é o preço com o desconto da linha `a`.
func SQLPrecoLiquido(a string) string {
	return `round(` + a + `.preco * (1 - coalesce(` + a + `.desconto_pct, 0) / 100), 4)`
}

// Liquido aplica o desconto percentual ao preço (4 casas, como a coluna).
func Liquido(preco decimal.Decimal, descontoPct *decimal.Decimal) decimal.Decimal {
	if descontoPct == nil {
		return preco.Round(4)
	}
	return preco.Mul(decimal.NewFromInt(100).Sub(*descontoPct)).Div(decimal.NewFromInt(100)).Round(4)
}

// ---------- Estado da linha e histórico ----------

type estadoPreco struct {
	preco, desconto     *decimal.Decimal
	validoDe, validoAte *time.Time
}

func (e estadoPreco) vazio() bool {
	return e.preco == nil && e.desconto == nil && e.validoDe == nil && e.validoAte == nil
}

func (e estadoPreco) igual(o estadoPreco) bool {
	d := func(a, b *decimal.Decimal) bool {
		return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
	}
	t := func(a, b *time.Time) bool { return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b)) }
	return d(e.preco, o.preco) && d(e.desconto, o.desconto) && t(e.validoDe, o.validoDe) && t(e.validoAte, o.validoAte)
}

func lerEstadoPreco(ctx context.Context, tx pgx.Tx, itemID, fornID uuid.UUID, travar bool) (*estadoPreco, error) {
	q := `SELECT preco, desconto_pct, valido_de, valido_ate FROM item_fornecedores WHERE item_id = $1 AND fornecedor_id = $2`
	if travar {
		q += ` FOR UPDATE`
	}
	var e estadoPreco
	err := tx.QueryRow(ctx, q, itemID, fornID).Scan(&e.preco, &e.desconto, &e.validoDe, &e.validoAte)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &e, err
}

// escreverHistoricoPreco grava a linha do histórico quando preço, desconto ou vigência mudaram (antes nil = linha nova).
func escreverHistoricoPreco(ctx context.Context, tx pgx.Tx, itemID, fornID uuid.UUID, antes *estadoPreco, depois estadoPreco, origem string) error {
	var a estadoPreco
	if antes != nil {
		a = *antes
	}
	if a.igual(depois) {
		return nil
	}
	pr := authctx.Atual(ctx)
	var usuario *uuid.UUID
	if pr.UserID != uuid.Nil {
		usuario = &pr.UserID
	}
	_, err := tx.Exec(ctx, `INSERT INTO item_fornecedor_precos (tenant_id, item_id, fornecedor_id, preco_antigo, preco_novo, desconto_antigo, desconto_novo, valido_de, valido_ate, origem, usuario_id)
		VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		itemID, fornID, a.preco, depois.preco, a.desconto, depois.desconto, depois.validoDe, depois.validoAte, origem, usuario)
	return err
}

// precosDoItem lê o estado de todas as linhas de fornecedor do item (para comparar antes e depois de salvar a ficha).
func precosDoItem(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) (map[uuid.UUID]estadoPreco, error) {
	rows, err := tx.Query(ctx, `SELECT fornecedor_id, preco, desconto_pct, valido_de, valido_ate FROM item_fornecedores WHERE item_id = $1`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]estadoPreco{}
	for rows.Next() {
		var id uuid.UUID
		var e estadoPreco
		if err := rows.Scan(&id, &e.preco, &e.desconto, &e.validoDe, &e.validoAte); err != nil {
			return nil, err
		}
		out[id] = e
	}
	return out, rows.Err()
}

// registrarMudancasPreco compara o estado salvo agora com o de antes (precosDoItem) e grava o histórico de cada fornecedor que mudou.
// A ficha do produto chama antes e depois de gravar a lista de fornecedores.
func registrarMudancasPreco(ctx context.Context, tx pgx.Tx, itemID uuid.UUID, antes map[uuid.UUID]estadoPreco, origem string) error {
	depois, err := precosDoItem(ctx, tx, itemID)
	if err != nil {
		return err
	}
	for forn, novo := range depois {
		var a *estadoPreco
		if e, ok := antes[forn]; ok {
			a = &e
		} else if novo.vazio() {
			continue
		}
		if err := escreverHistoricoPreco(ctx, tx, itemID, forn, a, novo, origem); err != nil {
			return err
		}
	}
	return nil
}

// RegistrarPrecoFornecedor atualiza só o preço (por unidade de estoque) do item no fornecedor, mantendo desconto e vigência, e guarda o
// histórico se o valor mudou. É o gancho da compra: o XML de entrada chama (origem «xml»); a compra manual pode chamar com «compra».
// Cria a ligação item × fornecedor quando ainda não existe. Preço igual ao atual não grava nada.
func RegistrarPrecoFornecedor(ctx context.Context, tx pgx.Tx, itemID, fornID uuid.UUID, preco decimal.Decimal, origem string) error {
	if !preco.IsPositive() {
		return nil
	}
	preco = preco.Round(4)
	antes, err := lerEstadoPreco(ctx, tx, itemID, fornID, true)
	if err != nil {
		return err
	}
	novo := estadoPreco{preco: &preco}
	if antes != nil {
		novo = *antes
		novo.preco = &preco
		if novo.validoAte != nil && novo.validoAte.Format("2006-01-02") < br.Hoje() { // vigência que já passou: o preço novo vale de novo
			novo.validoAte = nil
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_fornecedores (tenant_id, item_id, fornecedor_id, preco) VALUES (app_tenant(), $1, $2, $3::numeric)
		ON CONFLICT (item_id, fornecedor_id) DO UPDATE SET preco = EXCLUDED.preco, valido_ate = $4::date`, itemID, fornID, preco.String(), novo.validoAte); err != nil {
		return err
	}
	return escreverHistoricoPreco(ctx, tx, itemID, fornID, antes, novo, origem)
}

// ---------- Leitura: tabela do item, histórico e melhor preço ----------

type PrecoFornecedor struct {
	FornecedorID       uuid.UUID `json:"fornecedor_id"`
	Nome               string    `json:"nome"`
	CodigoNoFornecedor string    `json:"codigo_no_fornecedor,omitempty" required:"false"`
	Preco              string    `json:"preco,omitempty" required:"false" doc:"Preço por unidade de estoque (vazio sem a permissão de custos)"`
	DescontoPct        string    `json:"desconto_pct,omitempty" required:"false"`
	PrecoLiquido       string    `json:"preco_liquido,omitempty" required:"false" doc:"Preço com o desconto aplicado"`
	QtdMinima          string    `json:"qtd_minima,omitempty" required:"false"`
	PrazoDias          *int      `json:"prazo_dias,omitempty" required:"false"`
	ValidoDe           string    `json:"valido_de,omitempty" required:"false" doc:"AAAA-MM-DD; vazio: sem início"`
	ValidoAte          string    `json:"valido_ate,omitempty" required:"false" doc:"AAAA-MM-DD; vazio: sem fim"`
	Situacao           string    `json:"situacao" enum:"vigente,futuro,vencido,sem_preco" doc:"vigente: vale hoje; futuro: ainda não começou; vencido: já passou; sem_preco"`
	Melhor             bool      `json:"melhor" doc:"É o fornecedor de melhor preço líquido hoje para a quantidade pedida"`
}

type HistoricoPreco struct {
	FornecedorID   uuid.UUID `json:"fornecedor_id"`
	FornecedorNome string    `json:"fornecedor_nome"`
	PrecoAntigo    string    `json:"preco_antigo,omitempty" required:"false"`
	PrecoNovo      string    `json:"preco_novo,omitempty" required:"false"`
	DescontoAntigo string    `json:"desconto_antigo,omitempty" required:"false"`
	DescontoNovo   string    `json:"desconto_novo,omitempty" required:"false"`
	ValidoDe       string    `json:"valido_de,omitempty" required:"false"`
	ValidoAte      string    `json:"valido_ate,omitempty" required:"false"`
	Origem         string    `json:"origem" enum:"manual,xml,compra"`
	Usuario        string    `json:"usuario,omitempty" required:"false"`
	Em             time.Time `json:"em"`
}

type PrecosFornecedorItem struct {
	ItemID       uuid.UUID         `json:"item_id"`
	Nome         string            `json:"nome"`
	Quantidade   string            `json:"quantidade" doc:"Quantidade usada para escolher o melhor preço (a quantidade mínima de cada fornecedor tem de caber nela)"`
	VerPrecos    bool              `json:"ver_precos" doc:"Falso sem a permissão de custos: os preços e o histórico vêm vazios"`
	Fornecedores []PrecoFornecedor `json:"fornecedores"`
	Historico    []HistoricoPreco  `json:"historico"`
}

// PrecoVigente é um candidato a melhor preço: linha de fornecedor com preço que vale hoje.
type PrecoVigente struct {
	FornecedorID uuid.UUID
	Nome         string
	Preco        decimal.Decimal
	Desconto     *decimal.Decimal
	Liquido      decimal.Decimal
	QtdMinima    decimal.Decimal
	PrazoDias    *int
	ComDados     bool // a linha tem vigência ou desconto preenchidos: só ela pode tirar o lugar do fornecedor padrão
}

// FornecedoresPadrao é a regra única do fornecedor «de hoje» de cada produto, usada pela sugestão de reposição e pelo melhor preço da
// ficha: o da última compra (a mais recente em qualquer loja; se esse fornecedor foi excluído, vale o cadastrado) ou, sem compra, o
// primeiro cadastrado no produto por nome. Produto sem nenhum fica fora do mapa.
func FornecedoresPadrao(ctx context.Context, tx pgx.Tx, itemIDs []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	out := map[uuid.UUID]uuid.UUID{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `WITH ult AS (
		  SELECT DISTINCT ON (x.item_id) x.item_id, c.fornecedor_id
		  FROM compra_itens x JOIN compras c ON c.id = x.compra_id JOIN situacoes_compra s ON s.id = c.situacao_id
		  WHERE x.item_id = ANY($1) AND c.deleted_at IS NULL AND c.tipo = 'produto' AND s.exibir_listagem AND x.tipo = 'produto'
		  ORDER BY x.item_id, c.data_emissao DESC, c.created_at DESC
		), fb AS (
		  SELECT DISTINCT ON (f.item_id) f.item_id, f.fornecedor_id
		  FROM item_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id AND p.deleted_at IS NULL
		  WHERE f.item_id = ANY($1) ORDER BY f.item_id, p.nome
		)
		SELECT i.id, coalesce(pu.id, fb.fornecedor_id)
		FROM unnest($1::uuid[]) AS i(id)
		LEFT JOIN ult ON ult.item_id = i.id
		LEFT JOIN pessoas pu ON pu.id = ult.fornecedor_id AND pu.deleted_at IS NULL
		LEFT JOIN fb ON fb.item_id = i.id
		WHERE coalesce(pu.id, fb.fornecedor_id) IS NOT NULL`, itemIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item, forn uuid.UUID
		if err := rows.Scan(&item, &forn); err != nil {
			return nil, err
		}
		out[item] = forn
	}
	return out, rows.Err()
}

// FornecedorPadrao é FornecedoresPadrao para um produto só (nil sem fornecedor).
func FornecedorPadrao(ctx context.Context, tx pgx.Tx, itemID uuid.UUID) (*uuid.UUID, error) {
	m, err := FornecedoresPadrao(ctx, tx, []uuid.UUID{itemID})
	if err != nil {
		return nil, err
	}
	if id, ok := m[itemID]; ok {
		return &id, nil
	}
	return nil, nil
}

// PrecosVigentes devolve, por item, as linhas de fornecedor com preço que vale hoje (fornecedor não excluído nem bloqueado para compras, COM-02).
func PrecosVigentes(ctx context.Context, tx pgx.Tx, itemIDs []uuid.UUID) (map[uuid.UUID][]PrecoVigente, error) {
	out := map[uuid.UUID][]PrecoVigente{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT f.item_id, f.fornecedor_id, coalesce(p.razao_social, p.nome, ''), f.preco, f.desconto_pct, `+SQLPrecoLiquido("f")+`, coalesce(f.qtd_minima, 0), f.prazo_dias, (f.valido_de IS NOT NULL OR f.valido_ate IS NOT NULL OR f.desconto_pct IS NOT NULL)
		FROM item_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id AND p.deleted_at IS NULL
		WHERE f.item_id = ANY($1) AND (`+cadastros.CompraSituacaoSQL+`) <> 'bloqueado' AND `+SQLPrecoVigente("f"), itemIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var c PrecoVigente
		if err := rows.Scan(&id, &c.FornecedorID, &c.Nome, &c.Preco, &c.Desconto, &c.Liquido, &c.QtdMinima, &c.PrazoDias, &c.ComDados); err != nil {
			return nil, err
		}
		out[id] = append(out[id], c)
	}
	return out, rows.Err()
}

// MelhorPreco escolhe, entre os candidatos que atendem a quantidade, o de menor preço líquido; o empate cai no fornecedor padrão
// (o da última compra, ou o primeiro cadastrado: FornecedorPadrao) e, sem ele no empate, no de menor prazo e depois no nome. Nil sem
// candidato. Regra 11: sem vigência nem desconto preenchidos o padrão fica como hoje; um fornecedor só tira o lugar dele quando a sua
// linha tem valido_de, valido_ate ou desconto_pct (o padrão sempre concorre).
func MelhorPreco(cands []PrecoVigente, qtd decimal.Decimal, padrao *uuid.UUID) *PrecoVigente {
	ok := make([]PrecoVigente, 0, len(cands))
	for _, c := range cands {
		if !c.QtdMinima.GreaterThan(qtd) && (c.ComDados || (padrao != nil && c.FornecedorID == *padrao)) {
			ok = append(ok, c)
		}
	}
	if len(ok) == 0 {
		return nil
	}
	ehPadrao := func(c PrecoVigente) bool { return padrao != nil && c.FornecedorID == *padrao }
	prazo := func(c PrecoVigente) int {
		if c.PrazoDias == nil {
			return 1 << 20
		}
		return *c.PrazoDias
	}
	sort.SliceStable(ok, func(i, j int) bool {
		a, b := ok[i], ok[j]
		if c := a.Liquido.Cmp(b.Liquido); c != 0 {
			return c < 0
		}
		if ehPadrao(a) != ehPadrao(b) {
			return ehPadrao(a)
		}
		if prazo(a) != prazo(b) {
			return prazo(a) < prazo(b)
		}
		return a.Nome < b.Nome
	})
	return &ok[0]
}

func (s *Service) PrecosFornecedorDoItem(ctx context.Context, itemID uuid.UUID, quantidade string) (PrecosFornecedorItem, error) {
	if err := perms.Require(ctx, Produto.perm("ver")); err != nil {
		return PrecosFornecedorItem{}, err
	}
	f := apperr.Fields{}
	qtd := num.Dec(f, "quantidade", quantidade)
	if len(f) > 0 {
		return PrecosFornecedorItem{}, apperr.Invalid(f)
	}
	if qtd.IsZero() {
		qtd = decimal.NewFromInt(1)
	}
	out := PrecosFornecedorItem{ItemID: itemID, Quantidade: qtd.String(), VerPrecos: perms.PodeVerCustoItem(ctx), Fornecedores: []PrecoFornecedor{}, Historico: []HistoricoPreco{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		//nome:ok só produto (tipo = 'produto'): serviço e insumo não têm preço de fornecedor
		if err := tx.QueryRow(ctx, `SELECT nome FROM itens WHERE id = $1 AND tipo = 'produto' AND deleted_at IS NULL`, itemID).Scan(&out.Nome); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Produto")
			}
			return err
		}
		rows, err := tx.Query(ctx, `SELECT f.fornecedor_id, coalesce(p.razao_social, p.nome, ''), coalesce(f.codigo_no_fornecedor, ''), f.preco, f.desconto_pct, f.qtd_minima, f.prazo_dias, f.valido_de, f.valido_ate,
				CASE WHEN f.preco IS NULL THEN 'sem_preco' WHEN `+SQLPrecoVigente("f")+` THEN 'vigente' WHEN f.valido_de > `+hojeBR+` THEN 'futuro' ELSE 'vencido' END
			FROM item_fornecedores f JOIN pessoas p ON p.id = f.fornecedor_id WHERE f.item_id = $1 ORDER BY coalesce(p.razao_social, p.nome)`, itemID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x PrecoFornecedor
			var preco, desc, qmin *decimal.Decimal
			var de, ate *time.Time
			if err := rows.Scan(&x.FornecedorID, &x.Nome, &x.CodigoNoFornecedor, &preco, &desc, &qmin, &x.PrazoDias, &de, &ate, &x.Situacao); err != nil {
				return err
			}
			x.ValidoDe, x.ValidoAte = num.DStr(de), num.DStr(ate)
			if qmin != nil {
				x.QtdMinima = qmin.String()
			}
			if out.VerPrecos && preco != nil {
				x.Preco, x.PrecoLiquido = preco.StringFixed(4), Liquido(*preco, desc).StringFixed(4)
				if desc != nil {
					x.DescontoPct = desc.StringFixed(2)
				}
			}
			out.Fornecedores = append(out.Fornecedores, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if !out.VerPrecos {
			return nil
		}
		cands, err := PrecosVigentes(ctx, tx, []uuid.UUID{itemID})
		if err != nil {
			return err
		}
		padrao, err := FornecedorPadrao(ctx, tx, itemID)
		if err != nil {
			return err
		}
		if m := MelhorPreco(cands[itemID], qtd, padrao); m != nil {
			for i := range out.Fornecedores {
				out.Fornecedores[i].Melhor = out.Fornecedores[i].FornecedorID == m.FornecedorID
			}
		}
		h, err := tx.Query(ctx, `SELECT h.fornecedor_id, coalesce(p.razao_social, p.nome, ''), h.preco_antigo, h.preco_novo, h.desconto_antigo, h.desconto_novo, h.valido_de, h.valido_ate, h.origem, coalesce(u.nome, ''), h.em
			FROM item_fornecedor_precos h JOIN pessoas p ON p.id = h.fornecedor_id LEFT JOIN users u ON u.id = h.usuario_id
			WHERE h.item_id = $1 ORDER BY h.em DESC, h.id LIMIT 200`, itemID)
		if err != nil {
			return err
		}
		defer h.Close()
		for h.Next() {
			var x HistoricoPreco
			var pa, pn, da, dn *decimal.Decimal
			var de, ate *time.Time
			if err := h.Scan(&x.FornecedorID, &x.FornecedorNome, &pa, &pn, &da, &dn, &de, &ate, &x.Origem, &x.Usuario, &x.Em); err != nil {
				return err
			}
			x.PrecoAntigo, x.PrecoNovo, x.DescontoAntigo, x.DescontoNovo = decStr(pa, 4), decStr(pn, 4), decStr(da, 2), decStr(dn, 2)
			x.ValidoDe, x.ValidoAte = num.DStr(de), num.DStr(ate)
			out.Historico = append(out.Historico, x)
		}
		return h.Err()
	})
	return out, err
}

func decStr(d *decimal.Decimal, casas int32) string {
	if d == nil {
		return ""
	}
	return d.StringFixed(casas)
}

// ---------- Gravação ----------

type PrecoFornecedorInput struct {
	Preco       string  `json:"preco" doc:"Preço por unidade de estoque; vazio remove o preço" jsonschema:"preço por unidade de estoque; vazio remove o preço"`
	DescontoPct string  `json:"desconto_pct,omitempty" required:"false" doc:"Desconto em %, de 0 a 100; vazio: sem desconto" jsonschema:"desconto em %, de 0 a 100; vazio: sem desconto"`
	ValidoDe    string  `json:"valido_de,omitempty" required:"false" doc:"AAAA-MM-DD; vazio: sem início definido" jsonschema:"início da vigência, AAAA-MM-DD; vazio: sem início definido"`
	ValidoAte   string  `json:"valido_ate,omitempty" required:"false" doc:"AAAA-MM-DD; vazio: sem fim" jsonschema:"fim da vigência, AAAA-MM-DD; vazio: sem fim"`
	QtdMinima   *string `json:"qtd_minima,omitempty" required:"false" doc:"Quantidade mínima de pedido; ausente = não altera; vazio: limpa" jsonschema:"quantidade mínima de pedido; ausente = não altera; vazio: limpa"`
	PrazoDias   *int    `json:"prazo_dias,omitempty" required:"false" minimum:"0" maximum:"365" doc:"Prazo de entrega em dias; ausente = não altera" jsonschema:"prazo de entrega em dias; ausente = não altera"`
}

// RecusarPrecoFornecedor barra quem não vê o custo (também por regra de campo, que a permissão sozinha não considera): o preço do
// fornecedor é custo de compra, e aqui o campo vazio o apagaria.
func RecusarPrecoFornecedor(ctx context.Context) error {
	if !perms.PodeVerCustoItem(ctx) {
		return acesso.ErrCustoOculto
	}
	return nil
}

// DefinirPrecoFornecedor grava preço, desconto e vigência (substitui os três) do item no fornecedor e guarda o histórico se mudaram.
func (s *Service) DefinirPrecoFornecedor(ctx context.Context, itemID, fornID uuid.UUID, in PrecoFornecedorInput) (PrecosFornecedorItem, error) {
	if err := perms.Require(ctx, Produto.perm("editar")); err != nil {
		return PrecosFornecedorItem{}, err
	}
	if err := perms.Require(ctx, perms.VerCustoItem); err != nil { // o preço do fornecedor é custo de compra (S-08); a mesma guarda do cadastro do item
		return PrecosFornecedorItem{}, err
	}
	if err := RecusarPrecoFornecedor(ctx); err != nil {
		return PrecosFornecedorItem{}, err
	}
	f := apperr.Fields{}
	novo := estadoPreco{preco: decPtr(f, "preco", in.Preco), desconto: decPtr(f, "desconto_pct", in.DescontoPct),
		validoDe: num.Data(f, "valido_de", in.ValidoDe, false), validoAte: num.Data(f, "valido_ate", in.ValidoAte, false)}
	if novo.preco != nil && novo.preco.IsNegative() {
		f.Add("preco", "O preço não pode ser negativo.")
	}
	if novo.desconto != nil && (novo.desconto.IsNegative() || novo.desconto.GreaterThan(decimal.NewFromInt(100))) {
		f.Add("desconto_pct", "O desconto vai de 0 a 100%.")
	}
	if novo.validoDe != nil && novo.validoAte != nil && novo.validoDe.After(*novo.validoAte) {
		f.Add("valido_ate", "O fim da vigência não pode ser antes do início.")
	}
	var qmin *decimal.Decimal
	if in.QtdMinima != nil {
		qmin = decPtr(f, "qtd_minima", *in.QtdMinima)
	}
	if len(f) > 0 {
		return PrecosFornecedorItem{}, apperr.Invalid(f)
	}
	if novo.preco != nil {
		p := novo.preco.Round(4)
		novo.preco = &p
	}
	if novo.desconto != nil && novo.desconto.IsZero() {
		novo.desconto = nil
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT * FROM item_fornecedores WHERE item_id = $1 AND fornecedor_id = $2`, itemID, fornID)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "produto", itemID, "preco_fornecedor_definido", map[string]any{"fornecedor_id": fornID})
			}
		}()
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM itens WHERE id = $1 AND tipo = 'produto' AND deleted_at IS NULL`, itemID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return apperr.NotFound("Produto")
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pessoas WHERE id = $1 AND papel = 'fornecedor' AND deleted_at IS NULL`, fornID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return apperr.NotFound("Fornecedor")
		}
		antes, err := lerEstadoPreco(ctx, tx, itemID, fornID, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO item_fornecedores (tenant_id, item_id, fornecedor_id, preco, desconto_pct, valido_de, valido_ate)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6)
			ON CONFLICT (item_id, fornecedor_id) DO UPDATE SET preco = EXCLUDED.preco, desconto_pct = EXCLUDED.desconto_pct, valido_de = EXCLUDED.valido_de, valido_ate = EXCLUDED.valido_ate`,
			itemID, fornID, novo.preco, novo.desconto, novo.validoDe, novo.validoAte); err != nil {
			return err
		}
		if in.QtdMinima != nil {
			if _, err := tx.Exec(ctx, `UPDATE item_fornecedores SET qtd_minima = $3 WHERE item_id = $1 AND fornecedor_id = $2`, itemID, fornID, qmin); err != nil {
				return err
			}
		}
		if in.PrazoDias != nil {
			if _, err := tx.Exec(ctx, `UPDATE item_fornecedores SET prazo_dias = $3 WHERE item_id = $1 AND fornecedor_id = $2`, itemID, fornID, *in.PrazoDias); err != nil {
				return err
			}
		}
		return escreverHistoricoPreco(ctx, tx, itemID, fornID, antes, novo, OrigemPrecoManual)
	})
	if err != nil {
		return PrecosFornecedorItem{}, err
	}
	return s.PrecosFornecedorDoItem(ctx, itemID, "")
}
