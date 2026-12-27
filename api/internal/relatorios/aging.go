package relatorios

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Aging (LX-14b): o que está em aberto a receber ou a pagar, em faixas de dias por vencimento (padrão) ou por emissão
// (a data de competência do lançamento), agrupado por cliente ou fornecedor. Só o saldo em aberto entra: a baixa parcial
// já abate o valor. No a receber, cada cliente traz o atraso médio histórico de pagamento (data da baixa − vencimento,
// ponderado pelo valor baixado, nos 12 meses até a data-base). O relatório, o widget do Painel e a ferramenta MCP usam
// esta mesma conta.

const (
	AgingReceber = "receber"
	AgingPagar   = "pagar"

	agingFaixasPadrao = "30,60,90,120"
	agingMesesHist    = 12
	agingTopoPadrao   = 20
	agingTopoMax      = 500
)

// AgingFaixa é o total de uma faixa (a primeira, «A vencer», guarda o que ainda não chegou à data).
type AgingFaixa struct {
	Faixa      string `json:"faixa" doc:"Rótulo da faixa, ex.: 0–30"`
	Titulos    int    `json:"titulos"`
	Valor      string `json:"valor" doc:"Saldo em aberto da faixa"`
	Percentual string `json:"percentual" doc:"Porcentagem do total em aberto (0 a 100)"`
}

// AgingLinha é um cliente ou fornecedor; Valores segue a ordem de AgingResultado.Faixas.
type AgingLinha struct {
	EntidadeID      string   `json:"entidade_id,omitempty"`
	EntidadeTipo    string   `json:"entidade_tipo,omitempty" enum:"pessoa,funcionario" doc:"Funcionário quando o título é de um funcionário (sem cadastro de cliente ou fornecedor)"`
	Entidade        string   `json:"entidade"`
	Valores         []string `json:"valores"`
	Total           string   `json:"total"`
	Percentual      string   `json:"percentual" doc:"Porcentagem do total em aberto da empresa"`
	Titulos         int      `json:"titulos"`
	MaiorAtrasoDias int      `json:"maior_atraso_dias" doc:"Dias do título mais atrasado em aberto (0 se nenhum passou da data)"`
	AtrasoMedioDias string   `json:"atraso_medio_dias,omitempty" doc:"Apenas em contas a receber: média dos últimos 12 meses (data da baixa − vencimento), negativa quando paga antes"`
}

// AgingResultado é o aging completo (ou o topo dele, na ferramenta e no widget).
type AgingResultado struct {
	Lado            string       `json:"lado" enum:"receber,pagar"`
	DataBase        string       `json:"data_base"`
	Criterio        string       `json:"criterio" enum:"vencimento,emissao"`
	Limites         []int        `json:"limites" doc:"Limites das faixas, em dias"`
	Faixas          []AgingFaixa `json:"faixas"`
	Total           string       `json:"total"`
	Titulos         int          `json:"titulos"`
	Entidades       int          `json:"entidades"`
	MaiorAtrasoDias int          `json:"maior_atraso_dias" doc:"Dias do título mais atrasado em aberto de toda a empresa"`
	AtrasoMedioDias string       `json:"atraso_medio_dias,omitempty" doc:"Apenas em contas a receber: média ponderada dos últimos 12 meses"`
	Linhas          []AgingLinha `json:"linhas" doc:"Do maior devedor (saldo em aberto) para o menor, salvo outra ordem do relatório"`
}

// AgingEntrada é o pedido da ferramenta e do widget (texto como chega de fora; vazio = padrão).
type AgingEntrada struct {
	Lado, DataBase, Criterio, Faixas string
	LojaID, PessoaID, PlanoContaID   string
	Limite                           int
}

type agingParams struct {
	lado, dataBase, criterio string
	limites                  [4]int
	pessoa, plano            string
	lojas                    []uuid.UUID
	filtrar                  bool
	escopo                   acesso.Predicado // PERM-05: só as contas a receber que a pessoa alcança (neutro nos demais casos)
}

// agingLimites lê «30,60,90,120»: quatro limites crescentes, em dias.
func agingLimites(s string) ([4]int, error) {
	var out [4]int
	if strings.TrimSpace(s) == "" {
		s = agingFaixasPadrao
	}
	partes := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' })
	erro := apperr.Invalid(map[string]string{"faixas": "Informe 4 limites crescentes em dias, ex.: 30,60,90,120."})
	if len(partes) != 4 {
		return out, erro
	}
	for i, p := range partes {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 3650 || (i > 0 && n <= out[i-1]) {
			return out, erro
		}
		out[i] = n
	}
	return out, nil
}

