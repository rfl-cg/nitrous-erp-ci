package vendas

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// COMIS-01, parte 2: a prévia e o fechamento. A prévia roda o MESMO cálculo do relatório (ComissoesTx) e soma o que o relatório do
// período não enxerga sozinho: vendas e devoluções que chegaram depois de o período delas ser fechado («tardias») e o saldo a
// descontar de fechamentos anteriores que terminaram negativos.

// FechamentoPreviaVendedor é o que seria congelado para um vendedor.
type FechamentoPreviaVendedor struct {
	VendedorID    uuid.UUID           `json:"vendedor_id"`
	Nome          string              `json:"nome"`
	Percentual    string              `json:"percentual"`
	Liberacao     string              `json:"liberacao" enum:"integral,parcial"`
	Bruto         string              `json:"bruto" doc:"Comissão das vendas ainda não fechadas (as do período e as lançadas tarde em período já fechado)"`
	Estornos      string              `json:"estornos" doc:"Comissão devolvida por devoluções ainda não descontadas (positiva)"`
	SaldoAnterior string              `json:"saldo_anterior" doc:"Saldo a descontar de fechamentos anteriores que terminaram negativos (positivo)"`
	Total         string              `json:"total" doc:"Bruto menos estornos menos saldo anterior: o valor da conta a pagar (negativo = sem saldo)"`
	Situacao      string              `json:"situacao" enum:"fechar,sem_saldo,ja_fechado,vazio" doc:"fechar = gera conta a pagar; sem_saldo = o total é zero ou negativo: nada é pago e o valor fica como saldo a descontar no próximo fechamento; ja_fechado = o período se sobrepõe a um fechamento do vendedor «ao receber»; vazio: nada a fechar"`
	Motivo        string              `json:"motivo,omitempty"`
	Avisos        []string            `json:"avisos" doc:"Pontos de atenção: recebimento em período já fechado, baixa estornada depois do fechamento, intervalo sem fechar"`
	Vendas        []ComissaoVenda     `json:"vendas"`
	Devolucoes    []ComissaoDevolucao `json:"devolucoes"`
	// JaFechadas conta as vendas do período que já estão num fechamento (não entram de novo).
	JaFechadas int `json:"ja_fechadas"`
	// Tardias conta as vendas e devoluções de períodos já fechados que entram agora.
	Tardias int `json:"tardias"`
}

type PreviaFechamento struct {
	De         string                     `json:"de"`
	Ate        string                     `json:"ate"`
	Vendedores []FechamentoPreviaVendedor `json:"vendedores"`
	Total      string                     `json:"total" doc:"Soma das contas a pagar que seriam geradas"`
	QtdFechar  int                        `json:"qtd_fechar" doc:"Quantos vendedores virariam conta a pagar"`
}

type ResultadoFechamento struct {
	Fechamentos   []FechamentoComissao       `json:"fechamentos"`
	SaldosGerados int                        `json:"saldos_gerados" doc:"Vendedores sem saldo no período: o valor permanece como saldo a descontar no próximo fechamento"`
	Ignorados     []FechamentoPreviaVendedor `json:"ignorados" doc:"Vendedores sem conta a pagar gerada (sem saldo, já fechados ou vazios)"`
	Total         string                     `json:"total"`
}

// exigirFechar confere a permissão de fechar e, de antemão, as do Financeiro que a conta a pagar exige (com a explicação do 403).
func exigirFechar(ctx context.Context, financeira string) error {
	if err := perms.Require(ctx, permComissoesFechar); err != nil {
		return err
	}
	if err := perms.Require(ctx, permComissoesTodos); err != nil {
		return err
	}
	if !perms.Has(ctx, financeira) {
		return apperr.Forbidden("Fechar ou desfazer comissões altera uma conta a pagar:  além de «Fechar comissões», você precisa da permissão do Financeiro «" + financeira + "».")
	}
	return nil
}

type tardiasVendedor struct {
	vendas []ComissaoVenda
	devs   []ComissaoDevolucao
}

