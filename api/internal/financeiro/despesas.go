package financeiro

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/db"
)

// Despesa é uma parcela de despesa (lançamento a pagar) já com a linha do rateio, nos mesmos fatos e na mesma base da DRE
// (LX-14e): por caixa, é o principal de cada baixa na data da baixa; por competência, é o total do lançamento na data de
// competência. Juros, descontos e tarifas das baixas ficam de fora (na DRE são categorias próprias). Transferências entre
// contas, cancelados e excluídos não entram. O valor é positivo, salvo o estorno de compra no cartão, que abate (negativo).
//
// FIN-04: a conta a pagar da fatura do cartão não é despesa (nem a baixa dela, nem o total pela competência): a despesa são os itens
// da fatura (fatosCartao, os mesmos da DRE). Cada item vira uma Despesa com LancamentoID = o id do item, Fornecedor = a pessoa do item
// ou «Cartão <nome>» (sem FornecedorID) e a descrição do item.
type Despesa struct {
	LancamentoID uuid.UUID
	Data         time.Time
	Valor        decimal.Decimal
	PlanoID      uuid.UUID
	Plano        string // «codigo nome»
	CentroID     *uuid.UUID
	Centro       string
	// FornecedorID é a pessoa (ou o funcionário) do lançamento; vazio quando o lançamento não tem entidade.
	FornecedorID *uuid.UUID
	Fornecedor   string
	Descricao    string
}

// FiltroDespesas pede as despesas de um período (datas inclusivas). Lojas já vêm resolvidas pelo chamador (perms.FiltroLojas).
type FiltroDespesas struct {
	Lojas          []uuid.UUID
	FiltrarLojas   bool
	De, Ate        time.Time
	PorCompetencia bool
}