func agingValidar(in AgingEntrada) (agingParams, error) {
	p := agingParams{lado: in.Lado, dataBase: in.DataBase, criterio: in.Criterio, pessoa: in.PessoaID, plano: in.PlanoContaID}
	if p.lado != AgingReceber && p.lado != AgingPagar {
		return p, apperr.Invalid(map[string]string{"lado": "Use receber ou pagar."})
	}
	if p.dataBase == "" {
		p.dataBase = br.Hoje()
	} else if _, ok := br.DataISO(p.dataBase); !ok {
		return p, apperr.Invalid(map[string]string{"data_base": br.MsgDataFormato})
	}
	switch p.criterio {
	case "":
		p.criterio = "vencimento"
	case "vencimento", "emissao":
	default:
		return p, apperr.Invalid(map[string]string{"criterio": "Use vencimento ou emissao."})
	}
	var err error
	if p.limites, err = agingLimites(in.Faixas); err != nil {
		return p, err
	}
	for _, c := range []struct{ campo, v string }{{"pessoa_id", p.pessoa}, {"plano_conta_id", p.plano}} { // ordem fixa: o erro é sempre o do primeiro campo errado (ROB-78)
		if c.v != "" {
			if _, err := uuid.Parse(c.v); err != nil {
				return p, apperr.Invalid(map[string]string{c.campo: "Id inválido."})
			}
		}
	}
	return p, nil
}

// rotulosAging devolve os seis rótulos: «A vencer» (ou «Datas futuras», na emissão) e as cinco faixas.
func rotulosAging(l [4]int, criterio string) [6]string {
	primeiro := "A vencer"
	if criterio == "emissao" {
		primeiro = "Datas futuras"
	}
	return [6]string{primeiro, fmt.Sprintf("0–%d", l[0]), fmt.Sprintf("%d–%d", l[0]+1, l[1]), fmt.Sprintf("%d–%d", l[1]+1, l[2]), fmt.Sprintf("%d–%d", l[2]+1, l[3]), fmt.Sprintf(">%d", l[3])}
}

// permsAging são as permissões de cada lado: a do relatório e a do dado de origem.
func permsAging(lado string) []string {
	if lado == AgingPagar {
		return []string{"relatorios.financeiro.ver", "financeiro.pagar.ver"}
	}
	return []string{"relatorios.financeiro.ver", "financeiro.receber.ver"}
}