// tardias acha, para todos os vendedores, o que ainda não foi fechado mas pertence a um período já fechado do vendedor: devoluções
// feitas depois do fechamento (descontam agora) e, só na liberação integral, vendas lançadas ou concretizadas depois (entram agora).
// Os valores saem do MESMO cálculo do relatório, no dia de cada item.
func tardias(ctx context.Context, tx pgx.Tx, de time.Time, vendedores []uuid.UUID) (map[uuid.UUID]*tardiasVendedor, error) {
	candidatos := map[uuid.UUID]bool{}
	var minD, maxD time.Time
	var filtro any
	if len(vendedores) > 0 {
		filtro = vendedores
	}
	marca := func(rows pgx.Rows, err error) error {
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var dia time.Time
			if err := rows.Scan(&id, &dia); err != nil {
				return err
			}
			candidatos[id] = true
			if minD.IsZero() || dia.Before(minD) {
				minD = dia
			}
			if dia.After(maxD) {
				maxD = dia
			}
		}
		return rows.Err()
	}
	// A mesma expressão de data do cálculo (V-06): created_at::date da devolução e coalesce(data_venda, created_at::date) da venda.
	// «Período fechado» vale também para o período de um saldo a descontar (comissao_saldos).
	if err := marca(tx.Query(ctx, `SELECT d.id, d.created_at::date FROM devolucoes d JOIN pedidos p ON p.id = d.pedido_id
		JOIN `+periodosFechadosSQL+` f ON f.vendedor_id = p.vendedor_id AND d.created_at::date BETWEEN f.periodo_de AND f.periodo_ate
		WHERE d.situacao = 'concluida' AND d.created_at::date < $1 AND d.created_at > f.fechado_em AND ($2::uuid[] IS NULL OR p.vendedor_id = ANY($2))
		  AND NOT EXISTS (SELECT 1 FROM comissao_fechamento_itens i WHERE i.estorno_de_devolucao_id = d.id AND i.desfeito_em IS NULL)`, de, filtro)); err != nil {
		return nil, err
	}
	if err := marca(tx.Query(ctx, `SELECT p.id, coalesce(p.data_venda, p.created_at::date) FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id
		JOIN funcionarios fu ON fu.id = p.vendedor_id AND fu.comissao_liberacao = 'integral'
		JOIN `+periodosFechadosSQL+` f ON f.vendedor_id = p.vendedor_id AND coalesce(p.data_venda, p.created_at::date) BETWEEN f.periodo_de AND f.periodo_ate
		WHERE p.etapa = 'venda' AND p.deleted_at IS NULL AND s.lanca_financeiro AND coalesce(p.data_venda, p.created_at::date) < $1 AND ($2::uuid[] IS NULL OR p.vendedor_id = ANY($2))
		  AND NOT EXISTS (SELECT 1 FROM comissao_fechamento_itens i WHERE i.pedido_id = p.id AND i.estorno_de_devolucao_id IS NULL AND i.desfeito_em IS NULL)`, de, filtro)); err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*tardiasVendedor{}
	if len(candidatos) == 0 {
		return out, nil
	}
	fl := FiltroComissoes{De: minD.Format("2006-01-02"), Ate: maxD.Format("2006-01-02"), LojaID: "todas"}
	if len(vendedores) == 1 {
		fl.VendedorID = vendedores[0].String()
	}
	// Uma chamada do MESMO cálculo para a faixa inteira; só ficam os itens candidatos.
	rel, err := ComissoesTx(ctx, tx, fl)
	if err != nil {
		return nil, err
	}
	get := func(id uuid.UUID) *tardiasVendedor {
		t := out[id]
		if t == nil {
			t = &tardiasVendedor{}
			out[id] = t
		}
		return t
	}
	for _, v := range rel.Vendedores {
		for _, venda := range v.Vendas {
			if candidatos[venda.PedidoID] && v.Liberacao == "integral" {
				get(v.VendedorID).vendas = append(get(v.VendedorID).vendas, venda)
			}
		}
		for _, dev := range v.Devolucoes {
			if candidatos[dev.DevolucaoID] {
				get(v.VendedorID).devs = append(get(v.VendedorID).devs, dev)
			}
		}
	}
	return out, nil
}

// periodosFechadosSQL: os períodos já tratados de cada vendedor: fechamentos ativos e períodos que viraram saldo a descontar.
const periodosFechadosSQL = "(SELECT vendedor_id, periodo_de, periodo_ate, fechado_em FROM comissao_fechamentos WHERE desfeito_em IS NULL UNION ALL SELECT vendedor_id, periodo_de, periodo_ate, gerado_em FROM comissao_saldos)"