// Despesas lê os fatos da DRE (fatosBaixas e fatosLancamentos) restritos ao que é pagamento e devolve uma Despesa por linha
// do rateio, na ordem de data. Roda na transação do chamador (RLS ativo); a permissão é conferida por quem chama.
func Despesas(ctx context.Context, tx pgx.Tx, f FiltroDespesas) ([]Despesa, error) {
	b := db.NovasCondicoes("l.deleted_at IS NULL", "l.cancelado_em IS NULL", "l.tipo = 'pagar'", "l.origem <> 'transferencia'", "l.origem <> '"+origemFatura+"'")
	if f.FiltrarLojas {
		lojas := f.Lojas
		if lojas == nil {
			lojas = []uuid.UUID{}
		}
		b.Add("l.loja_id = ANY(?)", lojas)
	}
	var fatos []fatoDRE
	var err error
	if f.PorCompetencia {
		b.AddArgs("l.competencia >= ?1 AND l.competencia <= ?2", f.De, f.Ate)
		fatos, err = fatosLancamentos(ctx, tx, `l.competencia`, `l.valor + l.juros - l.desconto`, strings.Join(b.Onde, " AND "), b.Args)
	} else {
		b.AddArgs("b.data >= ?1 AND b.data <= ?2", f.De, f.Ate)
		fatos, err = fatosBaixas(ctx, tx, strings.Join(b.Onde, " AND "), b.Args)
	}
	if err != nil {
		return nil, err
	}
	info, err := infoDespesas(ctx, tx, fatos, f.PorCompetencia)
	if err != nil {
		return nil, err
	}
	lojasCartao := f.Lojas
	if lojasCartao == nil {
		lojasCartao = []uuid.UUID{} // nil iria como NULL e o ANY() não acharia nada: quem filtra sem lojas não vê item algum
	}
	itensCartao, err := fatosCartao(ctx, tx, f.PorCompetencia, f.De, f.Ate, lojasCartao, f.FiltrarLojas, "")
	if err != nil {
		return nil, err
	}
	infoCartao, err := infoItensCartao(ctx, tx, itensCartao)
	if err != nil {
		return nil, err
	}
	planos, centros, err := nomesClassificacao(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := []Despesa{}
	for _, ft := range append(fatos, itensCartao...) {
		inf, doCartao := info[ft.id], false
		if i, ok := infoCartao[ft.id]; ok {
			inf, doCartao = i, true
		}
		for i, parte := range repartir(ft.total, ft.pesos()) {
			if parte.IsZero() {
				continue
			}
			if doCartao && ft.tipo == Receber { // estorno de compra: abate a despesa
				parte = parte.Neg()
			}
			l := ft.linhas[i]
			d := Despesa{LancamentoID: inf.lancamento, Data: ft.data, Valor: parte, PlanoID: l.plano, Plano: planos[l.plano], CentroID: l.centro,
				FornecedorID: inf.entidade, Fornecedor: inf.nome, Descricao: inf.descricao}
			if l.centro != nil {
				d.Centro = centros[*l.centro]
			}
			out = append(out, d)
		}
	}
	return out, nil
}

type infoDespesa struct {
	lancamento uuid.UUID
	entidade   *uuid.UUID
	nome       string
	descricao  string
}

// infoDespesas liga cada fato (baixa ou lançamento) ao lançamento, à entidade e à descrição.
func infoDespesas(ctx context.Context, tx pgx.Tx, fatos []fatoDRE, porCompetencia bool) (map[uuid.UUID]infoDespesa, error) {
	out := map[uuid.UUID]infoDespesa{}
	if len(fatos) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(fatos))
	for i, ft := range fatos {
		ids[i] = ft.id
	}
	chave, origem := "l.id", "lancamentos l"
	if !porCompetencia {
		chave, origem = "b.id", "lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id"
	}
	rows, err := tx.Query(ctx, `SELECT `+chave+`, l.id, coalesce(l.pessoa_id, l.funcionario_id), coalesce(nullif(p.razao_social,''), nullif(p.nome,''), fu.nome, ''), l.descricao
		FROM `+origem+` LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id
		WHERE `+chave+` = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k uuid.UUID
		var i infoDespesa
		if err := rows.Scan(&k, &i.lancamento, &i.entidade, &i.nome, &i.descricao); err != nil {
			return nil, err
		}
		out[k] = i
	}
	return out, rows.Err()
}

// infoItensCartao liga cada item de fatura (fatosCartao) à pessoa do item, ou ao nome do cartão quando o item não tem pessoa.
func infoItensCartao(ctx context.Context, tx pgx.Tx, fatos []fatoDRE) (map[uuid.UUID]infoDespesa, error) {
	out := map[uuid.UUID]infoDespesa{}
	if len(fatos) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(fatos))
	for i, ft := range fatos {
		ids[i] = ft.id
	}
	rows, err := tx.Query(ctx, `SELECT i.id, i.pessoa_id, coalesce(nullif(p.razao_social,''), nullif(p.nome,''), 'Cartão ' || c.nome), i.descricao
		FROM cartao_itens i JOIN cartoes c ON c.id = i.cartao_id LEFT JOIN pessoas p ON p.id = i.pessoa_id WHERE i.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var i infoDespesa
		if err := rows.Scan(&i.lancamento, &i.entidade, &i.nome, &i.descricao); err != nil {
			return nil, err
		}
		out[i.lancamento] = i
	}
	return out, rows.Err()
}

func nomesClassificacao(ctx context.Context, tx pgx.Tx) (planos, centros map[uuid.UUID]string, err error) {
	planos, centros = map[uuid.UUID]string{}, map[uuid.UUID]string{}
	for _, q := range []struct {
		sql  string
		dest map[uuid.UUID]string
	}{{`SELECT id, codigo || ' ' || nome FROM plano_contas`, planos}, {`SELECT id, nome FROM centros_custo`, centros}} {
		rows, err := tx.Query(ctx, q.sql)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var id uuid.UUID
			var nome string
			if err := rows.Scan(&id, &nome); err != nil {
				rows.Close()
				return nil, nil, err
			}
			q.dest[id] = nome
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	return planos, centros, nil
}