func exigirAging(ctx context.Context, lado string) error {
	for _, p := range permsAging(lado) {
		if err := perms.Require(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// agingCTE monta as consultas comuns (CTEs base, f, pes, hist) e os argumentos. O saldo na data de hoje (ou depois) é o
// do lançamento; numa data-base passada, é o total menos o que foi baixado até aquela data.
func agingCTE(p agingParams) (string, []any) {
	c := db.NovasCondicoes().ComArgs(p.lado, p.dataBase)
	add := c.Param
	onde := []string{"l.tipo=$1", "l.transferencia_id IS NULL"}
	// O saldo é sempre o total menos as baixas (não estornadas) até a data-base; situação «quitada» sem baixa não conta.
	// Hoje (ou depois) o valor_pago do lançamento é a soma dessas baixas. Numa data-base passada entram só os lançamentos
	// que já existiam e ainda não estavam cancelados nem excluídos naquela data.
	saldo := financeiro.SaldoSQL
	if p.dataBase >= br.Hoje() {
		onde = append(onde, "l.deleted_at IS NULL", "l.cancelado_em IS NULL")
	} else {
		saldo = "greatest(l.valor + l.juros - l.desconto - coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id=l.id AND b.estornada_em IS NULL AND b.data<=$2::date),0),0)"
		onde = append(onde, "l.created_at::date<=$2::date", "(l.deleted_at IS NULL OR l.deleted_at::date>$2::date)", "(l.cancelado_em IS NULL OR l.cancelado_em::date>$2::date)")
		if p.criterio == "emissao" {
			onde = append(onde, "l.competencia<=$2::date")
		}
	}
	ref := "l.vencimento"
	if p.criterio == "emissao" {
		ref = "l.competencia"
	}
	lojaHist := ""
	if p.filtrar {
		a := add(p.lojas)
		onde = append(onde, "l.loja_id=ANY("+a+"::uuid[])")
		lojaHist = " AND l.loja_id=ANY(" + a + "::uuid[])"
	}
	if sql := p.escopo.SQL("l", add); sql != "" {
		onde = append(onde, sql)
	}
	if p.pessoa != "" {
		onde = append(onde, "l.pessoa_id="+add(p.pessoa)+"::uuid")
	}
	if p.plano != "" {
		// com rateio, só a parte da categoria filtrada (e das filhas) entra; sem rateio, o lançamento inteiro
		a := add(p.plano)
		cod := "(SELECT codigo FROM plano_contas WHERE id=" + a + "::uuid)"
		fator := "(CASE WHEN EXISTS(SELECT 1 FROM lancamento_rateios r0 WHERE r0.lancamento_id=l.id) THEN coalesce((SELECT sum(r.percentual) FROM lancamento_rateios r JOIN plano_contas pr ON pr.id=r.plano_conta_id WHERE r.lancamento_id=l.id AND (pr.codigo=" + cod + " OR pr.codigo LIKE " + cod + "||'.%')),0)/100 " +
			"WHEN l.plano_conta_id IN (SELECT id FROM plano_contas WHERE codigo=" + cod + " OR codigo LIKE " + cod + "||'.%') THEN 1 ELSE 0 END)"
		saldo = "round((" + saldo + ")*" + fator + ",2)"
	}
	l := p.limites
	faixa := fmt.Sprintf("CASE WHEN dias<0 THEN 0 WHEN dias<=%d THEN 1 WHEN dias<=%d THEN 2 WHEN dias<=%d THEN 3 WHEN dias<=%d THEN 4 ELSE 5 END", l[0], l[1], l[2], l[3])
	var soma strings.Builder
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&soma, "coalesce(sum(saldo) FILTER (WHERE faixa=%d),0)::numeric(18,2) f%d,", i, i)
	}
	// hist é MATERIALIZED: na consulta das linhas ele aparece uma vez só (LEFT JOIN) e o Postgres o embutia no laço, refazendo a soma
	// das baixas para cada pessoa (com 30 mil títulos e 300 clientes, 13 s em vez de 70 ms).
	hist := `hist AS (SELECT NULL::uuid eid,0::numeric sv,0::numeric sd WHERE false)`
	if p.lado == AgingReceber {
		hist = `hist AS MATERIALIZED (SELECT coalesce(l.pessoa_id,l.funcionario_id) eid,sum(b.valor) sv,sum(b.valor*(b.data-l.vencimento)) sd
 FROM lancamento_baixas b JOIN lancamentos l ON l.id=b.lancamento_id
 WHERE l.tipo='receber' AND b.estornada_em IS NULL AND b.data>($2::date-interval '` + strconv.Itoa(agingMesesHist) + ` months')::date AND b.data<=$2::date
 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.transferencia_id IS NULL` + lojaHist + `
 AND coalesce(l.pessoa_id,l.funcionario_id) IN (SELECT eid FROM pes) GROUP BY 1)`
	}
	sql := `WITH base AS (SELECT coalesce(l.pessoa_id,l.funcionario_id) eid,` + saldo + ` saldo,($2::date-` + ref + `) dias
 FROM lancamentos l WHERE ` + strings.Join(onde, " AND ") + `),
 f AS (SELECT eid,saldo,dias,` + faixa + ` faixa FROM base WHERE saldo>0),
 pes AS (SELECT eid,` + soma.String() + `sum(saldo)::numeric(18,2) total,count(*)::int titulos,coalesce(max(dias) FILTER (WHERE dias>0),0)::int maior_atraso FROM f GROUP BY eid),
 ` + hist + " "
	return sql, c.Args
}

// agingCalcular roda o aging: as faixas somadas, o total e as linhas (ordem e limite do chamador).
func agingCalcular(ctx context.Context, tx pgx.Tx, p agingParams, ordem string, desc bool, limite, offset int) (AgingResultado, error) {
	rot := rotulosAging(p.limites, p.criterio)
	out := AgingResultado{Lado: p.lado, DataBase: p.dataBase, Criterio: p.criterio, Limites: p.limites[:], Faixas: make([]AgingFaixa, 6), Linhas: []AgingLinha{}, Total: "0.00"}
	for i := range out.Faixas {
		out.Faixas[i] = AgingFaixa{Faixa: rot[i], Valor: "0.00", Percentual: "0.00"}
	}
	if p.lado == AgingReceber { // PERM-05: o relatório herda o escopo de contas a receber
		var err error
		if p.escopo, err = acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer); err != nil {
			return out, err
		}
	}
	cte, args := agingCTE(p)
	rows, err := tx.Query(ctx, cte+`SELECT f.faixa,count(*)::int,sum(f.saldo)::numeric(18,2)::text,(SELECT count(*) FROM pes)::int,
 (SELECT round(sum(sd)/nullif(sum(sv),0),1)::text FROM hist),(SELECT coalesce(max(maior_atraso),0) FROM pes)::int FROM f GROUP BY f.faixa`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	total := decimal.Zero
	valores := map[int]decimal.Decimal{}
	for rows.Next() {
		var fx, n int
		var v string
		var atraso *string
		if err := rows.Scan(&fx, &n, &v, &out.Entidades, &atraso, &out.MaiorAtrasoDias); err != nil {
			return out, err
		}
		d := num.DecOuZero(v)
		valores[fx] = d
		out.Faixas[fx].Titulos, out.Faixas[fx].Valor = n, d.StringFixed(2)
		out.Titulos += n
		total = total.Add(d)
		if atraso != nil {
			out.AtrasoMedioDias = *atraso
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	out.Total = total.StringFixed(2)
	if total.Sign() > 0 {
		for i := range out.Faixas {
			out.Faixas[i].Percentual = valores[i].Mul(decimal.NewFromInt(100)).Div(total).StringFixed(2)
		}
	}
	if limite == 0 {
		return out, nil
	}
	dir := db.Direcao(desc)
	if ordem == "" {
		ordem = "total"
	}
	res := `SELECT pes.eid::text,coalesce(nullif(pe.razao_social,''),nullif(pe.nome,''),fu.nome,'(sem cadastro)') entidade,
 pes.f0,pes.f1,pes.f2,pes.f3,pes.f4,pes.f5,pes.total,round(pes.total*100/nullif(sum(pes.total) OVER (),0),2) porcentagem,pes.titulos,pes.maior_atraso,(pe.id IS NULL AND fu.id IS NOT NULL) funcionario,
 round(h.sd/nullif(h.sv,0),1) atraso_medio
 FROM pes LEFT JOIN pessoas pe ON pe.id=pes.eid LEFT JOIN funcionarios fu ON fu.id=pes.eid LEFT JOIN hist h ON h.eid=pes.eid`
	q := cte + `SELECT * FROM (` + res + `) r ORDER BY ` + ordem + ` ` + dir + ` NULLS LAST,eid LIMIT ` + strconv.Itoa(limite) + ` OFFSET ` + strconv.Itoa(offset) //janela:ok motor de relatórios: Limite e Offset já vêm conferidos do service
	// x:ok sql: q monta ordem entre literais do agingCalcular (ordem validada pelo Def) e valores em $n
	linhas, err := tx.Query(ctx, q, args...)
	if err != nil {
		return out, err
	}
	defer linhas.Close()
	for linhas.Next() {
		var eid *string
		var nome string
		var f [6]decimal.Decimal
		var tot decimal.Decimal
		var n, maior int
		var ehFunc bool
		var atraso, pct decimal.NullDecimal
		if err := linhas.Scan(&eid, &nome, &f[0], &f[1], &f[2], &f[3], &f[4], &f[5], &tot, &pct, &n, &maior, &ehFunc, &atraso); err != nil {
			return out, err
		}
		l := AgingLinha{Entidade: nome, Valores: make([]string, 6), Total: tot.StringFixed(2), Percentual: pct.Decimal.StringFixed(2), Titulos: n, MaiorAtrasoDias: maior}
		for i := range f {
			l.Valores[i] = f[i].StringFixed(2)
		}
		if eid != nil {
			l.EntidadeID = *eid
			l.EntidadeTipo = "pessoa"
			if ehFunc {
				l.EntidadeTipo = "funcionario"
			}
		}
		if atraso.Valid && p.lado == AgingReceber {
			l.AtrasoMedioDias = atraso.Decimal.StringFixed(1)
		}
		out.Linhas = append(out.Linhas, l)
	}
	return out, linhas.Err()
}

// AgingEmTx devolve o topo do aging dentro de uma transação já aberta (sob RLS), com as lojas já resolvidas.
// Serve ao widget do Painel; confere as permissões do lado pedido.
func (s *Service) AgingEmTx(ctx context.Context, tx pgx.Tx, in AgingEntrada, lojas []uuid.UUID, filtrar bool) (AgingResultado, error) {
	p, err := agingValidar(in)
	if err != nil {
		return AgingResultado{}, err
	}
	if err := exigirAging(ctx, p.lado); err != nil {
		return AgingResultado{}, err
	}
	p.lojas, p.filtrar = lojas, filtrar
	if err := agingConferir(ctx, tx, p); err != nil {
		return AgingResultado{}, err
	}
	topo := in.Limite
	if topo <= 0 {
		topo = agingTopoPadrao
	}
	if topo > agingTopoMax {
		topo = agingTopoMax
	}
	return agingCalcular(ctx, tx, p, "total", true, topo, 0)
}

// Aging é a consulta da ferramenta MCP: as lojas seguem as do usuário (loja_id vazio = todas as permitidas).
func (s *Service) Aging(ctx context.Context, in AgingEntrada) (AgingResultado, error) {
	p, err := agingValidar(in)
	if err != nil {
		return AgingResultado{}, err
	}
	if err := exigirAging(ctx, p.lado); err != nil {
		return AgingResultado{}, err
	}
	var out AgingResultado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '30s'"); err != nil {
			return err
		}
		loja := in.LojaID
		if loja == "" {
			loja = "todas"
		}
		if loja != "todas" {
			if _, err := uuid.Parse(loja); err != nil {
				return apperr.Invalid(map[string]string{"loja_id": "Id inválido."})
			}
		}
		var err error
		if p.lojas, p.filtrar, err = perms.FiltroLojas(ctx, tx, loja); err != nil {
			return err
		}
		if err := agingConferir(ctx, tx, p); err != nil {
			return err
		}
		topo := in.Limite
		if topo <= 0 {
			topo = agingTopoPadrao
		}
		if topo > agingTopoMax {
			topo = agingTopoMax
		}
		out, err = agingCalcular(ctx, tx, p, "total", true, topo, 0)
		return err
	})
	return out, err
}