// saldosAbertos: o saldo a descontar de cada vendedor (fechamentos anteriores que terminaram negativos e ainda não foram descontados).
func saldosAbertos(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]decimal.Decimal, error) {
	rows, err := tx.Query(ctx, `SELECT vendedor_id, sum(valor) FROM comissao_saldos WHERE consumido_fechamento_id IS NULL AND substituido_por IS NULL GROUP BY vendedor_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[uuid.UUID]decimal.Decimal{}
	for rows.Next() {
		var id uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		if v.IsPositive() {
			m[id] = v
		}
	}
	return m, rows.Err()
}

// avisosAoReceber (M1): na liberação «ao receber» a comissão depende das baixas. Recebimento com data dentro de um período já fechado
// (lançado depois do fechamento) e baixa estornada depois do fechamento não entram em nenhum fechamento sozinhos: avisa o valor e o vendedor.
func avisosAoReceber(ctx context.Context, tx pgx.Tx) (map[uuid.UUID][]string, error) {
	out := map[uuid.UUID][]string{}
	rows, err := tx.Query(ctx, `SELECT p.vendedor_id, fu.nome,
			coalesce(sum(b.valor) FILTER (WHERE b.estornada_em IS NULL AND b.created_at > f.fechado_em), 0),
			coalesce(sum(b.valor) FILTER (WHERE b.estornada_em IS NOT NULL AND b.estornada_em > f.fechado_em AND b.created_at <= f.fechado_em), 0)
		FROM lancamento_baixas b JOIN lancamentos x ON x.id = b.lancamento_id AND x.origem = 'venda' AND x.tipo = 'receber' AND x.deleted_at IS NULL AND x.cancelado_em IS NULL
		JOIN pedidos p ON p.id = x.origem_id JOIN funcionarios fu ON fu.id = p.vendedor_id AND fu.comissao_liberacao = 'parcial'
		JOIN `+periodosFechadosSQL+` f ON f.vendedor_id = p.vendedor_id AND b.data BETWEEN f.periodo_de AND f.periodo_ate
		GROUP BY p.vendedor_id, fu.nome`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var nome string
		var tarde, estornada decimal.Decimal
		if err := rows.Scan(&id, &nome, &tarde, &estornada); err != nil {
			return nil, err
		}
		if tarde.IsPositive() {
			out[id] = append(out[id], fmt.Sprintf("%s: %s recebidos com data dentro de um período já fechado (lançados depois do fechamento) não entram em nenhum fechamento; confira a comissão deles com o Financeiro.", nome, br.Reais(tarde)))
		}
		if estornada.IsPositive() {
			out[id] = append(out[id], fmt.Sprintf("%s: %s em baixas foram estornados depois do fechamento; a comissão já paga sobre eles não é devolvida automaticamente.", nome, br.Reais(estornada)))
		}
	}
	return out, rows.Err()
}

// avisoIntervalo: o último período fechado do vendedor não termina no dia anterior ao início do novo.
func avisoIntervalo(ctx context.Context, tx pgx.Tx, vendedor uuid.UUID, de time.Time) (string, error) {
	var ultimo *time.Time
	if err := tx.QueryRow(ctx, `SELECT max(ate) FROM (SELECT periodo_ate AS ate FROM comissao_fechamentos WHERE vendedor_id = $1 AND desfeito_em IS NULL AND periodo_ate < $2
		UNION ALL SELECT periodo_ate FROM comissao_saldos WHERE vendedor_id = $1 AND periodo_ate < $2) t`, vendedor, de).Scan(&ultimo); err != nil {
		return "", err
	}
	if ultimo == nil || !ultimo.AddDate(0, 0, 1).Before(de) {
		return "", nil
	}
	return fmt.Sprintf("Há um intervalo sem fechamento:  o último fechamento deste vendedor termina em %s e este começa em %s. Vendas e recebimentos desses dias não estão em nenhum fechamento.",
		br.DataBRDe(*ultimo), br.DataBRDe(de)), nil
}

// fechamentoSobreposto devolve o motivo quando o vendedor «ao receber» já tem fechamento (ou saldo) que cobre parte do período.
func fechamentoSobreposto(ctx context.Context, tx pgx.Tx, vendedor uuid.UUID, de, ate time.Time) (string, error) {
	var d, a time.Time
	err := tx.QueryRow(ctx, `SELECT periodo_de, periodo_ate FROM (
			SELECT periodo_de, periodo_ate FROM comissao_fechamentos WHERE vendedor_id = $1 AND desfeito_em IS NULL
			UNION ALL SELECT periodo_de, periodo_ate FROM comissao_saldos WHERE vendedor_id = $1) t
		WHERE periodo_de <= $3 AND periodo_ate >= $2 ORDER BY periodo_de LIMIT 1`, vendedor, de, ate).Scan(&d, &a)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Já existe um fechamento deste vendedor de %s a %s que cobre parte do período (a comissão «ao receber» depende das baixas do período). Desfaça-o ou escolha outro período.", br.DataBRDe(d), br.DataBRDe(a)), nil
}

func previaFechamentoTx(ctx context.Context, tx pgx.Tx, de, ate, vendedorID string, vendedores []uuid.UUID) (PreviaFechamento, error) {
	out := PreviaFechamento{Vendedores: []FechamentoPreviaVendedor{}, Total: "0.00"}
	f := apperr.Fields{}
	dt, at := periodoFechamento(f, de, ate)
	if err := f.Err(); err != nil {
		return out, err
	}
	out.De, out.Ate = dt.Format("2006-01-02"), at.Format("2006-01-02")
	// O MESMO cálculo do relatório de comissões (V-06): nada é recalculado aqui.
	rel, err := ComissoesTx(ctx, tx, FiltroComissoes{De: out.De, Ate: out.Ate, VendedorID: vendedorID, LojaID: "todas"})
	if err != nil {
		return out, err
	}
	fechadas, err := vendasFechadas(ctx, tx)
	if err != nil {
		return out, err
	}
	estFechados, err := estornosFechados(ctx, tx)
	if err != nil {
		return out, err
	}
	filtro := map[uuid.UUID]bool{}
	for _, id := range vendedores {
		filtro[id] = true
	}
	campos := apperr.Fields{}
	if id, ok := db.IDFiltro(campos, "vendedor_id", vendedorID); ok {
		filtro[id] = true
	}
	if err := campos.Err(); err != nil {
		return out, err
	}
	filtroIDs := make([]uuid.UUID, 0, len(filtro))
	for id := range filtro {
		filtroIDs = append(filtroIDs, id)
	}
	tard, err := tardias(ctx, tx, dt, filtroIDs)
	if err != nil {
		return out, err
	}
	saldos, err := saldosAbertos(ctx, tx)
	if err != nil {
		return out, err
	}
	avisosRec, err := avisosAoReceber(ctx, tx)
	if err != nil {
		return out, err
	}
	// Quem tem pendência (tardia, saldo a descontar, aviso) aparece mesmo sem movimento no período.
	lista := append([]ComissaoVendedor{}, rel.Vendedores...)
	vistos := map[uuid.UUID]bool{}
	for _, v := range lista {
		vistos[v.VendedorID] = true
	}
	extras := []uuid.UUID{}
	for id := range tard {
		extras = append(extras, id)
	}
	for id := range saldos {
		extras = append(extras, id)
	}
	for id := range avisosRec {
		extras = append(extras, id)
	}
	sort.Slice(extras, func(i, j int) bool { return extras[i].String() < extras[j].String() })
	for _, id := range extras {
		if vistos[id] || (len(filtro) > 0 && !filtro[id]) {
			continue
		}
		vistos[id] = true
		v := ComissaoVendedor{VendedorID: id}
		var pct decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT nome, coalesce(comissao_pct, 0), comissao_liberacao FROM funcionarios WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&v.Nome, &pct, &v.Liberacao); err != nil {
			if err == pgx.ErrNoRows {
				continue
			}
			return out, err
		}
		v.Percentual = pct.StringFixed(2)
		lista = append(lista, v)
	}
	total := decimal.Zero
	for _, v := range lista {
		vid := v.VendedorID
		if len(filtro) > 0 && !filtro[vid] {
			continue
		}
		p := FechamentoPreviaVendedor{VendedorID: vid, Nome: v.Nome, Percentual: v.Percentual, Liberacao: v.Liberacao,
			Vendas: []ComissaoVenda{}, Devolucoes: []ComissaoDevolucao{}, Avisos: []string{}}
		bruto, estornos := decimal.Zero, decimal.Zero
		for _, venda := range v.Vendas {
			// vendedor «integral»: venda com item ativo de qualquer liberação já foi paga; «ao receber»: só a paga como integral não volta
			if l := fechadas[venda.PedidoID]; (v.Liberacao == "integral" && l != "") || (v.Liberacao == "parcial" && l == "integral") {
				p.JaFechadas++
				continue
			}
			c := num.DecOuZero(venda.Comissao)
			bruto = bruto.Add(c)
			p.Vendas = append(p.Vendas, venda)
		}
		devolucoes := append([]ComissaoDevolucao{}, v.Devolucoes...)
		if t := tard[vid]; t != nil {
			for _, venda := range t.vendas {
				c := num.DecOuZero(venda.Comissao)
				bruto = bruto.Add(c)
				p.Vendas = append(p.Vendas, venda)
				p.Tardias++
			}
			for _, d := range t.devs {
				devolucoes = append(devolucoes, d)
				p.Tardias++
			}
		}
		for _, d := range devolucoes {
			if estFechados[d.DevolucaoID] {
				continue
			}
			c := num.DecOuZero(d.Comissao)
			estornos = estornos.Add(c.Neg())
			p.Devolucoes = append(p.Devolucoes, d)
		}
		anterior := saldos[vid]
		saldo := bruto.Sub(estornos).Sub(anterior)
		p.Bruto, p.Estornos, p.SaldoAnterior, p.Total = num.S2(bruto), num.S2(estornos), num.S2(anterior), num.S2(saldo)
		p.Avisos = append(p.Avisos, avisosRec[vid]...)
		if a, err := avisoIntervalo(ctx, tx, vid, dt); err != nil {
			return out, err
		} else if a != "" {
			p.Avisos = append(p.Avisos, a)
		}
		sobreposto := ""
		if v.Liberacao == "parcial" { // só o «ao receber» recusa período sobreposto; no integral vale a venda já fechada
			if sobreposto, err = fechamentoSobreposto(ctx, tx, vid, dt, at); err != nil {
				return out, err
			}
		}
		switch {
		case sobreposto != "":
			p.Situacao, p.Motivo = "ja_fechado", sobreposto
		case len(p.Vendas) == 0 && len(p.Devolucoes) == 0 && !anterior.IsPositive():
			p.Situacao, p.Motivo = "vazio", "Nada a fechar neste período."
		case !saldo.IsPositive():
			p.Situacao = "sem_saldo"
			p.Motivo = "Os estornos de devolução e o saldo anterior cobrem toda a comissão: nenhuma conta a pagar é gerada e " + br.Reais(saldo.Neg()) + " ficam como saldo a descontar no próximo fechamento."
		default:
			p.Situacao = "fechar"
		}
		if p.Situacao == "fechar" {
			out.QtdFechar++
			total = total.Add(saldo)
		}
		out.Vendedores = append(out.Vendedores, p)
	}
	slices.SortStableFunc(out.Vendedores, func(a, b FechamentoPreviaVendedor) int { return br.CompararNome(a.Nome, b.Nome) })
	out.Total = num.S2(total)
	return out, nil
}

// FecharComissoes congela o período e gera uma conta a pagar por vendedor, tudo na mesma transação. Quem termina sem saldo
// vira «saldo a descontar» (nenhuma conta é criada) e é descontado no próximo fechamento do vendedor.
func (s *Service) FecharComissoes(ctx context.Context, in FecharComissoesInput) (ResultadoFechamento, error) {
	vazio := ResultadoFechamento{Fechamentos: []FechamentoComissao{}, Ignorados: []FechamentoPreviaVendedor{}, Total: "0.00"}
	out := vazio
	if err := exigirFechar(ctx, "financeiro.pagar.criar"); err != nil {
		return out, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "vendedor_ids", len(in.VendedorIDs), texto.MaxIDsLote, "A lista de vendedores") {
		return out, f.Err()
	}
	if s.fin == nil {
		return out, apperr.Conflict("O Financeiro não está disponível para gerar a conta a pagar.")
	}
	// Lê tudo num snapshot só (a prévia faz várias consultas: uma venda alterada no meio não mistura versões). O snapshot nasce
	// ANTES de qualquer lock, então o que serializa os fechamentos é a PRIMEIRA instrução abaixo: gravar a linha de trava. Quem
	// esperava por ela e vê a outra transação confirmar cai com 40001 e refaz do zero, com um snapshot novo que já enxerga o
	// fechamento (ou o saldo) do outro: sem isso, dois fechamentos de períodos que se sobrepõem, ambos «ao receber» ou com
	// «sem saldo» (que nunca toca a numeração), conferiam a sobreposição num estado velho e pagavam as mesmas vendas duas vezes.
	// Sem tentativas sobrando, volta um 409 «tente de novo» (db.TxSnapshotRepetindo).
	err := s.db.TxSnapshotRepetindo(ctx, tentativasFechamento, func(tx pgx.Tx) error {
		out = vazio // cada tentativa recomeça do zero
		if _, err := db.NextCodigo(ctx, tx, travaFechamentoComissoes); err != nil {
			return err
		}
		if len(in.VendedorIDs) > 0 {
			f := apperr.Fields{}
			if err := confere(ctx, tx, f, "vendedor_ids", "funcionarios", in.VendedorIDs...); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		pr, err := previaFechamentoTx(ctx, tx, in.De, in.Ate, "", in.VendedorIDs)
		if err != nil {
			return err
		}
		total := decimal.Zero
		for _, v := range pr.Vendedores {
			switch {
			case v.Situacao == "fechar":
				fc, err := s.gravarFechamento(ctx, tx, pr, v)
				if err != nil {
					return err
				}
				c := num.DecOuZero(fc.Total)
				total = total.Add(c)
				out.Fechamentos = append(out.Fechamentos, fc)
			case v.Situacao == "sem_saldo" && (len(v.Vendas) > 0 || len(v.Devolucoes) > 0):
				if err := gravarSaldo(ctx, tx, pr, v); err != nil {
					return err
				}
				out.SaldosGerados++
				out.Ignorados = append(out.Ignorados, v)
			default:
				out.Ignorados = append(out.Ignorados, v)
			}
		}
		if len(out.Fechamentos) == 0 && out.SaldosGerados == 0 {
			return apperr.Conflict("Nada a fechar neste período: não há comissão em aberto para os vendedores escolhidos.")
		}
		out.Total = num.S2(total)
		return nil
	})
	if err != nil {
		return vazio, err
	}
	return out, nil
}

const (
	// tentativasFechamento: a primeira e mais quatro com um snapshot novo (FecharComissoes). Quem espera a trava só cai uma vez
	// por fechamento que confirma na frente; as outras quedas vêm de uma conta a pagar nova no mesmo contador do Financeiro.
	tentativasFechamento = 5
	// travaFechamentoComissoes é a linha de contadores gravada na primeira instrução de FecharComissoes: serializa os
	// fechamentos da empresa (raros e curtos) sem depender de a venda ou o contador de numeração colidirem por acaso.
	travaFechamentoComissoes = "comissao-fechamento-trava"
)

func inserirItens(ctx context.Context, tx pgx.Tx, fechamento, saldo *uuid.UUID, v FechamentoPreviaVendedor) error {
	for _, venda := range v.Vendas {
		if _, err := tx.Exec(ctx, `INSERT INTO comissao_fechamento_itens (fechamento_id, saldo_id, pedido_id, liberacao, valor) VALUES ($1, $2, $3, $4, $5)`,
			fechamento, saldo, venda.PedidoID, v.Liberacao, venda.Comissao); err != nil {
			return db.ConflitoEmCampo(err, "vendedor_ids", "Uma venda deste período já foi fechada.")
		}
	}
	for _, d := range v.Devolucoes {
		if _, err := tx.Exec(ctx, `INSERT INTO comissao_fechamento_itens (fechamento_id, saldo_id, pedido_id, estorno_de_devolucao_id, liberacao, valor) VALUES ($1, $2, $3, $4, $5, $6)`,
			fechamento, saldo, d.PedidoID, d.DevolucaoID, v.Liberacao, d.Comissao); err != nil {
			return db.ConflitoEmCampo(err, "vendedor_ids", "Uma devolução deste período já foi descontada.")
		}
	}
	return nil
}

// gravarSaldo guarda o resultado negativo do período como saldo a descontar: as vendas e estornos ficam marcados como tratados e o
// valor (somado ao saldo anterior, que ele absorve) sai no próximo fechamento do vendedor.
func gravarSaldo(ctx context.Context, tx pgx.Tx, pr PreviaFechamento, v FechamentoPreviaVendedor) error {
	de, _ := br.DataISO(pr.De)
	ate, _ := br.DataISO(pr.Ate)
	devido := num.DecOuZero(v.Total)
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO comissao_saldos (vendedor_id, periodo_de, periodo_ate, valor, gerado_por) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		v.VendedorID, de, ate, devido.Neg().StringFixed(2), authctx.Atual(ctx).Nome).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE comissao_saldos SET substituido_por = $2 WHERE vendedor_id = $1 AND id <> $2 AND consumido_fechamento_id IS NULL AND substituido_por IS NULL`, v.VendedorID, id); err != nil {
		return err
	}
	if err := inserirItens(ctx, tx, nil, &id, v); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "comissao_saldo", id, "gerado", map[string]any{"vendedor": v.Nome, "de": pr.De, "ate": pr.Ate, "valor": devido.Neg().StringFixed(2)})
}

