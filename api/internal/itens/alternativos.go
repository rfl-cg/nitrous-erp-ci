package itens

// ALT-01: item alternativo (substituto sugerido). A ficha do produto lista outros itens que podem ser vendidos no lugar dele; na
// venda, quando a linha pede mais do que o saldo da loja, a tela oferece os alternativos que têm saldo. Só sugere: a troca é da
// pessoa, e a sugestão é de um nível só (o alternativo do alternativo não entra). Custo nunca vai nesta resposta.

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Quem vende também precisa ler os alternativos, para a venda oferecer o substituto.
const permLerAlternativos = permLerEmbalagens

// PodeLerAlternativos diz se a pessoa do contexto pode ver os alternativos (o catálogo de campo só os leva nesse caso).
func PodeLerAlternativos(ctx context.Context) bool {
	return acesso.PodeAcao(ctx, permLerAlternativos)
}

// Vinculo é um alternativo de um item, só com o que o catálogo de campo precisa: o resto ele resolve no próprio catálogo.
type Vinculo struct {
	ItemID     uuid.UUID
	Observacao string
}

// VinculosDe lê, em lote, os alternativos ativos de cada item (nos dois sentidos quando o vínculo diz), na ordem do nome.
func VinculosDe(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID][]Vinculo, error) {
	// o inativo vem junto: o catálogo já não o tem, e reativá-lo não mexe no item de origem (o delta perderia o vínculo)
	// x:ok sql: ladosDoVinculo recebe só literais
	rows, err := tx.Query(ctx, `SELECT v.de, a.id, v.observacao FROM (`+ladosDoVinculo("= ANY($1)")+`) v
		JOIN itens a ON a.id = v.outro AND a.deleted_at IS NULL AND a.tipo = 'produto' AND NOT a.possui_variacoes
		ORDER BY a.nome, a.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]Vinculo{}
	for rows.Next() {
		var de uuid.UUID
		var v Vinculo
		if err := rows.Scan(&de, &v.ItemID, &v.Observacao); err != nil {
			return nil, err
		}
		out[de] = append(out[de], v)
	}
	return out, rows.Err()
}

// Alternativo é um item que pode ser vendido no lugar de outro.
type Alternativo struct {
	ID              uuid.UUID `json:"id" doc:"Id do vínculo"`
	AlternativoID   uuid.UUID `json:"alternativo_id" doc:"Id do item alternativo" jsonschema:"Id do item alternativo"`
	Codigo          string    `json:"codigo"`
	Nome            string    `json:"nome"`
	Unidade         string    `json:"unidade"`
	Ativo           bool      `json:"ativo"`
	Bidirecional    bool      `json:"bidirecional" doc:"Vale também no sentido contrário (o alternativo sugere este item)" jsonschema:"Vale também no sentido contrário (o alternativo sugere este item)"`
	Observacao      string    `json:"observacao"`
	DoOutroLado     bool      `json:"do_outro_lado" doc:"Vínculo criado no outro item e marcado como nos dois sentidos"`
	Preco           string    `json:"preco" doc:"Preço de venda na tabela padrão; na loja com preço próprio, o dela"`
	Saldo           string    `json:"saldo" doc:"Saldo do alternativo na loja consultada (vazio na ficha)"`
	CobreQuantidade bool      `json:"cobre_quantidade" doc:"O saldo atende a quantidade pedida"`
}

// AlternativosItem é o bloco «Alternativos» da ficha.
type AlternativosItem struct {
	ItemID       uuid.UUID     `json:"item_id"`
	Alternativos []Alternativo `json:"alternativos"`
}

// AlternativoInput é o que se grava ao ligar ou editar um alternativo.
type AlternativoInput struct {
	AlternativoID uuid.UUID `json:"alternativo_id" doc:"Item substituto" jsonschema:"id (uuid) do item substituto"`
	Bidirecional  bool      `json:"bidirecional,omitempty" required:"false" doc:"Vale também no sentido contrário" jsonschema:"true: vale também no sentido contrário"`
	Observacao    string    `json:"observacao,omitempty" required:"false" maxLength:"200" doc:"Ex.: mesma fragrância, 500 ml" jsonschema:"Ex.: mesma fragrância, 500 ml"`
}

// AlternativasComSaldo é a resposta da venda: alternativos do item com saldo na loja.
type AlternativasComSaldo struct {
	ItemID       uuid.UUID     `json:"item_id"`
	LojaID       uuid.UUID     `json:"loja_id"`
	Saldo        string        `json:"saldo" doc:"Saldo do item pedido na loja que pode ser vendido (sem o lote vencido que o produto bloqueia)"`
	Falta        bool          `json:"falta" doc:"A quantidade pedida excede o saldo (ou o item está inativo)"`
	Alternativas []Alternativo `json:"alternativas"`
}

// ladosDoVinculo lê os vínculos dos itens que passam em `cond` (`= $1` ou `= ANY($1)`), nos dois sentidos quando o vínculo diz.
func ladosDoVinculo(cond string) string {
	return `SELECT id, item_id AS de, alternativo_id AS outro, bidirecional, observacao, false AS do_outro_lado FROM item_alternativos WHERE item_id ` + cond + `
	  UNION ALL
	  SELECT id, alternativo_id, item_id, bidirecional, observacao, true FROM item_alternativos WHERE alternativo_id ` + cond + ` AND bidirecional`
}

// VinculosDeSQL são os vínculos de um item só (`expr` é uma coluna de uuid da consulta de fora), para um JOIN LATERAL: cada lado usa o
// seu índice. Correlacionar a tabela inteira (`VinculosSQL`) por fora lê todos os vínculos a cada linha (CAMPO-03).
func VinculosDeSQL(expr string) string { return ladosDoVinculo("= " + expr) }

// VinculosSQL é a tabela derivada de todos os vínculos (`de` → `outro`), já nos dois sentidos quando o vínculo diz.
func VinculosSQL() string { return ladosDoVinculo("IS NOT NULL") }

// precoAlternativoSQL é o preço do alternativo (apelido `a`) fora da loja com tabela própria.
const precoAlternativoSQL = `coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id AND t.padrao AND t.ativo WHERE p.item_id = a.id LIMIT 1), a.valor_venda, 0)`

// sqlAlternativos monta a leitura; `preco` vem de PrecoNaLojaSQL sobre precoAlternativoSQL.
func sqlAlternativos(preco string) string {
	return `