// agingConferir confere sob RLS que o cliente (ou fornecedor) e a conta do plano são da empresa.
func agingConferir(ctx context.Context, tx pgx.Tx, p agingParams) error {
	if p.pessoa != "" {
		campo := "cliente_id"
		if p.lado == AgingPagar {
			campo = "fornecedor_id"
		}
		id, err := idFiltro("pessoa_id", p.pessoa)
		if err != nil {
			return err
		}
		if err := confere(ctx, tx, id, campo); err != nil {
			return apperr.Invalid(map[string]string{"pessoa_id": "Cliente ou fornecedor inexistente."})
		}
	}
	if p.plano != "" {
		if err := confereTexto(ctx, tx, p.plano, "plano_conta_id"); err != nil {
			return err
		}
	}
	return nil
}

// ---- relatório do catálogo (Relatórios › Financeiro) ----

func filtrosAging(lado string) []RelatorioFiltro {
	pessoa := filtroDef{"cliente_id", "Cliente", TipoTexto, nil}
	if lado == AgingPagar {
		pessoa = filtroDef{"fornecedor_id", "Fornecedor", TipoTexto, nil}
	}
	return filtrosDe([]filtroDef{
		{"data_base", "Data-base", TipoData, nil},
		{"criterio", "Contar os dias por", TipoEscolha, []RelatorioOpcao{{"vencimento", "Vencimento"}, {"emissao", "Emissão"}}},
		{"faixas", "Faixas (dias)", TipoTexto, nil},
		pessoa, {"plano_conta_id", "Categoria (plano de contas)", TipoTexto, nil},
	})
}

