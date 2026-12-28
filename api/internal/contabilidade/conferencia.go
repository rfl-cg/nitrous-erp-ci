package contabilidade

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
)

// CT-08: relatórios de conferência. Só leem (sem arquivo guardado) e usam a mesma coleta do SPED, então o que o contador vê aqui é o que o
// arquivo vai levar. As checagens de divergência são as do SPED mais algumas que não bloqueiam.

type ConferenciaQuery struct {
	Competencia string    `query:"competencia" pattern:"^(\\d{4}-\\d{2})?$" doc:"AAAA-MM; vazio: mês anterior"`
	LojaID      uuid.UUID `query:"loja_id" format:"uuid" doc:"O ICMS é por inscrição estadual: uma loja"`
}

// ConferenciaIn é o pedido das ferramentas MCP de conferência.
type ConferenciaIn struct {
	Competencia string    `json:"competencia,omitempty" jsonschema:"AAAA-MM; vazio: mês anterior"`
	LojaID      uuid.UUID `json:"loja_id" jsonschema:"loja (uma inscrição estadual); veja contador_resumo_competencia"`
}

type ContabConfICMS struct {
	Competencia            string               `json:"competencia"`
	Loja                   string               `json:"loja"`
	Documentos             int                  `json:"documentos"`
	Debitos                string               `json:"debitos" doc:"Débitos do ICMS (saídas), E110"`
	Creditos               string               `json:"creditos" doc:"Créditos do ICMS (entradas), E110"`
	SaldoCredorAnterior    string               `json:"saldo_credor_anterior"`
	ICMSRecolher           string               `json:"icms_recolher"`
	SaldoCredorTransportar string               `json:"saldo_credor_transportar"`
	SaidasCabecalho        string               `json:"saidas_cabecalho" doc:"ICMS das saídas somado pelos cabeçalhos das notas"`
	SaidasItens            string               `json:"saidas_itens" doc:"O mesmo, somado pelos itens"`
	EntradasCabecalho      string               `json:"entradas_cabecalho"`
	EntradasItens          string               `json:"entradas_itens"`
	DIFAL                  string               `json:"difal" doc:"DIFAL do destino destacado nas saídas do mês (o E300 só é gerado com a apuração ativada na loja)"`
	STSaidas               string               `json:"st_saidas" doc:"ICMS-ST destacado nas saídas (o E200 só é gerado com a apuração ativada na loja)"`
	STEntradas             string               `json:"st_entradas"`
	Fecha                  bool                 `json:"fecha" doc:"Cabeçalhos e itens conferem (diferença até R$ 0,05)"`
	Pendencias             []sped.PendenciaSPED `json:"pendencias"`
	Observacao             string               `json:"observacao"`
}

type ContabConfValor struct {
	Contribuicao    string `json:"contribuicao"`
	Credito         string `json:"credito"`
	CreditoAnterior string `json:"credito_anterior"`
	Recolher        string `json:"recolher"`
}

type ContabConfContrib struct {
	Competencia         string               `json:"competencia"`
	PIS                 ContabConfValor      `json:"pis"`
	Cofins              ContabConfValor      `json:"cofins"`
	ReceitaNaoTributada string               `json:"receita_nao_tributada"`
	Documentos          int                  `json:"documentos"`
	Servicos            int                  `json:"servicos"`
	Pendencias          []sped.PendenciaSPED `json:"pendencias"`
	Observacao          string               `json:"observacao"`
}

type ContabConfCFOP struct {
	Competencia      string                   `json:"competencia"`
	Loja             string                   `json:"loja"`
	CFOP             []sped.LinhaCFOP         `json:"cfop"`
	PisCofins        []sped.LinhaCSTPisCofins `json:"pis_cofins"`
	TotalSaidas      string                   `json:"total_saidas"`
	TotalEntradas    string                   `json:"total_entradas"`
	SaidasLiquidas   string                   `json:"saidas_liquidas" doc:"Saídas menos as devoluções de venda (CFOP de devolução nas entradas)"`
	EntradasLiquidas string                   `json:"entradas_liquidas" doc:"Entradas menos as devoluções de compra (CFOP de devolução nas saídas)"`
}