SELECT v.id, a.id, a.codigo, a.nome, coalesce(u.sigla, ''), a.ativo, v.bidirecional, v.observacao, v.do_outro_lado,
       app_casas(` + preco + `, 2)::text,
       ` + movimento.SaldoLojaSQL("a.id", "$2") + `,
       ` + movimento.VencidoBloqueadoSQL("a.id", "$2", "$3") + `
FROM (` + ladosDoVinculo("= $1") + `) v
JOIN itens a ON a.id = v.outro AND a.deleted_at IS NULL
LEFT JOIN unidades u ON u.id = a.unidade_id
ORDER BY a.nome`
}

func lerAlternativos(ctx context.Context, tx pgx.Tx, itemID, loja uuid.UUID, comSaldo bool, pedido decimal.Decimal) ([]Alternativo, error) {
	// na loja com preço próprio, o preço é o dela; na ficha (sem loja para o saldo), vale a loja da sessão
	lojaPreco := loja
	if lojaPreco == uuid.Nil {
		lojaPreco = authctx.Atual(ctx).LojaID
	}
	propria, err := TabelaPropriaTx(ctx, tx, lojaPreco)
	if err != nil {
		return nil, err
	}
	preco, args := PrecoNaLojaSQL(propria, "a.id", precoAlternativoSQL, []any{itemID, loja, br.Hoje()})
	// x:ok sql: preco é literal mais o $n de db.Condicoes (PrecoNaLojaSQL)
	rows, err := tx.Query(ctx, sqlAlternativos(preco), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alternativo{}
	for rows.Next() {
		var a Alternativo
		var saldo, vencido decimal.Decimal
		if err := rows.Scan(&a.ID, &a.AlternativoID, &a.Codigo, &a.Nome, &a.Unidade, &a.Ativo, &a.Bidirecional, &a.Observacao, &a.DoOutroLado, &a.Preco, &saldo, &vencido); err != nil {
			return nil, err
		}
		if comSaldo {
			saldo = saldo.Sub(vencido) // lote vencido que o produto bloqueia não é saldo para vender (ALT-01b)
			if !a.Ativo || !saldo.IsPositive() {
				continue // inativo ou sem saldo na loja não é oferecido
			}
			a.Saldo = num.TextoComCasas(saldo, 3)
			a.CobreQuantidade = saldo.GreaterThanOrEqual(pedido)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if comSaldo { // quem cobre a quantidade pedida vem primeiro
		cobre, resto := []Alternativo{}, []Alternativo{}
		for _, a := range out {
			if a.CobreQuantidade {
				cobre = append(cobre, a)
			} else {
				resto = append(resto, a)
			}
		}
		out = append(cobre, resto...)
	}
	return out, nil
}

// AlternativosDoItem lê o bloco «Alternativos» da ficha.
func (s *Service) AlternativosDoItem(ctx context.Context, itemID uuid.UUID) (AlternativosItem, error) {
	if err := perms.Require(ctx, permLerAlternativos); err != nil {
		return AlternativosItem{}, err
	}
	out := AlternativosItem{ItemID: itemID}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return fichaAlternativos(ctx, tx, &out)
	})
	return out, err
}

func fichaAlternativos(ctx context.Context, tx pgx.Tx, out *AlternativosItem) error {
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM itens WHERE id = $1 AND tipo = 'produto' AND deleted_at IS NULL)`, out.ItemID).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		return apperr.NotFound("Produto")
	}
	var err error
	out.Alternativos, err = lerAlternativos(ctx, tx, out.ItemID, uuid.Nil, false, decimal.Zero)
	return err
}

