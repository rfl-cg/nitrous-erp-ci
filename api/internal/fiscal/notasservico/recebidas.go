package notasservico

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// NFS-e recebida (serviço que a empresa contratou): a nota fica em notas_compras (tipo nfse, importada pelo XML) e daqui sai a conta a pagar,
// um lançamento de origem «nfse_recebida» pelo mesmo mecanismo da nota fiscal avulsa (financeiro.SincronizarOrigem): sincroniza, estorna ao
// descartar a nota e aparece em «Ver no financeiro».
//
// Regra do valor a pagar (fonte: leiaute da NFS-e Nacional, NFSe_v1.01.xsd, e FAQ do portal gov.br/nfse):
//   vLiq = vServ - descontos incondicionado e condicionado - vTotalRet, com vTotalRet = vRetCP (INSS) + vRetIRRF + vRetCSLL + ISSQN retido.
//   PIS e COFINS (vPis/vCofins) não entram no vLiq: quando retidos (tpRetPisCofins, tabela 0 a 9 do XSD) a empresa os retém e saem do valor a pagar aqui.
//   O CSLL desconta quando há vRetCSLL; o tipo de retenção que diz «CSLL retido» sem valor pede confirmação.
//   ISSQN só sai quando retido pelo tomador (tpRetISSQN = 2). Retido pelo intermediário (3), a retenção não é da empresa: aparece, sem descontar.
// A conta a pagar é o líquido devido ao prestador; as retenções são recolhidas pela empresa em guias próprias (não geradas aqui).

// RetencaoNFSe é uma linha do quadro de retenções.
type RetencaoNFSe struct {
	Tributo string `json:"tributo" enum:"ISS,IRRF,PIS,COFINS,CSLL,INSS"`
	Valor   string `json:"valor" doc:"Valor do tributo na nota"`
	Retido  bool   `json:"retido" doc:"A empresa retém este tributo (sai do valor a pagar ao prestador)"`
	Nota    string `json:"nota,omitempty"`
}

// ContaPagarNFSe é a conta a pagar já lançada a partir da nota.
type ContaPagarNFSe struct {
	ID         uuid.UUID `json:"id"`
	Numero     int64     `json:"numero"`
	Vencimento string    `json:"vencimento"`
	Valor      string    `json:"valor"`
	Status     string    `json:"status"`
}

// NFSeRecebida é a nota de compra do tipo NFS-e com o que o XML diz do serviço e da retenção.
type NFSeRecebida struct {
	Nota               notas.NotaCompra `json:"nota"`
	Descricao          string           `json:"descricao"`
	CodigoTributacao   string           `json:"codigo_tributacao"`
	Competencia        string           `json:"competencia" doc:"AAAA-MM-DD"`
	ValorServico       string           `json:"valor_servico"`
	Descontos          string           `json:"descontos" doc:"Descontos incondicionado e condicionado"`
	AliquotaISS        string           `json:"aliquota_iss"`
	ValorISS           string           `json:"valor_iss"`
	Retencoes          []RetencaoNFSe   `json:"retencoes"`
	TotalRetido        string           `json:"total_retido" doc:"Soma do que a empresa retém"`
	ValorPagar         string           `json:"valor_pagar" doc:"Líquido devido ao prestador: o valor da conta a pagar"`
	FornecedorCadastro bool             `json:"fornecedor_cadastrado" doc:"false: o prestador será cadastrado como fornecedor ao lançar a conta"`
	VencimentoSugerido string           `json:"vencimento_sugerido" doc:"AAAA-MM-DD"`
	ContaPagar         *ContaPagarNFSe  `json:"conta_pagar"`
	PodeLancar         bool             `json:"pode_lancar"`
	Motivo             string           `json:"motivo" doc:"Motivo pelo qual não é possível lançar, quando for o caso"`
	Avisos             []string         `json:"avisos" doc:"Pontos de atenção que não impedem o lançamento"`
	Confirmacoes       []string         `json:"confirmacoes" doc:"Pontos que afetam o valor ou o prazo: o lançamento só segue com confirmar=true"`
}