type ContabConfDivergencias struct {
	Competencia string              `json:"competencia"`
	Loja        string              `json:"loja"`
	Bloqueantes int                 `json:"bloqueantes"`
	Avisos      int                 `json:"avisos"`
	Itens       []ContabDivergencia `json:"itens"`
}

type ContabDivergencia struct {
	sped.PendenciaSPED
	Onde string `json:"onde" doc:"Onde corrigir na empresa: fiscal, cadastros, itens, compras, financeiro"`
	Loja string `json:"loja,omitempty" doc:"Loja da divergência (preenchida na visão da empresa, que junta várias lojas)"`
}

func (s *Service) conferir(ctx context.Context, q ConferenciaQuery) (coletado, string, error) {
	p, err := contadorEmpresa(ctx, EscNotas)
	if err != nil {
		return coletado{}, "", err
	}
	mes, err := s.mesDe(q.Competencia)
	if err != nil {
		return coletado{}, "", err
	}
	ct, err := s.dadosDoContador(ctx, p.ContadorID)
	if err != nil {
		return coletado{}, "", err
	}
	var col coletado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		col, err = s.coletar(ctx, tx, mes, ContabParamsSPED{Competencia: mes.Format("2006-01"), LojaID: q.LojaID, conferencia: true}, ct)
		return err
	})
	return col, mes.Format("2006-01"), err
}

func somaPorOper(l []sped.LinhaCFOP, op string) decimal.Decimal {
	var t decimal.Decimal
	for _, x := range l {
		if x.Operacao == op {
			t = t.Add(x.ValorItens)
		}
	}
	return t
}

func somaDevolucao(l []sped.LinhaCFOP, op string) decimal.Decimal {
	var t decimal.Decimal
	for _, x := range l {
		if x.Operacao == op && x.Devolucao {
			t = t.Add(x.ValorItens)
		}
	}
	return t
}

// ConferenciaICMS devolve a apuração do ICMS do mês (E110) e a conferência dos documentos contra os itens.
func (s *Service) ConferenciaICMS(ctx context.Context, q ConferenciaQuery) (ContabConfICMS, error) {
	col, comp, err := s.conferir(ctx, q)
	if err != nil {
		return ContabConfICMS{}, err
	}
	r := sped.Gerar(col.entrada)
	t := sped.SomarICMS(col.entrada.Docs)
	pend := append(sped.Validar(col.entrada), col.pendentes...)
	if pend == nil {
		pend = []sped.PendenciaSPED{}
	}
	ap := r.Apuracao
	mes, _ := s.mesDe(comp)
	var difal decimal.Decimal
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		difal, err = fiscal.DIFALDoPeriodo(ctx, tx, q.LojaID, mes.Format("2006-01-02"), br.FimMes(mes).Format("2006-01-02"))
		return err
	}); err != nil {
		return ContabConfICMS{}, err
	}
	dif := t.SaidasCabecalho.Sub(t.SaidasItens).Abs().Add(t.EntradasCabecalho.Sub(t.EntradasItens).Abs())
	observacao := "Débitos e créditos saem dos itens (C190). A apuração da substituição tributária (E200) e o DIFAL não são gerados nesta versão (o DIFAL aparece só como o valor destacado nas notas): confira no PVA."
	if col.entrada.DifalST != nil {
		observacao = "Débitos e créditos saem dos itens (C190). A apuração da ST (E200) e do DIFAL (E300) desta loja é gerada no SPED: confira no PVA."
	}
	return ContabConfICMS{Competencia: comp, Loja: col.loja, Documentos: len(col.entrada.Docs),
		Debitos: ap.Debitos.StringFixed(2), Creditos: ap.Creditos.StringFixed(2), SaldoCredorAnterior: ap.SaldoCredorAnterior.StringFixed(2),
		ICMSRecolher: ap.ICMSRecolher.StringFixed(2), SaldoCredorTransportar: ap.SaldoCredorTransportar.StringFixed(2),
		SaidasCabecalho: t.SaidasCabecalho.StringFixed(2), SaidasItens: t.SaidasItens.StringFixed(2), EntradasCabecalho: t.EntradasCabecalho.StringFixed(2), EntradasItens: t.EntradasItens.StringFixed(2),
		DIFAL: difal.StringFixed(2), STSaidas: t.STSaidas.StringFixed(2), STEntradas: t.STEntradas.StringFixed(2), Fecha: dif.LessThanOrEqual(decimal.RequireFromString("0.05")), Pendencias: pend,
		Observacao: observacao}, nil
}