// AlternativasComSaldoDoItem é a leitura da venda: os alternativos com saldo na loja (a do usuário, se não vier), quando falta saldo
// para `quantidade` (em unidades base). O saldo é o de `item_lojas.atual`, o mesmo que a linha de venda mostra.
func (s *Service) AlternativasComSaldoDoItem(ctx context.Context, itemID, lojaID uuid.UUID, quantidade string) (AlternativasComSaldo, error) {
	if err := perms.Require(ctx, permLerAlternativos); err != nil {
		return AlternativasComSaldo{}, err
	}
	pedido, err := quantidadePedida(quantidade)
	if err != nil {
		return AlternativasComSaldo{}, err
	}
	out := AlternativasComSaldo{ItemID: itemID, Alternativas: []Alternativo{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, lojaID)
		if err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		out.LojaID = loja
		var saldo, vencido decimal.Decimal
		var ativo bool
		err = tx.QueryRow(ctx, `SELECT i.ativo, `+movimento.SaldoLojaSQL("i.id", "$2")+`, `+movimento.VencidoBloqueadoSQL("i.id", "$2", "$3")+`
			FROM itens i WHERE i.id = $1 AND i.tipo = 'produto' AND i.deleted_at IS NULL`, itemID, loja, br.Hoje()).Scan(&ativo, &saldo, &vencido)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Produto")
		}
		if err != nil {
			return err
		}
		saldo = saldo.Sub(vencido) // o mesmo saldo vendável que o aparelho responde sem sinal
		out.Saldo = num.TextoComCasas(saldo, 3)
		out.Falta = !ativo || pedido.GreaterThan(saldo)
		out.Alternativas, err = lerAlternativos(ctx, tx, itemID, loja, true, pedido)
		return err
	})
	return out, err
}