// LancarContaPagarNFSeInput são as escolhas do lançamento; o valor, o fornecedor e a descrição vêm da nota.
type LancarContaPagarNFSeInput struct {
	Vencimento       string     `json:"vencimento" doc:"AAAA-MM-DD"`
	FormaPagamentoID uuid.UUID  `json:"forma_pagamento_id" doc:"Forma de pagamento da conta a pagar"`
	ContaBancariaID  uuid.UUID  `json:"conta_bancaria_id" doc:"Ativa e disponível na loja da nota"`
	PlanoContaID     uuid.UUID  `json:"plano_conta_id" doc:"Conta do plano, de pagamento"`
	CentroCustoID    *uuid.UUID `json:"centro_custo_id,omitempty" required:"false" doc:"Centro de custo (opcional)"`
	Observacao       string     `json:"observacao,omitempty" required:"false" maxLength:"1500" doc:"Observação da conta; o texto padrão traz o número da nota, o prestador e as retenções"`
	Confirmar        bool       `json:"confirmar,omitempty" required:"false" doc:"Confirma os pontos listados em «confirmacoes» da nota (valor líquido do XML diferente do cálculo, retenção indicada sem valor, desconto condicionado)"`
}

type quadroNFSe struct {
	servico, descontos, retido, pagar decimal.Decimal
	linhas                            []RetencaoNFSe
	avisos, confirmacoes              []string
	pisCofinsRetidos                  bool
}

// retidosPisCofinsCsll traduz o tpRetPisCofins (tabela 0 a 9 do XSD) em quais tributos a empresa retém. ok=false: código fora da tabela.
func retidosPisCofinsCsll(cod int) (pis, cofins, csll, ok bool) {
	switch cod {
	case 0, 2:
		return false, false, false, true
	case 1, 4:
		return true, true, false, true
	case 3:
		return true, true, true, true
	case 5:
		return true, false, false, true
	case 6:
		return false, true, false, true
	case 7:
		return false, true, true, true
	case 8:
		return false, false, true, true
	case 9:
		return true, false, true, true
	}
	return false, false, false, false
}

// documentoPrestador é o CNPJ (numérico ou alfanumérico) ou CPF do prestador, só com letras e dígitos; vazio para NIF ou sem documento.
func documentoPrestador(l *nfse.Lida) string { return br.Doc(l.Prestador.Documento()) }