func colunasAging(lado string) []RelatorioColuna {
	rot := rotulosAging([4]int{30, 60, 90, 120}, "vencimento")
	nome := "Cliente"
	if lado == AgingPagar {
		nome = "Fornecedor"
	}
	defs := []colunaDef{{"entidade", nome, TipoTexto, "lower(entidade)", true, false}}
	for i, r := range rot {
		defs = append(defs, colunaDef{"f" + strconv.Itoa(i), r, TipoDinheiro, "f" + strconv.Itoa(i), true, false})
	}
	defs = append(defs, colunaDef{"total", "Total em aberto", TipoDinheiro, "total", true, false}, colunaDef{"porcentagem", "% do total", TipoNumero, "porcentagem", true, false},
		colunaDef{"titulos", "Títulos", TipoNumero, "titulos", true, false},
		colunaDef{"maior_atraso", "Maior atraso (dias)", TipoNumero, "maior_atraso", true, false})
	if lado == AgingReceber {
		defs = append(defs, colunaDef{"atraso_medio", "Atraso médio (dias)", TipoNumero, "atraso_medio", true, false})
	}
	return colunasDe(defs)
}

func agingRelatorio(lado string) *Def {
	id, titulo, desc := "aging-a-receber", "Aging a receber", "Valores a receber dos clientes, por faixa de dias de atraso, com o atraso médio de pagamento de cada um."
	if lado == AgingPagar {
		id, titulo, desc = "aging-a-pagar", "Aging a pagar", "Valores a pagar aos fornecedores, por faixa de dias de atraso."
	}
	return &Def{Perms: permsAging(lado), AceitaLoja: true, LojaPadrao: "todas", Run: rodarAging(lado),
		Info: RelatorioInfo{ID: id, Grupo: GrupoFinanceiro, Titulo: titulo, Descricao: desc, AbreGerado: true, OrdemPadrao: "total", OrdemDesc: true,
			Filtros: filtrosAging(lado), Colunas: colunasAging(lado)}}
}