// SalvarAlternativo liga (id vazio) ou edita o vínculo de um alternativo.
func (s *Service) SalvarAlternativo(ctx context.Context, itemID, id uuid.UUID, in AlternativoInput) (AlternativosItem, error) {
	if err := perms.Require(ctx, "itens.produtos.editar"); err != nil {
		return AlternativosItem{}, err
	}
	in.Observacao = strings.TrimSpace(in.Observacao)
	if len([]rune(in.Observacao)) > 200 {
		return AlternativosItem{}, apperr.Invalid(map[string]string{"observacao": "Use até 200 caracteres."})
	}
	out := AlternativosItem{ItemID: itemID}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if id == uuid.Nil {
			if in.AlternativoID == itemID {
				return apperr.Invalid(map[string]string{"alternativo_id": "Um item não pode ser alternativo de si mesmo."})
			}
			// confere: os dois itens são produtos da empresa (a RLS esconde os de outras) e o alternativo não é produto-pai de variações
			var n int
			var pai bool
			if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(bool_or(possui_variacoes AND id = $2), false) FROM itens WHERE id IN ($1, $2) AND tipo = 'produto' AND deleted_at IS NULL`, itemID, in.AlternativoID).Scan(&n, &pai); err != nil {
				return err
			}
			if n != 2 {
				return apperr.NotFound("Produto")
			}
			if pai {
				return apperr.Invalid(map[string]string{"alternativo_id": "Escolha uma das variações, não o produto com variações."})
			}
			var ja bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item_alternativos WHERE (item_id = $1 AND alternativo_id = $2) OR (item_id = $2 AND alternativo_id = $1))`, itemID, in.AlternativoID).Scan(&ja); err != nil {
				return err
			}
			if ja {
				return apperr.Invalid(map[string]string{"alternativo_id": "Este item já é alternativo."})
			}
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO item_alternativos (id, tenant_id, item_id, alternativo_id, bidirecional, observacao) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
				id, itemID, in.AlternativoID, in.Bidirecional, in.Observacao); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, string(Produto), itemID, "alternativo_ligado", map[string]any{"alternativo_id": in.AlternativoID.String(), "bidirecional": in.Bidirecional}); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE item_alternativos SET bidirecional = $3, observacao = $4, updated_at = now() WHERE id = $1 AND (item_id = $2 OR alternativo_id = $2)`,
				id, itemID, in.Bidirecional, in.Observacao)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("Alternativo")
			}
			if err := audit.Log(ctx, tx, string(Produto), itemID, "alternativo_alterado", map[string]any{"vinculo": id.String(), "bidirecional": in.Bidirecional}); err != nil {
				return err
			}
		}
		return fichaAlternativos(ctx, tx, &out)
	})
	return out, err
}

// ExcluirAlternativo desfaz o vínculo (de qualquer um dos dois lados).
func (s *Service) ExcluirAlternativo(ctx context.Context, itemID, id uuid.UUID) (AlternativosItem, error) {
	if err := perms.Require(ctx, "itens.produtos.editar"); err != nil {
		return AlternativosItem{}, err
	}
	out := AlternativosItem{ItemID: itemID}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM item_alternativos WHERE id = $1 AND (item_id = $2 OR alternativo_id = $2)`, id, itemID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Alternativo")
		}
		if err := audit.Log(ctx, tx, string(Produto), itemID, "alternativo_removido", map[string]any{"vinculo": id.String()}); err != nil {
			return err
		}
		return fichaAlternativos(ctx, tx, &out)
	})
	return out, err
}

// quantidadePedida lê a quantidade digitada na venda por num.Texto («1.234,5» ou «1234.5»; DUP-121). Vazio vale 1.
func quantidadePedida(quantidade string) (decimal.Decimal, error) {
	if strings.TrimSpace(quantidade) == "" {
		return decimal.NewFromInt(1), nil
	}
	d, ok := num.Texto(quantidade)
	if !ok || !d.IsPositive() {
		return decimal.Zero, apperr.Invalid(map[string]string{"quantidade": num.MsgQuantidadePositiva})
	}
	return d, nil
}
