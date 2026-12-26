package contabilidade

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/perms"
)

// Os lançamentos contábeis do mês (baixas do financeiro e notas autorizadas e recebidas) são coletados num lugar só e servem ao CSV
// genérico (CT-03) e aos layouts do Domínio e da Alterdata (CON-07). Cada lançamento é uma partida simples: um débito e um crédito do
// mesmo valor, então os débitos sempre igualam os créditos.

// contaLanc é um lado do lançamento: Cod é o código do de-para (CT-06); vazio quando a conta ainda não foi mapeada. Rotulo é o nome
// que o CSV genérico usa no lugar do código.
type contaLanc struct{ Cod, Rotulo string }

func (c contaLanc) texto() string {
	if c.Cod != "" {
		return c.Cod
	}
	return c.Rotulo
}

// Tipos de lançamento (escolhem o histórico padrão).
const (
	lancPagar       = "pagar"
	lancReceber     = "receber"
	lancNotaSaida   = "nota_saida"
	lancNotaEntrada = "nota_entrada"
)

type lancamento struct {
	Data       time.Time
	Deb, Cred  contaLanc
	Valor      decimal.Decimal
	Hist, Doc  string
	Origem     string // rótulo do CSV genérico: financeiro, nota_saida, nota_entrada_propria, nota_entrada
	Tipo       string
	LojaID     *uuid.UUID
	CentroID   *uuid.UUID
	CentroLado string // "D" ou "C": o lado da conta de resultado, onde o centro de custo incide
}

type filtroLanc struct {
	Ini, Fim time.Time // Fim exclusivo
	Loja     *uuid.UUID
}