func rodarAging(lado string) Runner {
	return func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		var out Saida
		pessoa := c.F["cliente_id"]
		if lado == AgingPagar {
			pessoa = c.F["fornecedor_id"]
		}
		p, err := agingValidar(AgingEntrada{Lado: lado, DataBase: c.F["data_base"], Criterio: c.F["criterio"], Faixas: c.F["faixas"], PessoaID: pessoa, PlanoContaID: c.F["plano_conta_id"]})
		if err != nil {
			return out, err
		}
		p.lojas, p.filtrar = c.Lojas, c.LojasFiltrar
		if err := agingConferir(ctx, tx, p); err != nil {
			return out, err
		}
		limite := c.Limite
		if limite <= 0 {
			limite = 1
		}
		// Na ordem padrão (maior saldo primeiro, 1ª página) a mesma consulta já traz o ranking: pede o bastante para ele.
		padrao := c.OrdemSQL == "total" && c.Desc && c.Offset == 0
		busca := limite
		if padrao && busca < agingTopoRanking {
			busca = agingTopoRanking
		}
		r, err := agingCalcular(ctx, tx, p, c.OrdemSQL, c.Desc, busca, c.Offset)
		if err != nil {
			return out, err
		}
		out.Total = r.Entidades
		rot := rotulosAging(p.limites, p.criterio)
		out.Titulos = map[string]string{}
		for i, x := range rot {
			out.Titulos["f"+strconv.Itoa(i)] = x
		}
		out.Cartoes = []RelatorioCartao{{Rotulo: "Total em aberto", Valor: r.Total, Tipo: TipoDinheiro, Detalhe: detalheAgingTotal(r.Titulos, r.Entidades, lado)}}
		for i, f := range r.Faixas {
			rotulo := f.Faixa + " dias"
			if i == 0 {
				rotulo = f.Faixa
			}
			out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: rotulo, Valor: f.Valor, Tipo: TipoDinheiro, Detalhe: detalheAgingFaixa(br.Virgula(f.Percentual), f.Titulos)})
		}
		out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Maior atraso", Valor: texto.Plural(r.MaiorAtrasoDias, "dia", "dias"), Detalhe: map[string]string{"emissao": "do título em aberto emitido há mais tempo", "vencimento": "do título mais atrasado em aberto"}[p.criterio]})
		if lado == AgingReceber {
			v := "sem histórico"
			if r.AtrasoMedioDias != "" {
				v = br.Virgula(r.AtrasoMedioDias) + " dias"
			}
			out.Cartoes = append(out.Cartoes, RelatorioCartao{Rotulo: "Atraso médio histórico", Valor: v, Detalhe: "dos clientes com saldo, nos últimos 12 meses"})
		}
		if c.Exportar && out.Total > c.Limite {
			return out, nil
		}
		pagina := r.Linhas
		if len(pagina) > limite {
			pagina = pagina[:limite]
		}
		for _, l := range pagina {
			m := map[string]string{"entidade": l.Entidade, "total": l.Total, "porcentagem": l.Percentual, "titulos": strconv.Itoa(l.Titulos), "maior_atraso": strconv.Itoa(l.MaiorAtrasoDias)}
			for i, v := range l.Valores {
				m["f"+strconv.Itoa(i)] = v
			}
			if l.AtrasoMedioDias != "" {
				m["atraso_medio"] = l.AtrasoMedioDias
			}
			out.Linhas = append(out.Linhas, m)
		}
		bloco := BlocoSaida{Titulo: "Totais por faixa", Colunas: colunasDe([]colunaDef{{"faixa", "Faixa (dias)", TipoTexto, "", true, false}, {"titulos", "Títulos", TipoNumero, "", true, false}, {"valor", "Saldo em aberto", TipoDinheiro, "", true, false}, {"porcentagem", "% do total", TipoNumero, "", true, false}})}
		for _, f := range r.Faixas {
			bloco.Linhas = append(bloco.Linhas, map[string]string{"faixa": f.Faixa, "titulos": strconv.Itoa(f.Titulos), "valor": f.Valor, "porcentagem": f.Percentual})
		}
		out.TituloLinhas = "Por " + map[string]string{AgingReceber: "cliente", AgingPagar: "fornecedor"}[lado]
		ranking, err := agingRanking(ctx, tx, p, padrao, r)
		if err != nil {
			return out, err
		}
		out.Extras = []BlocoSaida{bloco, ranking}
		return out, nil
	}
}