func quadroRetencoes(l *nfse.Lida) quadroNFSe {
	q := quadroNFSe{avisos: []string{}, confirmacoes: []string{}}
	q.servico = num.DecOuZero(l.VServ)
	descCond := num.DecOuZero(l.VDescCond)
	q.descontos = num.DecOuZero(l.VDescIncond).Add(descCond)
	linha := func(tributo string, v decimal.Decimal, retido bool, nota string) {
		if v.IsZero() && !retido {
			return
		}
		q.linhas = append(q.linhas, RetencaoNFSe{Tributo: tributo, Valor: num.S2(v), Retido: retido, Nota: nota})
		if retido {
			q.retido = q.retido.Add(v)
		}
	}
	pisRet, cofinsRet, csllRet, okTipo := retidosPisCofinsCsll(l.TpRetPisCofins)
	if !okTipo {
		q.avisos = append(q.avisos, fmt.Sprintf("Tipo de retenção de PIS/COFINS/CSLL (%d) fora da tabela do leiaute: PIS e COFINS tratados como não retidos.", l.TpRetPisCofins))
	}
	semValor := func(nome string) {
		q.confirmacoes = append(q.confirmacoes, nome+" está indicado como retido na nota, mas sem valor: nada é descontado do valor a pagar. Confira com o prestador antes de confirmar.")
	}

	// Competência de 2027 em diante: não há retenção de PIS nem de Cofins, mesmo que o XML diga que há (LC 214/2025, arts. 502 e 509).
	extintos := competenciaSemPISCOFINS(l.Competencia)
	if extintos && (pisRet || cofinsRet) {
		q.confirmacoes = append(q.confirmacoes, avisoPISCOFINSRetidos)
		pisRet, cofinsRet = false, false
	}

	iss := num.DecOuZero(l.VISS)
	issRetido := l.TpRetISSQN == 2
	issNota := ""
	switch {
	case l.TpRetISSQN == 3:
		issNota = "Retido pelo intermediário: não é retenção da empresa."
	case issRetido && iss.IsZero():
		q.avisos = append(q.avisos, "ISS indicado como retido pelo tomador, mas a nota não informa o valor do ISS.")
	}
	if iss.IsPositive() || issRetido {
		linha("ISS", iss, issRetido && iss.IsPositive(), issNota)
	}
	irrf, cp, csll := num.DecOuZero(l.VRetIRRF), num.DecOuZero(l.VRetCP), num.DecOuZero(l.VRetCSLL)
	linha("IRRF", irrf, irrf.IsPositive(), "")
	if csllRet && csll.IsZero() {
		semValor("CSLL")
		linha("CSLL", csll, false, "Indicado como retido, sem valor")
	} else {
		note := ""
		if csll.IsPositive() && !csllRet {
			note = "Valor informado com o tipo de retenção «não retido»: descontado mesmo assim"
		}
		linha("CSLL", csll, csll.IsPositive(), note)
	}
	linha("INSS", cp, cp.IsPositive(), "Contribuição previdenciária (vRetCP)")
	pis, cofins := num.DecOuZero(l.VPis), num.DecOuZero(l.VCofins)
	fedRetido := decimal.Zero
	for _, t := range []struct {
		nome string
		v    decimal.Decimal
		ret  bool
	}{{"PIS", pis, pisRet}, {"COFINS", cofins, cofinsRet}} {
		if t.ret && t.v.IsZero() {
			semValor(t.nome)
		}
		nota := ""
		if extintos {
			nota = notaPISCOFINSExtinto
		}
		linha(t.nome, t.v, t.ret && t.v.IsPositive(), nota)
		if t.ret {
			fedRetido = fedRetido.Add(t.v)
		}
	}

	q.pisCofinsRetidos = fedRetido.IsPositive()

	// O líquido do XML (vLiq) já desconta ISS retido, IRRF, CSLL e INSS e os descontos; PIS e COFINS retidos saem à parte.
	calc := q.servico.Sub(q.descontos).Sub(cp).Sub(irrf).Sub(csll)
	if issRetido {
		calc = calc.Sub(iss)
	}
	liq := calc
	if strings.TrimSpace(l.VLiq) != "" {
		liq = num.DecOuZero(l.VLiq)
		if liq.Sub(calc).Abs().GreaterThan(decimal.NewFromFloat(0.01)) {
			q.confirmacoes = append(q.confirmacoes, fmt.Sprintf("O valor líquido do XML (%s) difere do cálculo pelas retenções (%s): prevalece o do XML.", br.Reais(liq), br.Reais(calc)))
		}
	}
	if descCond.IsPositive() {
		q.confirmacoes = append(q.confirmacoes, fmt.Sprintf("A nota traz desconto condicionado de %s, já abatido do líquido: ele só vale se o pagamento ocorrer até a data da condição combinada com o prestador. Confira o vencimento.", br.Reais(descCond)))
	}
	q.pagar = liq.Sub(fedRetido)
	return q
}

func (s *Service) fornecedorDaNFSe(ctx context.Context, tx pgx.Tx, doc string) (*uuid.UUID, error) {
	if doc == "" {
		return nil, nil
	}
	var id uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = 'fornecedor' AND documento = $1 AND deleted_at IS NULL LIMIT 1`, doc).Scan(&id); {
	case err == nil:
		return &id, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	default:
		return nil, err
	}
}

func (s *Service) carregarNFSeRecebida(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*nfse.Lida, error) {
	var tipo, xml string
	if err := tx.QueryRow(ctx, `SELECT tipo, xml FROM notas_compras WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&tipo, &xml); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("Nota de compra")
		}
		return nil, err
	}
	if tipo != "nfse" {
		return nil, apperr.Conflict("Esta nota de compra é uma NF-e: a conta a pagar dela é gerada pela compra.")
	}
	l, err := nfse.Ler([]byte(xml))
	if err != nil {
		return nil, apperr.InvalidMsg("O XML armazenado desta NFS-e não pôde ser lido: " + err.Error() + ".")
	}
	return l, nil
}