func (s *Service) gravarFechamento(ctx context.Context, tx pgx.Tx, pr PreviaFechamento, v FechamentoPreviaVendedor) (FechamentoComissao, error) {
	vid := v.VendedorID
	total := num.DecOuZero(v.Total)
	plano, forma, conta, err := financeiro.PadroesDePagar(ctx, tx, authctx.Atual(ctx).LojaID, planoComissoes)
	if err != nil {
		return FechamentoComissao{}, err
	}
	de, _ := br.DataISO(pr.De)
	ate, _ := br.DataISO(pr.Ate)
	pago := false
	obs := fmt.Sprintf("Fechamento de comissões: %s e %s de devolução.", texto.Plural(len(v.Vendas), "venda", "vendas"), texto.Plural(len(v.Devolucoes), "estorno", "estornos"))
	if v.SaldoAnterior != "0.00" {
		obs += " Descontado o saldo anterior de R$ " + br.Moeda(v.SaldoAnterior) + "."
	}
	l, err := s.fin.CriarEmTx(ctx, tx, financeiro.Pagar, financeiro.LancamentoInput{
		Descricao:        fmt.Sprintf("Comissões de %s, %s a %s", v.Nome, br.DataBRDe(de), br.DataBRDe(ate)),
		Competencia:      pr.Ate,
		Vencimento:       br.Hoje(),
		Valor:            total.StringFixed(2),
		FuncionarioID:    &vid,
		PlanoContaID:     &plano,
		FormaPagamentoID: forma,
		ContaBancariaID:  conta,
		Pago:             &pago,
		Observacao:       obs,
	})
	if err != nil {
		return FechamentoComissao{}, err
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO comissao_fechamentos (vendedor_id, periodo_de, periodo_ate, bruto, estornos, saldo_anterior, total, lancamento_id, fechado_por)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, vid, de, ate, v.Bruto, v.Estornos, v.SaldoAnterior, v.Total, l.ID, authctx.Atual(ctx).Nome).Scan(&id); err != nil {
		return FechamentoComissao{}, db.ConflitoEmCampo(err, "vendedor_ids", "Este vendedor já tem fechamento deste período.")
	}
	if err := inserirItens(ctx, tx, &id, nil, v); err != nil {
		return FechamentoComissao{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE comissao_saldos SET consumido_fechamento_id = $2 WHERE vendedor_id = $1 AND consumido_fechamento_id IS NULL AND substituido_por IS NULL`, vid, id); err != nil {
		return FechamentoComissao{}, err
	}
	if err := audit.Log(ctx, tx, "comissao_fechamento", id, "fechado", map[string]any{"vendedor": v.Nome, "de": pr.De, "ate": pr.Ate, "total": v.Total, "lancamento": l.Numero}); err != nil {
		return FechamentoComissao{}, err
	}
	return obterFechamento(ctx, tx, id)
}
