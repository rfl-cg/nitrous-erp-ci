package financeiro

import (
	"context"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Tipos ----------

// CandidatoConciliacao é um lançamento (ou uma baixa que já existe) que pode ser ligado a uma linha do extrato.
type CandidatoConciliacao struct {
	LancamentoID uuid.UUID  `json:"lancamento_id"`
	Numero       int64      `json:"numero"`
	Tipo         string     `json:"tipo" enum:"pagar,receber"`
	Descricao    string     `json:"descricao"`
	EntidadeNome string     `json:"entidade_nome"`
	Parcela      int        `json:"parcela"`
	Parcelas     int        `json:"parcelas"`
	Vencimento   string     `json:"vencimento"`
	Total        string     `json:"total"`
	Saldo        string     `json:"saldo" doc:"Quanto ainda está em aberto"`
	BaixaID      *uuid.UUID `json:"baixa_id" doc:"Preenchido quando a correspondência é com uma baixa já registrada (a conciliação apenas vincula, sem nova baixa)"`
	BaixaData    string     `json:"baixa_data"`
	Valor        string     `json:"valor" doc:"Valor comparado com a linha do banco: o saldo em aberto ou o efeito da baixa"`
	Regra        string     `json:"regra" enum:"cpf_cnpj,exata,aproximada,descricao," doc:"Regra da conta bancária que fez o casamento (vazio na busca manual)"`
	Pontos       int        `json:"pontos" doc:"Confiança da sugestão, de 0 a 100"`
}

type ExtratoLinhaBancaria struct {
	ID               uuid.UUID             `json:"id"`
	ExtratoID        uuid.UUID             `json:"extrato_id"`
	Data             string                `json:"data"`
	Valor            string                `json:"valor" doc:"Positivo = entrada na conta; negativo = saída"`
	Descricao        string                `json:"descricao"`
	Documento        string                `json:"documento" doc:"Número do documento ou cheque informado pelo banco" sensivel:"pessoal"`
	ContraparteDoc   string                `json:"contraparte_doc" doc:"CPF ou CNPJ encontrado no texto do banco"`
	FITID            string                `json:"fitid"`
	TipoOFX          string                `json:"tipo_ofx"`
	Situacao         string                `json:"situacao" enum:"pendente,conciliada,ignorada"`
	Regra            string                `json:"regra" enum:"cpf_cnpj,exata,aproximada,descricao,manual,nova,salva,tolerancia,divisao,cartao," doc:"Como a linha foi resolvida: uma das regras da conta, a escolha manual, o lançamento criado da linha, uma regra salva (salva, ou tolerancia quando coube na tolerância dela) ou a divisão em vários lançamentos"`
	LancamentoID     *uuid.UUID            `json:"lancamento_id"`
	Lancamento       *CandidatoConciliacao `json:"lancamento" doc:"Lançamento vinculado (linha conciliada)"`
	BaixaID          *uuid.UUID            `json:"baixa_id"`
	BaixaCriada      bool                  `json:"baixa_criada" doc:"A baixa nasceu desta conciliação: desfazer estorna a baixa"`
	LancamentoCriado bool                  `json:"lancamento_criado" doc:"O lançamento nasceu desta linha: desfazer também o cancela"`
	ResolvidaEm      *time.Time            `json:"resolvida_em"`
	ResolvidaPor     string                `json:"resolvida_por"`
	Sugestao         *CandidatoConciliacao `json:"sugestao" doc:"Melhor correspondência pelas regras ativadas da conta (só nas linhas pendentes)"`
	Agrupada         bool                  `json:"agrupada" doc:"A linha liquidou vários lançamentos (itens)"`
	Itens            []ItemConciliacao     `json:"itens" doc:"Lançamentos da linha agrupada"`
	LoteID           *uuid.UUID            `json:"lote_id" doc:"Lote de conciliação em que a linha foi resolvida"`
	RegraID          *uuid.UUID            `json:"regra_id" doc:"Regra salva que resolveu a linha"`
	RegraNome        string                `json:"regra_nome"`
	Proposta         *PropostaConciliacao  `json:"proposta" doc:"O que o sistema faria com a linha pendente (regra salva, sugestão da conta ou tolerância), com a confiança. É o que o lote aceita."`

	valor decimal.Decimal
	data  time.Time
}

type FiltroExtratoLinhas struct {
	Situacao string `query:"situacao" enum:"pendente,conciliada,ignorada," doc:"Vazio: todas"`
	Q        string `query:"q" doc:"Descrição, documento ou valor"`
	Page     int    `query:"page" default:"1" minimum:"1"`
	PerPage  int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type PaginaExtratoLinhas struct {
	Extrato ExtratoBancario        `json:"extrato"`
	Items   []ExtratoLinhaBancaria `json:"items"`
	Total   int                    `json:"total" doc:"Linhas que passam no filtro"`
	Page    int                    `json:"page"`
	PerPage int                    `json:"per_page"`

	ComProposta int `json:"com_proposta" doc:"Linhas pendentes do extrato inteiro que têm proposta (regra salva, regra da conta ou tolerância)"`
	SemProposta int `json:"sem_proposta" doc:"Linhas pendentes do extrato inteiro sem proposta"`
}

type ConciliarLinhaInput struct {
	CodigoGerente string     `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	LancamentoID  uuid.UUID  `json:"lancamento_id"`
	BaixaID       *uuid.UUID `json:"baixa_id,omitempty" required:"false" doc:"Vincula a linha a uma baixa existente (sem nova baixa). Vazio: registra a baixa com a data e o valor do banco."`
	Regra         string     `json:"regra,omitempty" required:"false" enum:"cpf_cnpj,exata,aproximada,descricao,manual," doc:"Regra da sugestão aceita (registrada na linha). Vazio: manual"`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Conciliar mesmo havendo cobrança desta conta na maquininha (sem isso, 409 cobranca-na-maquininha)"`
}

type CriarLancamentoLinhaInput struct {
	CodigoGerente    string     `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	Descricao        string     `json:"descricao,omitempty" required:"false" maxLength:"200" doc:"Vazio: o texto do banco"`
	PlanoContaID     uuid.UUID  `json:"plano_conta_id" doc:"Conta do plano de pagamento (saída) ou recebimento (entrada)"`
	CentroCustoID    *uuid.UUID `json:"centro_custo_id,omitempty" required:"false"`
	FormaPagamentoID uuid.UUID  `json:"forma_pagamento_id"`
	PessoaID         *uuid.UUID `json:"pessoa_id,omitempty" required:"false"`
	FuncionarioID    *uuid.UUID `json:"funcionario_id,omitempty" required:"false"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"2000"`
}

// ---------- Casamento por regras ----------

var palavrasVazias = map[string]bool{"de": true, "da": true, "do": true, "das": true, "dos": true, "e": true, "ltda": true, "me": true, "sa": true, "epp": true,
	"eireli": true, "pix": true, "ted": true, "doc": true, "recebido": true, "recebida": true, "enviado": true, "enviada": true, "pagto": true, "pagamento": true,
	"transf": true, "transferencia": true, "debito": true, "credito": true, "compra": true, "tarifa": true, "boleto": true, "liquidacao": true}

// palavras separa o texto do banco ou do lançamento em palavras minúsculas e sem acento. Usa br.NormalizeSep, para que tab,
// quebra de linha e espaço sem quebra separem as palavras em vez de colá-las (ROB-115).
func palavras(s string) []string {
	return strings.FieldsFunc(br.NormalizeSep(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// semelhanca de 0 a 1 entre o texto do banco e o do lançamento: o maior entre a distância de edição do texto
// inteiro e a fração das palavras do lançamento (sem "ltda", "pix"…) que aparecem no texto do banco.
func semelhanca(banco, lanc string) float64 {
	pb, pl := palavras(banco), palavras(lanc)
	if len(pb) == 0 || len(pl) == 0 {
		return 0
	}
	sb, sl := strings.Join(pb, " "), strings.Join(pl, " ")
	if len([]rune(sb)) > 200 {
		sb = string([]rune(sb)[:200])
	}
	if len([]rune(sl)) > 200 {
		sl = string([]rune(sl)[:200])
	}
	rb, rl := []rune(sb), []rune(sl)
	melhor := 1 - float64(br.Levenshtein(rb, rl))/float64(max(len(rb), len(rl)))
	noBanco := map[string]bool{}
	for _, p := range pb {
		noBanco[p] = true
	}
	total, achou := 0, 0
	for _, p := range pl {
		if palavrasVazias[p] {
			continue
		}
		total++
		if noBanco[p] {
			achou++
		}
	}
	if total > 0 {
		melhor = math.Max(melhor, float64(achou)/float64(total))
	}
	return melhor
}

type candRaw struct {
	CandidatoConciliacao
	fantasia string
	doc      string
	valorCmp decimal.Decimal
	dataRef  time.Time
}

// pontuar aplica as regras ligadas da conta (CPF/CNPJ, exata, aproximada ±5 dias, descrição ≥ 80%) e devolve a melhor.
// Todas exigem o mesmo valor; o chamador só passa candidatos com o valor igual.
func pontuar(c ContaBancaria, l *ExtratoLinhaBancaria, k candRaw) (string, int) {
	regra, pontos := "", 0
	melhor := func(r string, p int) {
		if p > pontos {
			regra, pontos = r, p
		}
	}
	dias := int(math.Abs(l.data.Sub(k.dataRef).Hours() / 24))
	if c.RegraCPFCNPJ && l.ContraparteDoc != "" && k.doc == l.ContraparteDoc {
		melhor("cpf_cnpj", 98)
	}
	if c.RegraExata && dias == 0 {
		melhor("exata", 95)
	}
	if c.RegraAproximada && dias <= 5 {
		melhor("aproximada", 90-2*dias)
	}
	if c.RegraDescricao {
		sim := math.Max(semelhanca(l.Descricao, k.Descricao), math.Max(semelhanca(l.Descricao, k.EntidadeNome), semelhanca(l.Descricao, k.fantasia)))
		if sim >= 0.8 {
			melhor("descricao", 60+int(math.Round(sim*30)))
		}
	}
	return regra, pontos
}

// candSQL junta os lançamentos em aberto e as baixas já dadas na conta que ainda não estão ligadas a nenhuma linha.
// $1 = tipo, $2 = lojas onde a conta existe, $3 = conta.
func candSQL() string {
	campos := `l.id, l.numero, l.tipo, l.descricao, coalesce(p.razao_social, p.nome, fu.nome, '') AS entidade, coalesce(p.nome, '') AS fantasia, l.parcela, l.parcelas,
		l.vencimento, l.valor + l.juros - l.desconto AS total, greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0) AS saldo,`
	juncoes := `LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id`
	return `SELECT * FROM (
		SELECT ` + campos + ` NULL::uuid AS baixa_id, NULL::date AS baixa_data,
			greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0) AS valor_cmp, l.vencimento AS data_ref,
			` + db.DocumentoSQL("p.documento") + ` AS doc
		FROM lancamentos l ` + juncoes + `
		WHERE l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.transferencia_id IS NULL AND l.tipo = $1 AND l.loja_id = ANY($2)
			AND l.valor + l.juros - l.desconto - l.valor_pago > 0
		UNION ALL
		SELECT ` + strings.NewReplacer(" AS entidade", "", " AS fantasia", "", " AS total", "", " AS saldo", "").Replace(campos) + ` b.id, b.data, ` + efeitoBaixaSQL + `, b.data, ` + db.DocumentoSQL("p.documento") + `
		FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id ` + juncoes + `
		WHERE b.estornada_em IS NULL AND b.conta_id = $3 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND l.tipo = $1
			AND NOT EXISTS (SELECT 1 FROM extrato_linhas x WHERE x.baixa_id = b.id)
			AND NOT EXISTS (SELECT 1 FROM extrato_linha_itens i WHERE i.baixa_id = b.id)
	) c`
}

func lerCand(r pgx.CollectableRow) (candRaw, error) {
	var k candRaw
	var venc time.Time
	var total, saldo decimal.Decimal
	var bdata *time.Time
	err := r.Scan(&k.LancamentoID, &k.Numero, &k.Tipo, &k.Descricao, &k.EntidadeNome, &k.fantasia, &k.Parcela, &k.Parcelas, &venc, &total, &saldo,
		&k.BaixaID, &bdata, &k.valorCmp, &k.dataRef, &k.doc)
	k.Vencimento, k.Total, k.Saldo, k.BaixaData, k.Valor = venc.Format("2006-01-02"), num.S2(total), num.S2(saldo), num.DStr(bdata), num.S2(k.valorCmp)
	return k, err
}

func lojasDaConta(ctx context.Context, tx pgx.Tx, contaID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT loja_id FROM conta_bancaria_lojas WHERE conta_id = $1`, contaID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// chaveCand identifica o lançamento (ou a baixa) de um candidato: cada um é sugerido para uma linha só.
func chaveCand(c CandidatoConciliacao) string {
	chave := c.LancamentoID.String()
	if c.BaixaID != nil {
		chave += "/" + c.BaixaID.String()
	}
	return chave
}

func tipoDaLinha(valor decimal.Decimal) string {
	if valor.IsPositive() {
		return Receber
	}
	return Pagar
}

// sugerir preenche a melhor sugestão de cada linha pendente. Cada lançamento (ou baixa) é sugerido para uma linha só:
// os casamentos mais fortes são atribuídos primeiro.
// usados traz os lançamentos que as regras salvas já reservaram para outras linhas (pode ser nil).
func sugerir(ctx context.Context, tx pgx.Tx, conta ContaBancaria, linhas []*ExtratoLinhaBancaria, usados map[string]bool) error {
	porTipo := map[string][]string{}
	vistos := map[string]bool{}
	for _, l := range linhas {
		if l.Situacao != "pendente" {
			continue
		}
		t, v := tipoDaLinha(l.valor), l.valor.Abs().StringFixed(2)
		if !vistos[t+"|"+v] {
			vistos[t+"|"+v] = true
			porTipo[t] = append(porTipo[t], v)
		}
	}
	if len(porTipo) == 0 {
		return nil
	}
	lojas, err := lojasDaConta(ctx, tx, conta.ID)
	if err != nil {
		return err
	}
	cands := map[string][]candRaw{}
	for _, t := range slices.Sorted(maps.Keys(porTipo)) { // ordem fixa (ROB-79)
		valores := porTipo[t]
		rows, err := tx.Query(ctx, candSQL()+` WHERE c.valor_cmp = ANY($4::text[]::numeric[])`, t, lojas, conta.ID, valores)
		if err != nil {
			return err
		}
		lista, err := pgx.CollectRows(rows, lerCand)
		if err != nil {
			return err
		}
		for _, k := range lista {
			chave := t + "|" + k.valorCmp.StringFixed(2)
			cands[chave] = append(cands[chave], k)
		}
	}
	type par struct {
		l      *ExtratoLinhaBancaria
		ordem  int
		k      candRaw
		regra  string
		pontos int
		dias   float64
	}
	var pares []par
	for i, l := range linhas {
		if l.Situacao != "pendente" {
			continue
		}
		for _, k := range cands[tipoDaLinha(l.valor)+"|"+l.valor.Abs().StringFixed(2)] {
			if r, p := pontuar(conta, l, k); p > 0 {
				pares = append(pares, par{l, i, k, r, p, math.Abs(l.data.Sub(k.dataRef).Hours())})
			}
		}
	}
	sort.SliceStable(pares, func(a, b int) bool {
		x, y := pares[a], pares[b]
		switch {
		case x.pontos != y.pontos:
			return x.pontos > y.pontos
		case x.dias != y.dias:
			return x.dias < y.dias
		case x.k.Numero != y.k.Numero:
			return x.k.Numero < y.k.Numero
		}
		return x.ordem < y.ordem
	})
	usadoCand, usadaLinha := map[string]bool{}, map[int]bool{}
	for k := range usados {
		usadoCand[k] = true
	}
	for _, p := range pares {
		chave := chaveCand(p.k.CandidatoConciliacao)
		if usadoCand[chave] || usadaLinha[p.ordem] {
			continue
		}
		usadoCand[chave], usadaLinha[p.ordem] = true, true
		c := p.k.CandidatoConciliacao
		c.Regra, c.Pontos = p.regra, p.pontos
		p.l.Sugestao = &c
	}
	return nil
}

// ---------- Leitura das linhas ----------

const linhaSelect = `SELECT x.id, x.extrato_id, x.data, x.valor, x.descricao, x.documento, x.contraparte_doc, x.fitid, x.tipo_ofx, x.situacao, x.regra,
		x.lancamento_id, x.baixa_id, x.baixa_criada, x.lancamento_criado, x.resolvida_em, coalesce(x.resolvida_por, ''),
		x.agrupada, x.lote_id, x.regra_id, coalesce((SELECT r.nome FROM conciliacao_regras r WHERE r.id = x.regra_id), '') FROM extrato_linhas x`

func lerLinhaExtrato(r pgx.CollectableRow) (ExtratoLinhaBancaria, error) {
	var l ExtratoLinhaBancaria
	err := r.Scan(&l.ID, &l.ExtratoID, &l.data, &l.valor, &l.Descricao, &l.Documento, &l.ContraparteDoc, &l.FITID, &l.TipoOFX, &l.Situacao, &l.Regra,
		&l.LancamentoID, &l.BaixaID, &l.BaixaCriada, &l.LancamentoCriado, &l.ResolvidaEm, &l.ResolvidaPor, &l.Agrupada, &l.LoteID, &l.RegraID, &l.RegraNome)
	l.Data, l.Valor = l.data.Format("2006-01-02"), l.valor.StringFixed(2)
	l.Itens = []ItemConciliacao{} // o contrato não admite null; `carregarItens` preenche as divididas
	return l, err
}

// ligar carrega o resumo do lançamento ligado a cada linha conciliada.
func ligar(ctx context.Context, tx pgx.Tx, linhas []*ExtratoLinhaBancaria) error {
	var ids []uuid.UUID
	for _, l := range linhas {
		if l.LancamentoID != nil {
			ids = append(ids, *l.LancamentoID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.numero, l.tipo, l.descricao, coalesce(p.razao_social, p.nome, fu.nome, ''), l.parcela, l.parcelas, l.vencimento,
			l.valor + l.juros - l.desconto, greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)
		FROM lancamentos l LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id WHERE l.id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	porID := map[uuid.UUID]*CandidatoConciliacao{}
	for rows.Next() {
		var c CandidatoConciliacao
		var venc time.Time
		var total, saldo decimal.Decimal
		if err := rows.Scan(&c.LancamentoID, &c.Numero, &c.Tipo, &c.Descricao, &c.EntidadeNome, &c.Parcela, &c.Parcelas, &venc, &total, &saldo); err != nil {
			rows.Close()
			return err
		}
		c.Vencimento, c.Total, c.Saldo = venc.Format("2006-01-02"), num.S2(total), num.S2(saldo)
		porID[c.LancamentoID] = &c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range linhas {
		if l.LancamentoID == nil || porID[*l.LancamentoID] == nil {
			continue
		}
		c := *porID[*l.LancamentoID]
		c.Valor, c.BaixaID = num.S2(l.valor.Abs()), l.BaixaID
		l.Lancamento = &c
	}
	return carregarItens(ctx, tx, linhas)
}

func (s *Service) ListarLinhasExtrato(ctx context.Context, extratoID uuid.UUID, fl FiltroExtratoLinhas) (PaginaExtratoLinhas, error) {
	if err := perms.Require(ctx, permVerExtrato); err != nil {
		return PaginaExtratoLinhas{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := db.NovaJanela(page, per, 50, 200)
	page, per = j.Page, j.Per
	out := PaginaExtratoLinhas{Items: []ExtratoLinhaBancaria{}, Page: page, PerPage: per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out.Extrato, err = obterExtrato(ctx, tx, extratoID); err != nil {
			return err
		}
		c := db.NovasCondicoes("x.extrato_id = $1").ComArgs(extratoID)
		if fl.Situacao != "" {
			c.Add("x.situacao = ?", fl.Situacao)
		}
		if err := c.Buscar(ctx, tx, "extrato_linhas x", busca.Colunas{Texto: []string{"x.descricao"}, Codigo: []string{"x.documento", "x.valor::text", "x.contraparte_doc"}}, fl.Q); err != nil {
			return err
		}
		w := " " + c.Clausula()
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM extrato_linhas x`+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, linhaSelect+w+` ORDER BY x.data DESC, x.chave`+limite, c.Args...)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, lerLinhaExtrato)
		if err != nil {
			return err
		}
		ptrs := make([]*ExtratoLinhaBancaria, len(itens))
		for i := range itens {
			ptrs[i] = &itens[i]
		}
		if err := ligar(ctx, tx, ptrs); err != nil {
			return err
		}
		// a proposta de cada linha pendente vem do extrato inteiro (cada lançamento é proposto a uma linha só), não só desta página
		pend, _, err := s.pendentesComProposta(ctx, tx, out.Extrato)
		if err != nil {
			return err
		}
		porID := make(map[uuid.UUID]*ExtratoLinhaBancaria, len(pend))
		for _, p := range pend {
			porID[p.ID] = p
			if p.Proposta != nil {
				out.ComProposta++
			} else {
				out.SemProposta++
			}
		}
		for _, l := range ptrs {
			if p := porID[l.ID]; p != nil {
				l.Sugestao, l.Proposta = p.Sugestao, p.Proposta
			}
		}
		out.Items = itens
		return nil
	})
	return out, err
}

// Candidatos lista outros lançamentos que a pessoa pode escolher para a linha ("Escolher outro lançamento"), do valor
// mais próximo ao mais distante.
//
// Com agrupar (a tela de dividir a linha em vários lançamentos) vêm só lançamentos em aberto, de qualquer valor, do
// vencimento mais próximo da data da linha ao mais distante.
func (s *Service) Candidatos(ctx context.Context, extratoID, linhaID uuid.UUID, q string, agrupar bool) ([]CandidatoConciliacao, error) {
	if err := perms.Require(ctx, permVerExtrato); err != nil {
		return nil, err
	}
	out := []CandidatoConciliacao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := obterExtrato(ctx, tx, extratoID)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, linhaSelect+` WHERE x.id = $1 AND x.extrato_id = $2`, linhaID, extratoID)
		if err != nil {
			return err
		}
		l, err := pgx.CollectExactlyOneRow(rows, lerLinhaExtrato)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Linha do extrato")
		}
		if err != nil {
			return err
		}
		tipo := tipoDaLinha(l.valor)
		if err := perms.Require(ctx, permLanc(tipo, "ver")); err != nil {
			return err
		}
		lojas, err := lojasDaConta(ctx, tx, e.ContaID)
		if err != nil {
			return err
		}
		args := []any{tipo, lojas, e.ContaID, l.valor.Abs().StringFixed(2), l.data}
		filtro, ordem := "", ` ORDER BY abs(c.valor_cmp - $4::numeric), abs(c.data_ref - $5::date), c.numero LIMIT 30`
		if agrupar {
			filtro, ordem = ` WHERE c.baixa_id IS NULL`, ` ORDER BY abs(c.data_ref - $5::date), c.numero, $4::numeric LIMIT 100`
		}
		if q = strings.TrimSpace(q); q != "" {
			var cond string
			cond, args = busca.Em(busca.Colunas{Texto: []string{"c.descricao", "c.fantasia", "c.entidade"}, Exato: []string{"c.numero::text"}}, q, busca.Termos(q), false, args)
			if filtro == "" {
				filtro = ` WHERE ` + cond
			} else {
				filtro += ` AND ` + cond
			}
		}
		rows, err = tx.Query(ctx, candSQL()+filtro+ordem, args...)
		if err != nil {
			return err
		}
		lista, err := pgx.CollectRows(rows, lerCand)
		if err != nil {
			return err
		}
		conta, err := obterConta(ctx, tx, e.ContaID)
		if err != nil {
			return err
		}
		for _, k := range lista {
			c := k.CandidatoConciliacao
			if r, p := pontuar(conta, &l, k); k.valorCmp.Equal(l.valor.Abs()) && p > 0 {
				c.Regra, c.Pontos = r, p
			}
			out = append(out, c)
		}
		return nil
	})
	return out, err
}