// retencaoRecebidaPagaDepois: a nota recebida de 2026 com PIS ou Cofins retidos, paga de 2027 em diante, pede conferência.
func (s *Service) retencaoRecebidaPagaDepois(competencia string, q quadroNFSe) bool {
	return retencaoPagaDepoisDaVirada(competencia, q.pisCofinsRetidos, s.fiscal.Agora())
}

func (s *Service) montarNFSeRecebida(ctx context.Context, tx pgx.Tx, nota notas.NotaCompra, l *nfse.Lida) (NFSeRecebida, error) {
	q := quadroRetencoes(l)
	r := NFSeRecebida{Nota: nota, Descricao: l.Descricao, CodigoTributacao: l.CodTribNac, Competencia: l.Competencia, ValorServico: num.S2(q.servico),
		Descontos: num.S2(q.descontos), AliquotaISS: l.AliquotaISS, ValorISS: num.S2(num.DecOuZero(l.VISS)), Retencoes: q.linhas, TotalRetido: num.S2(q.retido),
		ValorPagar: num.S2(q.pagar), Avisos: q.avisos, Confirmacoes: q.confirmacoes}
	if r.Retencoes == nil {
		r.Retencoes = []RetencaoNFSe{}
	}
	if r.Competencia == "" {
		r.Competencia = nota.Emissao
	}
	if e, okData := br.DataISO(nota.Emissao); okData {
		r.VencimentoSugerido = e.AddDate(0, 0, 30).Format("2006-01-02")
	}
	doc := documentoPrestador(l)
	if doc == "" {
		r.Avisos = append(r.Avisos, "O prestador não tem CNPJ nem CPF no XML (NIF ou exterior): a conta é lançada sem fornecedor cadastrado.")
	} else if f, err := s.fornecedorDaNFSe(ctx, tx, doc); err != nil {
		return r, err
	} else {
		r.FornecedorCadastro = f != nil
	}
	if nota.ContaPagarID != nil {
		var c ContaPagarNFSe
		var v time.Time
		var valor decimal.Decimal
		err := tx.QueryRow(ctx, `SELECT id, numero, vencimento, valor + juros - desconto, CASE WHEN valor_pago >= valor + juros - desconto THEN 'confirmado' WHEN valor_pago > 0 THEN 'parcial'
				WHEN vencimento < (now() AT TIME ZONE 'America/Sao_Paulo')::date THEN 'atrasado' ELSE 'em_aberto' END
			FROM lancamentos WHERE id = $1`, *nota.ContaPagarID).Scan(&c.ID, &c.Numero, &v, &valor, &c.Status)
		if err == nil {
			c.Vencimento, c.Valor = v.Format("2006-01-02"), num.S2(valor)
			r.ContaPagar = &c
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return r, err
		}
	}
	switch {
	case r.ContaPagar != nil:
		r.Motivo = fmt.Sprintf("A conta a pagar nº %d já foi lançada.", r.ContaPagar.Numero)
	case l.Ambiente == 2:
		r.Motivo = "NFS-e de homologação não tem valor fiscal: não gera conta a pagar."
	case !q.pagar.IsPositive():
		r.Motivo = "O valor a pagar (serviço menos descontos e retenções) não é positivo."
	default:
		r.PodeLancar = true
	}
	if s.retencaoRecebidaPagaDepois(r.Competencia, q) {
		if r.PodeLancar { // antes de criar a conta pelo líquido, a pessoa confirma
			r.Confirmacoes = append(r.Confirmacoes, avisoRetencaoRecebida2027)
		} else {
			r.Avisos = append(r.Avisos, avisoRetencaoRecebida2027)
		}
	}
	return r, nil
}