func resumoStr(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return "0.00"
}

// ConferenciaContribuicoes devolve a apuração de PIS e Cofins do mês sem guardar arquivo (a mesma da EFD Contribuições).
func (s *Service) ConferenciaContribuicoes(ctx context.Context, competencia string) (ContabConfContrib, error) {
	g, err := s.contrib(ctx, ContabParamsContrib{Competencia: competenciaOuAnterior(s, competencia)}, false)
	if err != nil {
		return ContabConfContrib{}, err
	}
	r := g.Resumo
	num := func(k string) int {
		if v, ok := r[k].(int); ok {
			return v
		}
		if v, ok := r[k].(float64); ok {
			return int(v)
		}
		return 0
	}
	return ContabConfContrib{Competencia: g.Competencia,
		PIS:                 ContabConfValor{resumoStr(r, "pis_contribuicao"), resumoStr(r, "pis_credito"), resumoStr(r, "pis_credito_anterior"), resumoStr(r, "pis_recolher")},
		Cofins:              ContabConfValor{resumoStr(r, "cofins_contribuicao"), resumoStr(r, "cofins_credito"), resumoStr(r, "cofins_credito_anterior"), resumoStr(r, "cofins_recolher")},
		ReceitaNaoTributada: resumoStr(r, "receita_nao_tributada"), Documentos: num("documentos"), Servicos: num("servicos"), Pendencias: g.Pendencias,
		Observacao: "Lucro Real, regime não cumulativo (1,65% e 7,6%). A empresa inteira (todas as lojas com CNPJ). Os créditos de despesas do bloco F dependem das categorias escolhidas na aba SPED."}, nil
}

func competenciaOuAnterior(s *Service, c string) string {
	if strings.TrimSpace(c) != "" {
		return c
	}
	m, _ := s.mesDe("")
	return m.Format("2006-01")
}

// ConferenciaCFOP agrupa entradas e saídas por CFOP e CST do ICMS e por CST de PIS/Cofins.
func (s *Service) ConferenciaCFOP(ctx context.Context, q ConferenciaQuery) (ContabConfCFOP, error) {
	col, comp, err := s.conferir(ctx, q)
	if err != nil {
		return ContabConfCFOP{}, err
	}
	a, b := sped.RelatorioCFOP(col.entrada.Docs)
	sai, ent := somaPorOper(a, "saida"), somaPorOper(a, "entrada")
	devSai, devEnt := somaDevolucao(a, "saida"), somaDevolucao(a, "entrada")
	return ContabConfCFOP{Competencia: comp, Loja: col.loja, CFOP: a, PisCofins: b,
		TotalSaidas: sai.StringFixed(2), TotalEntradas: ent.StringFixed(2),
		SaidasLiquidas: sai.Sub(devEnt).StringFixed(2), EntradasLiquidas: ent.Sub(devSai).StringFixed(2)}, nil
}

func ondeCorrigir(codigo string) string {
	switch {
	case strings.HasPrefix(codigo, "estab_"), strings.HasPrefix(codigo, "contador_"), codigo == "cst_invalido_crt", codigo == "nota_sem_natureza", strings.HasPrefix(codigo, "doc_cst"), codigo == "doc_cfop", codigo == "saida_sem_cst_pis":
		return "fiscal"
	case strings.HasPrefix(codigo, "part_"), codigo == "forn_sem_ie", codigo == "doc_participante", codigo == "doc_sem_participante", codigo == "doc_uf_participante", codigo == "doc_difal_uf":
		return "cadastros"
	case strings.HasPrefix(codigo, "item_"), codigo == "doc_item_0200", strings.HasPrefix(codigo, "inv_"):
		return "itens"
	case strings.HasPrefix(codigo, "k200_"), codigo == "estoque_codigo_repetido":
		return "itens"
	case codigo == "doc_sem_itens", strings.HasPrefix(codigo, "doc_st"), codigo == "fcp_st", codigo == "ciap", codigo == "cte_recebido", strings.HasPrefix(codigo, "uso_consumo_"), strings.HasPrefix(codigo, "ativo_"), strings.HasPrefix(codigo, "frete_"):
		return "compras"
	}
	return "fiscal"
}