// coletarLancamentos lê as baixas e as notas do período. Respeita as lojas do vínculo do contador, as permissões de leitura e o filtro
// de loja (que o chamador já conferiu com perms.RequireLoja). semMapa guarda as contas da empresa que ainda não têm de-para.
func coletarLancamentos(ctx context.Context, tx pgx.Tx, f filtroLanc) (out []lancamento, semMapa map[string]bool, err error) {
	lojasOK, todasLojas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	lojasArg := nuloLojas(lojasOK)
	ini, fim := f.Ini.Format("2006-01-02"), f.Fim.Format("2006-01-02")
	mapa, err := carregarDePara(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	semMapa = map[string]bool{}
	// as contas de apoio sem de-para contam mesmo quando a empresa não liberou as notas (o resumo da exportação já contava assim)
	apoio := func(chave, padrao string) contaLanc {
		c := contaLanc{Cod: mapa.apoioOu(chave, ""), Rotulo: padrao}
		if c.Cod == "" {
			semMapa["apoio:"+chave] = true
		}
		return c
	}
	cClientes, cReceita := apoio("clientes", contaClientes), apoio("receita_vendas", contaReceita)
	cCompras, cForn := apoio("compras_estoque", contaCompras), apoio("fornecedores", contaFornecedor)
	if perms.Has(ctx, "financeiro.pagar.ver") || perms.Has(ctx, "financeiro.receber.ver") {
		rows, err := tx.Query(ctx, `SELECT b.data, l.tipo, b.valor, l.descricao, l.numero, coalesce(pc.codigo || ' ' || pc.nome, 'Sem plano de contas'), coalesce(nullif(cb.codigo_contabil, ''), cb.nome, 'Sem conta bancária'), pc.id, cb.id, l.loja_id, l.centro_custo_id
			FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id LEFT JOIN plano_contas pc ON pc.id = l.plano_conta_id LEFT JOIN contas_bancarias cb ON cb.id = b.conta_id
			WHERE b.data >= $1::date AND b.data < $2::date AND b.estornada_em IS NULL AND NOT b.sem_caixa AND l.deleted_at IS NULL AND ($4::boolean OR l.loja_id = ANY($3::uuid[])) AND ($5::uuid IS NULL OR l.loja_id = $5)
			ORDER BY b.data, l.numero, b.id`, ini, fim, lojasArg, todasLojas, f.Loja)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var data time.Time
			var tipo, desc, plano, banco string
			var v decimal.Decimal
			var num int64
			var planoID, bancoID, loja, centro *uuid.UUID
			if err := rows.Scan(&data, &tipo, &v, &desc, &num, &plano, &banco, &planoID, &bancoID, &loja, &centro); err != nil {
				rows.Close()
				return nil, nil, err
			}
			cp, cb := contaLanc{Rotulo: plano}, contaLanc{Rotulo: banco}
			if planoID != nil {
				if c, ok := mapa.plano[*planoID]; ok {
					cp.Cod = c.Cod
				} else {
					semMapa["plano:"+plano] = true
				}
			}
			if bancoID != nil {
				if c, ok := mapa.banco[*bancoID]; ok {
					cb.Cod = c.Cod
				} else {
					semMapa["banco:"+banco] = true
				}
			}
			l := lancamento{Data: data, Valor: v, Hist: desc, Doc: fmt.Sprint(num), Origem: "financeiro", LojaID: loja, CentroID: centro}
			if tipo == "pagar" {
				l.Tipo, l.Deb, l.Cred, l.CentroLado = lancPagar, cp, cb, "D"
			} else {
				l.Tipo, l.Deb, l.Cred, l.CentroLado = lancReceber, cb, cp, "C"
			}
			out = append(out, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	if perms.Has(ctx, "fiscal.notas.ver") {
		rows, err := tx.Query(ctx, `SELECT (emissao AT TIME ZONE 'America/Sao_Paulo')::date, tipo_operacao::int, total, natureza_nome, modelo::int, serie, numero, loja_id FROM notas_fiscais
			WHERE deleted_at IS NULL AND ambiente = 1 AND status = 'autorizada' AND emissao >= $1::date AND emissao < $2::date AND ($4::boolean OR loja_id = ANY($3::uuid[])) AND ($5::uuid IS NULL OR loja_id = $5)
			ORDER BY emissao, numero`, ini, fim, lojasArg, todasLojas, f.Loja)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var data time.Time
			var tipo, modelo, serie int
			var v decimal.Decimal
			var nat string
			var num int64
			var loja *uuid.UUID
			if err := rows.Scan(&data, &tipo, &v, &nat, &modelo, &serie, &num, &loja); err != nil {
				rows.Close()
				return nil, nil, err
			}
			l := lancamento{Data: data, Valor: v, Hist: nat, Doc: fmt.Sprintf("%d/%d/%d", modelo, serie, num), LojaID: loja}
			if tipo == 1 {
				l.Tipo, l.Origem, l.Deb, l.Cred = lancNotaSaida, "nota_saida", cClientes, cReceita
			} else {
				l.Tipo, l.Origem, l.Deb, l.Cred = lancNotaEntrada, "nota_entrada_propria", cCompras, cForn
			}
			out = append(out, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
		rows, err = tx.Query(ctx, `SELECT emissao, valor_total, fornecedor_nome, numero, serie, loja_id FROM notas_compras
			WHERE deleted_at IS NULL AND tipo = 'nfe' AND emissao >= $1::date AND emissao < $2::date AND ($4::boolean OR loja_id = ANY($3::uuid[])) AND ($5::uuid IS NULL OR loja_id = $5)
			ORDER BY emissao, numero`, ini, fim, lojasArg, todasLojas, f.Loja)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var data time.Time
			var v decimal.Decimal
			var forn, num, serie string
			var loja *uuid.UUID
			if err := rows.Scan(&data, &v, &forn, &num, &serie, &loja); err != nil {
				rows.Close()
				return nil, nil, err
			}
			out = append(out, lancamento{Data: data, Valor: v, Hist: "Compra de " + forn, Doc: serie + "/" + num, Origem: "nota_entrada", Tipo: lancNotaEntrada, Deb: cCompras, Cred: cForn, LojaID: loja})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	return out, semMapa, nil
}