// ObterNFSeRecebida mostra a NFS-e recebida com o quadro de retenções e a situação da conta a pagar.
func (s *Service) ObterNFSeRecebida(ctx context.Context, id uuid.UUID) (NFSeRecebida, error) {
	nota, err := s.fiscal.ObterNotaCompra(ctx, id) // fiscal.compras.ver e a loja do usuário
	if err != nil {
		return NFSeRecebida{}, err
	}
	var out NFSeRecebida
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := s.carregarNFSeRecebida(ctx, tx, id)
		if err != nil {
			return err
		}
		out, err = s.montarNFSeRecebida(ctx, tx, nota, l)
		return err
	})
	return out, err
}

// LancarContaPagarNFSe lança a conta a pagar da NFS-e recebida na loja da nota: fornecedor pelo CNPJ/CPF do prestador (cadastra se faltar), valor
// líquido (retenções descontadas) e observação com o quadro de retenções. Usa o mecanismo de origem do Financeiro (financeiro.SincronizarOrigem),
// o mesmo da nota fiscal avulsa: fechamento, forma, conta, plano e alçada da baixa automática valem como em qualquer lançamento.
func (s *Service) LancarContaPagarNFSe(ctx context.Context, id uuid.UUID, in LancarContaPagarNFSeInput) (NFSeRecebida, error) {
	if err := perms.Require(ctx, "fiscal.compras.ver"); err != nil {
		return NFSeRecebida{}, err
	}
	if err := perms.Require(ctx, "financeiro.pagar.criar"); err != nil {
		return NFSeRecebida{}, err
	}
	nota, err := s.fiscal.ObterNotaCompra(ctx, id) // a loja do usuário já é conferida aqui
	if err != nil {
		return NFSeRecebida{}, err
	}
	if nota.Tipo != "nfse" {
		return NFSeRecebida{}, apperr.Conflict("Esta nota de compra é uma NF-e: a conta a pagar dela é gerada pela compra.")
	}
	f := apperr.Fields{}
	venc, okDataV := br.DataISO(strings.TrimSpace(in.Vencimento))
	if !okDataV {
		f.Add("vencimento", "Informe o vencimento (AAAA-MM-DD).")
	}
	if in.FormaPagamentoID == uuid.Nil {
		f.Add("forma_pagamento_id", "Escolha a forma de pagamento.")
	}
	if in.ContaBancariaID == uuid.Nil {
		f.Add("conta_bancaria_id", "Escolha a conta bancária.")
	}
	if in.PlanoContaID == uuid.Nil {
		f.Add("plano_conta_id", "Escolha a conta do plano de contas.")
	}
	if err := f.Err(); err != nil {
		return NFSeRecebida{}, err
	}
	var l *nfse.Lida
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		l, e = s.carregarNFSeRecebida(ctx, tx, id)
		return e
	}); err != nil {
		return NFSeRecebida{}, err
	}
	if l.Ambiente == 2 {
		return NFSeRecebida{}, apperr.InvalidMsg("NFS-e de homologação não tem valor fiscal: não gera conta a pagar.")
	}
	q := quadroRetencoes(l)
	if !q.pagar.IsPositive() {
		return NFSeRecebida{}, apperr.InvalidMsg("O valor a pagar (serviço menos descontos e retenções) não é positivo.")
	}
	competencia := l.Competencia
	if competencia == "" {
		competencia = nota.Emissao
	}
	if s.retencaoRecebidaPagaDepois(competencia, q) {
		q.confirmacoes = append(q.confirmacoes, avisoRetencaoRecebida2027)
	}
	if len(q.confirmacoes) > 0 && !in.Confirmar {
		return NFSeRecebida{}, apperr.Invalid(map[string]string{"confirmar": "Confirme antes de lançar: " + strings.Join(q.confirmacoes, " ")})
	}

	// O fornecedor sai antes da conta (o cadastro tem a própria transação). Duas chamadas ao mesmo tempo podem tentar cadastrar o mesmo
	// prestador: quem perde a corrida acha o cadastro que o outro criou.
	doc := documentoPrestador(l)
	var fornecedor *uuid.UUID
	if doc != "" {
		p := l.Prestador
		cidade, uf := p.Municipio, p.UF
		if m, ok := ibge.PorCodigo(p.CodMun); ok {
			cidade, uf = m.Nome, m.UF
		}
		fornecedor, _, err = s.fiscal.GarantirPessoa(ctx, cadastros.Fornecedor, notas.NotaDestinatario{Documento: doc, Nome: p.Nome, IM: p.IM, CEP: p.CEP, Logradouro: p.Logradouro,
			Numero: p.Numero, Complemento: p.Complemento, Bairro: p.Bairro, Cidade: cidade, UF: uf, Telefone: p.Fone, Email: p.Email})
		if err != nil {
			var achado *uuid.UUID
			if e := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { achado, e = s.fornecedorDaNFSe(ctx, tx, doc); return e }); e != nil || achado == nil {
				return NFSeRecebida{}, err
			}
			fornecedor = achado
		}
	}

	numero := texto.Primeiro(l.NumeroNFSe, l.NumeroDPS)
	comp := l.Competencia
	if comp == "" {
		comp = nota.Emissao
	}
	dataComp, okDataC := br.DataISO(comp)
	if !okDataC {
		dataComp = venc
	}
	obs := fmt.Sprintf("NFS-e nº %s de %s (chave %s). Serviço %s", numero, l.Prestador.Nome, l.Chave, br.Reais(q.servico))
	if q.descontos.IsPositive() {
		obs += ", descontos " + br.Reais(q.descontos)
	}
	var ret []string
	for _, r := range q.linhas {
		if r.Retido {
			ret = append(ret, r.Tributo+" "+br.Reais(num.DecOuZero(r.Valor)))
		}
	}
	if len(ret) > 0 {
		obs += ". Retenções descontadas: " + strings.Join(ret, ", ")
	}
	obs += ". Líquido a pagar " + br.Reais(q.pagar) + "."
	if t := strings.TrimSpace(in.Observacao); t != "" {
		obs += "\n" + t
	}
	rotulo := "NFS-e nº " + numero + " - " + l.Prestador.Nome
	if len(rotulo) > 200 {
		rotulo = texto.LimitarBytes(rotulo, 200)
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, nota.LojaID); err != nil {
			return err
		}
		// Trava a nota: duas chamadas ao mesmo tempo não lançam duas contas (a segunda espera e encontra a primeira).
		var vivo bool
		if err := tx.QueryRow(ctx, `SELECT true FROM notas_compras WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&vivo); err != nil {
			return err
		}
		if _, qtd, err := financeiro.ResumoOrigem(ctx, tx, "nfse_recebida", id); err != nil {
			return err
		} else if qtd > 0 {
			return apperr.Conflict("Esta NFS-e já gerou a conta a pagar. Veja-a em Financeiro › Contas a pagar.")
		}
		forma, conta, plano := in.FormaPagamentoID, in.ContaBancariaID, in.PlanoContaID
		o := financeiro.Origem{Tipo: financeiro.Pagar, Origem: "nfse_recebida", ID: id, LojaID: nota.LojaID, Rotulo: rotulo, PessoaID: fornecedor, Data: dataComp,
			CentroCustoID: in.CentroCustoID, NFSe: numero, PlanoContaID: &plano, ContaBancariaID: &conta,
			Parcelas: []financeiro.ParcelaOrigem{{Vencimento: venc, Valor: q.pagar, FormaID: &forma, Observacao: obs}}}
		if _, err := financeiro.SincronizarOrigem(ctx, tx, o, true); err != nil {
			return err
		}
		if fornecedor != nil {
			if _, err := tx.Exec(ctx, `UPDATE notas_compras SET fornecedor_id = coalesce(fornecedor_id, $2) WHERE id = $1`, id, fornecedor); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "nota_compra", id, "conta_pagar_lancada", map[string]any{"valor": num.S2(q.pagar), "chave": l.Chave})
	})
	if err != nil {
		return NFSeRecebida{}, err
	}
	return s.ObterNFSeRecebida(ctx, id)
}