// agingTopoRanking é o tamanho de «Maiores devedores»: o mesmo ranking alimenta o gráfico de barras empilhadas da tela.
const agingTopoRanking = 10

// agingRanking monta a aba «Maiores devedores» (ou «Maiores credores a pagar»): os maiores saldos em aberto, com as faixas,
// o maior atraso e, na última coluna, o id do cliente ou fornecedor (a tela vira «Ver títulos» e «Cobrar»). Reaproveita as
// linhas já calculadas quando o relatório está na ordem padrão (maior saldo primeiro, primeira página).
func agingRanking(ctx context.Context, tx pgx.Tx, p agingParams, padrao bool, r AgingResultado) (BlocoSaida, error) {
	linhas := r.Linhas
	if !padrao {
		top, err := agingCalcular(ctx, tx, p, "total", true, agingTopoRanking, 0)
		if err != nil {
			return BlocoSaida{}, err
		}
		linhas = top.Linhas
	}
	if len(linhas) > agingTopoRanking {
		//texto:ok fatia de linhas do relatório, não texto
		linhas = linhas[:agingTopoRanking]
	}
	nome, titulo := "Cliente", "Maiores devedores"
	if p.lado == AgingPagar {
		nome, titulo = "Fornecedor", "Maiores saldos a pagar"
	}
	rot := rotulosAging(p.limites, p.criterio)
	defs := []colunaDef{{"posicao", "#", TipoNumero, "", true, false}, {"entidade", nome, TipoTexto, "", true, false}}
	for i, x := range rot {
		defs = append(defs, colunaDef{"f" + strconv.Itoa(i), x, TipoDinheiro, "", true, false})
	}
	defs = append(defs, colunaDef{"total", "Total em aberto", TipoDinheiro, "", true, false}, colunaDef{"porcentagem", "% do total", TipoNumero, "", true, false},
		colunaDef{"maior_atraso", "Maior atraso (dias)", TipoNumero, "", true, false}, colunaDef{"titulos", "Títulos", TipoNumero, "", true, false},
		colunaDef{"acoes", "Ações", TipoTexto, "", true, false}, colunaDef{"entidade_tipo", "Tipo", TipoTexto, "", true, false})
	b := BlocoSaida{Titulo: titulo, Colunas: colunasDe(defs)}
	for i, l := range linhas {
		m := map[string]string{"posicao": strconv.Itoa(i + 1), "entidade": l.Entidade, "total": l.Total, "porcentagem": l.Percentual,
			"maior_atraso": strconv.Itoa(l.MaiorAtrasoDias), "titulos": strconv.Itoa(l.Titulos), "acoes": l.EntidadeID, "entidade_tipo": l.EntidadeTipo}
		for j, v := range l.Valores {
			m["f"+strconv.Itoa(j)] = v
		}
		b.Linhas = append(b.Linhas, m)
	}
	return b, nil
}