// divergenciasDaLoja reúne as pendências de cadastro e de notas de uma loja: as checagens do SPED, as extras e a nota sem natureza.
func (s *Service) divergenciasDaLoja(ctx context.Context, tx pgx.Tx, mes time.Time, col coletado, loja uuid.UUID) ([]sped.PendenciaSPED, error) {
	pend := append(sped.Validar(col.entrada), col.pendentes...)
	pend = append(pend, sped.Divergencias(col.entrada)...)
	var semNat int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM notas_fiscais WHERE deleted_at IS NULL AND ambiente = 1 AND status = 'autorizada' AND loja_id = $1 AND natureza_nome = ''
		AND emissao >= $2::date AND emissao < $3::date`, loja, mes.Format("2006-01-02"), mes.AddDate(0, 1, 0).Format("2006-01-02")).Scan(&semNat); err != nil {
		return nil, err
	}
	if semNat > 0 {
		pend = append(pend, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "nota_sem_natureza", Texto: texto.Plural(semNat, "nota autorizada", "notas autorizadas") + " sem natureza da operação."})
	}
	return pend, nil
}

func (o *ContabConfDivergencias) somar(loja string, pend []sped.PendenciaSPED) {
	for _, p := range pend {
		if p.Gravidade == sped.Bloqueante {
			o.Bloqueantes++
		} else {
			o.Avisos++
		}
		o.Itens = append(o.Itens, ContabDivergencia{PendenciaSPED: p, Onde: ondeCorrigir(p.Codigo), Loja: loja})
	}
}

// ConferenciaDivergencias lista tudo o que o cadastro precisa corrigir antes do SPED, com o lugar de corrigir. Soma às checagens do SPED
// as divergências extras (nota sem natureza, CST fora do regime, saída sem CST de PIS/Cofins).
func (s *Service) ConferenciaDivergencias(ctx context.Context, q ConferenciaQuery) (ContabConfDivergencias, error) {
	col, comp, err := s.conferir(ctx, q)
	if err != nil {
		return ContabConfDivergencias{}, err
	}
	mes, _ := s.mesDe(comp)
	out := ContabConfDivergencias{Competencia: comp, Loja: col.loja, Itens: []ContabDivergencia{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		pend, err := s.divergenciasDaLoja(ctx, tx, mes, col, q.LojaID)
		out.somar("", pend)
		return err
	})
	return out, err
}

// PermDivergencias é a permissão da empresa para ver as divergências do cadastro fiscal (Fiscal › Divergências).
const PermDivergencias = "fiscal.notas.ver"

// DivergenciasQuery é o pedido da empresa: mês e, se quiser, uma loja (vazio = todas as que o acesso alcança).
type DivergenciasQuery struct {
	Competencia string `query:"competencia" json:"competencia,omitempty" pattern:"^(\\d{4}-\\d{2})?$" doc:"AAAA-MM; vazio: mês anterior"`
	LojaID      string `query:"loja_id" json:"loja_id,omitempty" required:"false" doc:"Uma loja; vazio: todas as que o acesso permite"`
}

// DivergenciasEmpresa é a mesma conferência (ConferenciaDivergencias) vista pela empresa, de todas as lojas, sem passar pelo portal do contador.
func (s *Service) DivergenciasEmpresa(ctx context.Context, q DivergenciasQuery) (ContabConfDivergencias, error) {
	if err := perms.Require(ctx, PermDivergencias); err != nil {
		return ContabConfDivergencias{}, err
	}
	mes, err := s.mesDe(q.Competencia)
	if err != nil {
		return ContabConfDivergencias{}, err
	}
	var uma *uuid.UUID
	if q.LojaID != "" {
		id, err := uuid.Parse(q.LojaID)
		if err != nil {
			return ContabConfDivergencias{}, apperr.Invalid(map[string]string{"loja_id": "Loja inválida."})
		}
		uma = &id
	}
	out := ContabConfDivergencias{Competencia: mes.Format("2006-01"), Itens: []ContabDivergencia{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var lojas []uuid.UUID
		if uma != nil {
			if err := perms.RequireLoja(ctx, tx, *uma); err != nil {
				return err
			}
			lojas = []uuid.UUID{*uma}
		} else {
			permitidas, todas, err := perms.Lojas(ctx, tx)
			if err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT id FROM lojas WHERE ativo AND ($2::boolean OR id = ANY($1::uuid[])) ORDER BY nome`, nuloLojas(permitidas), todas)
			if err != nil {
				return err
			}
			if lojas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
				return err
			}
		}
		// o contador conectado à empresa (um por vez): as checagens do registro 0100 são as mesmas que ele vê no portal
		ct := contadorDados{}
		var contador *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT contador_id FROM contab_vinculos WHERE status = 'conectado' AND contador_id IS NOT NULL`).Scan(&contador); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if contador != nil {
			if ct, err = s.dadosDoContador(ctx, *contador); err != nil {
				return err
			}
		}
		for _, l := range lojas {
			col, err := s.coletar(ctx, tx, mes, ContabParamsSPED{Competencia: out.Competencia, LojaID: l, conferencia: true}, ct)
			if err != nil {
				return err
			}
			pend, err := s.divergenciasDaLoja(ctx, tx, mes, col, l)
			if err != nil {
				return err
			}
			out.somar(col.loja, pend)
		}
		return nil
	})
	return out, err
}

// CSVDivergencias exporta a lista da empresa (a proteção contra fórmula é a do planilha.ToCSV).
func (s *Service) CSVDivergencias(ctx context.Context, q DivergenciasQuery) (Arquivo, error) {
	r, err := s.DivergenciasEmpresa(ctx, q)
	if err != nil {
		return Arquivo{}, err
	}
	var linhas [][]string
	for _, d := range r.Itens {
		linhas = append(linhas, []string{d.Gravidade, d.Loja, d.Referencia, d.Texto, d.Codigo, rotuloOnde[d.Onde]})
	}
	b, err := planilha.ToCSV([]string{"Gravidade", "Loja", "Referência", "Descrição", "Código", "Onde corrigir"}, linhas)
	if err != nil {
		return Arquivo{}, err
	}
	return Arquivo{Nome: "divergencias-fiscais-" + r.Competencia + ".csv", Tipo: "text/csv; charset=utf-8", Conteudo: b}, nil
}

var rotuloOnde = map[string]string{"fiscal": "Fiscal", "cadastros": "Cadastros", "itens": "Produtos e serviços", "compras": "Compras e notas recebidas", "financeiro": "Financeiro"}

// CSVConferenciaCFOP exporta a visão por CFOP e CST (mesmos números da tela, com a marca de devolução).
func (s *Service) CSVConferenciaCFOP(ctx context.Context, q ConferenciaQuery) (Arquivo, error) {
	o, err := s.ConferenciaCFOP(ctx, q)
	if err != nil {
		return Arquivo{}, err
	}
	var l [][]string
	for _, x := range o.CFOP {
		dev := "não"
		if x.Devolucao {
			dev = "sim"
		}
		l = append(l, []string{x.Operacao, x.CFOP, x.CST, dev, fmt.Sprint(x.Documentos), x.ValorItens.StringFixed(2), x.BaseICMS.StringFixed(2), x.ICMS.StringFixed(2), x.ST.StringFixed(2)})
	}
	b, err := planilha.ToCSV([]string{"operacao", "cfop", "cst", "devolucao", "documentos", "valor_itens", "base_icms", "icms", "icms_st"}, l)
	if err != nil {
		return Arquivo{}, err
	}
	return Arquivo{Nome: "conferencia-cfop-" + o.Competencia + ".csv", Tipo: "text/csv; charset=utf-8", Conteudo: b}, nil
}

var _ = apperr.Forbidden
var _ = perms.Require
