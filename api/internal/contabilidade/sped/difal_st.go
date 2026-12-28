package sped

// Apuração do ICMS-ST (E200 a E250) e do DIFAL e FCP do destino (C101, E300 a E316) da EFD ICMS/IPI. Só entra no arquivo quando
// a loja liga a chave (Entrada.DifalST diferente de nil); desligada, nada muda.
//
// Fontes: Guia Prático da EFD ICMS/IPI 3.2.2 (atualização de 11/02/2026), registros 0015, C100 (nota «IMPORTANTE» e exceção 2),
// C101, C190, E200 a E250 e E300 a E316 (http://sped.rfb.gov.br/arquivo/download/8112); o 3.2.3 (leiaute 021, 2027) só
// acrescenta o IND_BENEFICIO ao E220. Os códigos de obrigação são os da Tabela 5.4 (OBR_ICMS_RECOL) e o formato dos ajustes o
// da Tabela 5.1.1 (AJ_APUR_DED), ambas distribuídas com o PVA.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Guia são os dados de um recolhimento que não saem das notas.
type Guia struct {
	CodReceita string
	Vencimento time.Time
}

func (g Guia) completa() bool { return g.CodReceita != "" && !g.Vencimento.IsZero() }

// ParamsUF são os dados de uma UF: a inscrição de substituto (registro 0015), as guias e os saldos credores anteriores.
type ParamsUF struct {
	UF, IEST                      string
	ST, DIFAL, FCP                Guia
	SaldoST, SaldoDIFAL, SaldoFCP decimal.Decimal
}

// AjusteDoc identifica um documento de um ajuste (E240 na ST, E313 no DIFAL e no FCP).
type AjusteDoc struct {
	CodPart, Mod, Ser, Num, Chave, CodItem string
	DtDoc                                  time.Time
	Valor                                  decimal.Decimal
}

// AjusteUF é um ajuste da apuração (E220 ou E311). A UF, o imposto e o tipo do ajuste saem do próprio código.
type AjusteUF struct {
	Codigo, Descricao string
	Valor             decimal.Decimal
	Docs              []AjusteDoc
}

// DifalST liga a apuração da ST e do DIFAL.
type DifalST struct {
	UFs     []ParamsUF
	Ajustes []AjusteUF
}

// Impostos de um ajuste, pelo terceiro caractere do código.
const (
	AjusteST    = byte('1')
	AjusteDIFAL = byte('2')
	AjusteFCP   = byte('3')
)

// LerCodigoAjuste separa o código da Tabela 5.1.1: UF, imposto (1 ST, 2 DIFAL, 3 FCP) e tipo (0 e 1 outros débitos, 2 e 3
// outros créditos, 4 deduções, 5 débitos especiais). ok é falso fora desse formato; a existência na tabela da UF quem confere é o PVA.
func LerCodigoAjuste(cod string) (uf string, imposto, tipo byte, ok bool) {
	if len(cod) != 8 || !br.UFValida(cod[:2]) || cod[2] < AjusteST || cod[2] > AjusteFCP || cod[3] < '0' || cod[3] > '5' || !br.DigitosExatos(cod[4:], 4) {
		return "", 0, 0, false
	}
	return cod[:2], cod[2], cod[3], true
}

// Saldo é a conta de uma apuração (ST, DIFAL ou FCP), com os nomes do guia. Devolucoes e Ressarcimentos só existem na ST; em
// OutrosCreditos entram, na ST, também os documentos de entrada que o guia manda somar ali.
type Saldo struct {
	Anterior, Devolucoes, Ressarcimentos, OutrosCreditos, Creditos       decimal.Decimal
	Debitos, OutrosDebitos, Deducoes, DebitosEspeciais                   decimal.Decimal
	DevedorAntesDeducoes, Recolher, CredorTransportar, TotalRecolhimento decimal.Decimal
}

func positivo(d decimal.Decimal) decimal.Decimal {
	if d.IsPositive() {
		return d
	}
	return decimal.Zero
}

// fechar aplica as fórmulas do E210 (campos 11, 13 e 14) e do E310 (08, 10, 11 e 18, 20, 21), que são as mesmas.
func (s *Saldo) fechar() {
	creditos := decimal.Sum(s.Anterior, s.Devolucoes, s.Ressarcimentos, s.OutrosCreditos, s.Creditos)
	x := s.Debitos.Add(s.OutrosDebitos).Sub(creditos)
	s.DevedorAntesDeducoes = positivo(x)
	s.Recolher = positivo(s.DevedorAntesDeducoes.Sub(s.Deducoes))
	s.CredorTransportar = positivo(s.Deducoes.Sub(x))
	s.TotalRecolhimento = s.Recolher.Add(s.DebitosEspeciais)
}

// movimento: houve operação no período (o saldo anterior sozinho não é operação).
func (s Saldo) movimento() bool {
	return !decimal.Sum(s.Devolucoes, s.Ressarcimentos, s.OutrosCreditos, s.Creditos, s.Debitos, s.OutrosDebitos, s.Deducoes, s.DebitosEspeciais).IsZero()
}

func (s *Saldo) ajustar(tipo byte, v decimal.Decimal) {
	switch tipo {
	case '0', '1':
		s.OutrosDebitos = s.OutrosDebitos.Add(v)
	case '2', '3':
		s.OutrosCreditos = s.OutrosCreditos.Add(v)
	case '4':
		s.Deducoes = s.Deducoes.Add(v)
	case '5':
		s.DebitosEspeciais = s.DebitosEspeciais.Add(v)
	}
}

// ApuracaoUF é o resultado de uma UF. TemST abre o E200; TemDIFAL, o E300 (nunca para a UF do próprio estabelecimento: a
// apresentação para a UF de origem deixou de ser obrigatória em 2019).
type ApuracaoUF struct {
	UF, IEST        string
	TemST, TemDIFAL bool
	ST, DIFAL, FCP  Saldo
	Guias           ParamsUF
}

// Devoluções de compra de combustível (5.660 a 5.662 e 6.660 a 6.662, Ajuste SINIEF 07/01): a tabela de CFOPDevolucao, do
// relatório por CFOP, não as tem; aqui uma devolução com ST precisa bloquear também nelas.
var devolucaoDeCombustivel = map[string]bool{"5660": true, "5661": true, "5662": true, "6660": true, "6661": true, "6662": true}

func devolucaoDeCompra(cfop string) bool { return CFOPDevolucao(cfop) || devolucaoDeCombustivel[cfop] }

// Retornos que não são devolução de compra (exportação não efetivada, 503; bem de terceiro, 555; consignação, 918 e 919): com ST
// destacada entram como débito no E210 (o guia soma toda saída 5 e 6), o que a UF pode não querer.
var retornoSemDevolucao = map[string]bool{"5503": true, "6503": true, "5555": true, "6555": true, "5918": true, "6918": true, "5919": true, "6919": true}

// Entradas que o guia soma nos campos 04 (devoluções) e 05 (ressarcimentos) do E210.
func cfopDevolucaoST(cfop string) bool {
	if len(cfop) != 4 || (cfop[0] != '1' && cfop[0] != '2') {
		return false
	}
	switch cfop[1:] {
	case "410", "411", "414", "415", "660", "661", "662":
		return true
	}
	return false
}

func cfopRessarcimentoST(cfop string) bool { return cfop == "1603" || cfop == "2603" }

// semCreditoDeST é a regra «IMPORTANTE» do C100: na entrada, base, alíquota e valor de imposto só vão quando o declarante tem
// direito ao crédito. O ICMS-ST retido pelo fornecedor numa compra não dá esse direito (o substituído não se credita): os campos
// de ST saem do C100, do C170 e do C190, e o valor é somado ao VL_ITEM (C170) e ao VL_MERC (C100), porque compõe o custo (Guia
// 3.2.3, C100, pergunta 3); o VL_OPR do C190 segue o mesmo. Ficam as notas de emissão própria (devolução de venda com a ST que
// a loja reteve) e as entradas que o guia manda apurar (devolução e ressarcimento de ST). Quem tiver direito ao crédito numa
// compra lança o ajuste do E220.
//
// O FCP-ST da NF-e recebida segue o ICMS-ST (Guia 3.2.3, C190 campos 05 e 09: VL_OPR e VL_ICMS_ST incluem o FCP_ST): sem crédito,
// entra no valor do item como o ICMS-ST; na devolução e no ressarcimento, soma ao VL_ICMS_ST. O motor de impostos não calcula
// FCP-ST nas saídas.
func semCreditoDeST(docs []Documento) []Documento {
	out := slices.Clone(docs)
	for i := range out {
		d := &out[i]
		if d.Oper != "0" || d.Emit == "0" || d.semMovimento() {
			continue
		}
		d.Itens = slices.Clone(d.Itens)
		mudou := false
		var bc, st, merc decimal.Decimal
		for j := range d.Itens {
			it := &d.Itens[j]
			apurada := cfopDevolucaoST(it.CFOP) || cfopRessarcimentoST(it.CFOP)
			switch {
			case apurada && !it.VlFCPST.IsZero():
				it.VlST, mudou = it.VlST.Add(it.VlFCPST), true
			case !apurada && (!it.VlST.IsZero() || !it.BCST.IsZero() || !it.VlFCPST.IsZero()):
				it.STSemCredito = it.VlST.Add(it.VlFCPST)
				it.VlItem, merc = it.VlItem.Add(it.STSemCredito), merc.Add(it.STSemCredito)
				it.VlST, it.BCST, it.AliqST = decimal.Zero, decimal.Zero, decimal.Zero
				mudou = true
			}
			it.VlFCPST = decimal.Zero // já somado: aplicar a regra de novo não soma duas vezes
			bc, st = bc.Add(it.BCST), st.Add(it.VlST)
		}
		if mudou || (len(d.Itens) == 0 && (!d.ST.IsZero() || !d.BCST.IsZero())) {
			d.BCST, d.ST = bc, st
		}
		d.VlMerc = d.VlMerc.Add(merc)
	}
	return out
}

// ufsDosParticipantes é a UF de cada participante do 0150, pelos dois primeiros dígitos do município (é o que o PVA lê).
func ufsDosParticipantes(partes []Participante) map[string]string {
	m := make(map[string]string, len(partes))
	for _, p := range partes {
		if len(p.CodMun) >= 2 {
			m[p.Cod] = br.UFDeCodigo(p.CodMun[:2])
		}
	}
	return m
}

// ufDoDocumento: a do participante; sem participante (NFC-e), a do estabelecimento.
func ufDoDocumento(d Documento, ufs map[string]string, estab string) string {
	if d.CodPart == "" {
		return estab
	}
	return ufs[d.CodPart]
}

// difalDoDocumento soma o DIFAL e o FCP do destino da nota (só a NF-e de emissão própria regular leva o C101).
func difalDoDocumento(d Documento) (fcp, dest decimal.Decimal) {
	if d.semMovimento() || d.Emit != "0" || d.Mod != "55" {
		return decimal.Zero, decimal.Zero
	}
	for _, it := range d.Itens {
		fcp, dest = fcp.Add(it.VlFCPUFDest), dest.Add(it.VlICMSUFDest)
	}
	return fcp, dest
}

// Apurar fecha a ST, o DIFAL e o FCP de cada UF. Sem a chave, devolve nil. Entram as UFs com ST nos documentos, com DIFAL nas
// notas, com inscrição de substituto (obrigadas mesmo sem movimento, registro 0015), com saldo credor a carregar ou com ajuste.
func Apurar(in Entrada) []ApuracaoUF {
	if in.DifalST == nil {
		return nil
	}
	m := map[string]*ApuracaoUF{}
	de := func(uf string) *ApuracaoUF {
		a := m[uf]
		if a == nil {
			a = &ApuracaoUF{UF: uf, Guias: ParamsUF{UF: uf}}
			m[uf] = a
		}
		return a
	}
	partes := ufsDosParticipantes(in.Participantes)
	for _, d := range semCreditoDeST(in.Docs) {
		if d.semMovimento() {
			continue
		}
		uf := ufDoDocumento(d, partes, in.Estab.UF)
		if uf == "" {
			continue // Validar bloqueia: participante sem município
		}
		for _, it := range d.Itens {
			if it.VlST.IsZero() {
				continue
			}
			a := de(uf)
			a.TemST = true
			switch {
			case d.Oper == "1":
				a.ST.Debitos = a.ST.Debitos.Add(it.VlST)
			case cfopDevolucaoST(it.CFOP):
				a.ST.Devolucoes = a.ST.Devolucoes.Add(it.VlST)
			case cfopRessarcimentoST(it.CFOP):
				a.ST.Ressarcimentos = a.ST.Ressarcimentos.Add(it.VlST)
			default:
				a.ST.OutrosCreditos = a.ST.OutrosCreditos.Add(it.VlST)
			}
		}
		fcp, dest := difalDoDocumento(d)
		if uf == in.Estab.UF || (fcp.IsZero() && dest.IsZero()) {
			continue
		}
		a := de(uf)
		a.TemDIFAL = true
		if d.Oper == "1" {
			a.DIFAL.Debitos, a.FCP.Debitos = a.DIFAL.Debitos.Add(dest), a.FCP.Debitos.Add(fcp)
		} else {
			a.DIFAL.Creditos, a.FCP.Creditos = a.DIFAL.Creditos.Add(dest), a.FCP.Creditos.Add(fcp)
		}
	}
	for _, p := range in.DifalST.UFs {
		outra := p.UF != in.Estab.UF
		temST := p.IEST != "" || p.SaldoST.IsPositive()
		temDIFAL := outra && (p.IEST != "" || p.SaldoDIFAL.IsPositive() || p.SaldoFCP.IsPositive())
		if !temST && !temDIFAL && m[p.UF] == nil {
			continue
		}
		a := de(p.UF)
		a.IEST, a.Guias = p.IEST, p
		a.TemST, a.TemDIFAL = a.TemST || temST, a.TemDIFAL || temDIFAL
		a.ST.Anterior, a.DIFAL.Anterior, a.FCP.Anterior = p.SaldoST, p.SaldoDIFAL, p.SaldoFCP
	}
	for _, x := range in.DifalST.Ajustes {
		uf, imposto, tipo, ok := LerCodigoAjuste(x.Codigo)
		if !ok || (imposto != AjusteST && uf == in.Estab.UF) {
			continue // quem monta a entrada recusa antes
		}
		a := de(uf)
		switch imposto {
		case AjusteST:
			a.TemST = true
			a.ST.ajustar(tipo, x.Valor)
		case AjusteDIFAL:
			a.TemDIFAL = true
			a.DIFAL.ajustar(tipo, x.Valor)
		default:
			a.TemDIFAL = true
			a.FCP.ajustar(tipo, x.Valor)
		}
	}
	out := make([]ApuracaoUF, 0, len(m))
	for _, uf := range slices.Sorted(maps.Keys(m)) {
		a := m[uf]
		// o saldo anterior pode ter vindo de uma UF que só agora teve movimento
		a.ST.fechar()
		a.DIFAL.fechar()
		a.FCP.fechar()
		if a.TemST || a.TemDIFAL {
			out = append(out, *a)
		}
	}
	return out
}

// PendenciasDasGuias: com valor a recolher, o código da receita e o vencimento são obrigatórios no E250 e no E316 e não saem das notas.
func PendenciasDasGuias(ufs []ApuracaoUF) []PendenciaSPED {
	var out []PendenciaSPED
	falta := func(codigo, uf, nome string, s Saldo, g Guia) {
		if !s.TotalRecolhimento.IsPositive() || g.completa() {
			return
		}
		out = append(out, PendenciaSPED{Gravidade: Bloqueante, Codigo: codigo, Referencia: uf,
			Texto: fmt.Sprintf("Há %s a recolher para %s (R$ %s): informe o código da receita (COD_REC) e o vencimento da guia.", nome, uf, Val(s.TotalRecolhimento))})
	}
	for _, a := range ufs {
		if a.TemST {
			falta("e250", a.UF, "ICMS-ST", a.ST, a.Guias.ST)
		}
		if a.TemDIFAL {
			falta("e316_difal", a.UF, "DIFAL", a.DIFAL, a.Guias.DIFAL)
			falta("e316_fcp", a.UF, "FCP do destino", a.FCP, a.Guias.FCP)
		}
	}
	return out
}

// validarDifalST confere os documentos quando a chave está ligada.
func validarDifalST(in Entrada) []PendenciaSPED {
	var out []PendenciaSPED
	partes := ufsDosParticipantes(in.Participantes)
	var semCredito decimal.Decimal
	for _, d := range semCreditoDeST(in.Docs) {
		if d.semMovimento() {
			continue
		}
		ref := fmt.Sprintf("%s/%s", d.Num, d.Ser)
		uf := ufDoDocumento(d, partes, in.Estab.UF)
		var st decimal.Decimal
		devolucaoInterestadual := false
		for _, it := range d.Itens {
			st = st.Add(it.VlST)
			semCredito = semCredito.Add(it.STSemCredito)
			if d.Oper == "1" && it.VlST.IsPositive() && devolucaoDeCompra(it.CFOP) {
				out = append(out, PendenciaSPED{Gravidade: Bloqueante, Codigo: "doc_st_devolucao", Referencia: fmt.Sprintf("%s item %d %s", ref, it.Num, it.CodItem),
					Texto: fmt.Sprintf("Devolução com ICMS-ST destacado (CFOP %s): o estorno da ST na devolução depende da UF e esta versão não o escritura.", it.CFOP)})
			}
			if d.Oper == "1" && it.VlST.IsPositive() && retornoSemDevolucao[it.CFOP] {
				out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "st_retorno", Referencia: fmt.Sprintf("%s item %d %s", ref, it.Num, it.CodItem),
					Texto: fmt.Sprintf("Retorno com ICMS-ST destacado (CFOP %s): entra como débito no E210 (VL_RETENCAO_ST). Confira se a UF exige o estorno e, se couber, lance o ajuste do E220.", it.CFOP)})
			}
			if d.Oper == "0" && d.Emit == "0" && strings.HasPrefix(it.CFOP, "2") && CFOPDevolucao(it.CFOP) {
				devolucaoInterestadual = true
			}
		}
		fcp, dest := difalDoDocumento(d)
		temDIFAL := !fcp.IsZero() || !dest.IsZero()
		if temDIFAL && uf == in.Estab.UF {
			out = append(out, PendenciaSPED{Gravidade: Bloqueante, Codigo: "doc_difal_uf", Referencia: ref,
				Texto: "Nota com DIFAL sem participante de outra UF: confira o município do destinatário."})
		}
		if (temDIFAL || st.IsPositive()) && d.UFNota != "" && uf != "" && d.UFNota != uf {
			out = append(out, PendenciaSPED{Gravidade: Bloqueante, Codigo: "doc_uf_participante", Referencia: ref,
				Texto: fmt.Sprintf("A nota é para %s, mas o mesmo participante está no 0150 com município de %s (notas do mês com endereços diferentes): o imposto iria para a UF errada.", d.UFNota, uf)})
		}
		if d.Oper == "0" && temDIFAL {
			texto := fmt.Sprintf("Nota de entrada com DIFAL do destino (R$ %s): entra como crédito no E310 (C101). Confira se a UF de destino admite o crédito.", Val(dest))
			if fcp.IsPositive() {
				texto = fmt.Sprintf("Nota de entrada com DIFAL (R$ %s) e FCP (R$ %s) do destino: os dois entram como crédito no E310 (C101). O Guia só admite anular o FCP se a UF de destino permitir: se não permitir, estorne com um ajuste do E311 (código %s31…).", Val(dest), Val(fcp), uf)
			}
			out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "difal_devolucao", Referencia: ref, Texto: texto})
		} else if devolucaoInterestadual {
			out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "difal_devolucao", Referencia: ref,
				Texto: "Devolução de venda interestadual sem DIFAL na nota: o crédito do DIFAL e do FCP do destino não é lançado. Se couber, informe o ajuste do E311."})
		}
	}
	var fcpST decimal.Decimal
	for _, d := range in.Docs {
		if d.Oper == "0" && !d.semMovimento() {
			for _, it := range d.Itens {
				fcpST = fcpST.Add(it.VlFCPST)
			}
		}
	}
	if fcpST.IsPositive() {
		out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "fcp_st",
			Texto: fmt.Sprintf("Há FCP-ST nas notas de entrada (R$ %s): na compra ele fica só no valor da operação (C190), sem crédito; na devolução de venda com CFOP 1411 ou 2411 entra no E210 junto da ST. O sistema não calcula FCP-ST nas saídas nem gera o C191: se a loja for substituta desses produtos, o contador lança o ajuste do E220 e recolhe (E250, código 006), e confere se a UF exige o C191.", Val(fcpST))})
	}
	if semCredito.IsPositive() {
		out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "st_sem_credito",
			Texto: fmt.Sprintf("O ICMS-ST das entradas sem CFOP de devolução ou ressarcimento de ST (R$ %s: compras e devoluções de venda com CFOP como 1202 ou 2202) não foi escriturado como crédito (Guia Prático, C100: imposto na entrada só com direito a crédito). Se a UF der o direito, lance o ajuste do E220; a devolução de venda com CFOP 1411 ou 2411 vai ao E210.", Val(semCredito))})
	}
	return out
}

// escreverAjustes escreve os E220/E240 (ST) ou E311/E313 (DIFAL e FCP) de uma UF.
func escreverAjustes(a *Arquivo, ajustes []AjusteUF, uf string, impostos []byte, leiaute string) {
	lista := slices.Clone(ajustes)
	slices.SortStableFunc(lista, func(x, y AjusteUF) int { return strings.Compare(x.Codigo, y.Codigo) })
	for _, x := range lista {
		u, imposto, _, ok := LerCodigoAjuste(x.Codigo)
		if !ok || u != uf || !slices.Contains(impostos, imposto) {
			continue
		}
		if imposto == AjusteST {
			campos := []string{"E220", x.Codigo, x.Descricao, Val(x.Valor)}
			if leiaute >= "021" {
				campos = append(campos, "0") // IND_BENEFICIO: o ajuste não entra na repercussão de benefício (LC 214/2025)
			}
			a.Reg(campos...)
			for _, d := range x.Docs {
				a.Reg("E240", d.CodPart, d.Mod, d.Ser, "", d.Num, Data(d.DtDoc), d.CodItem, Val(d.Valor), d.Chave)
			}
			continue
		}
		a.Reg("E311", x.Codigo, x.Descricao, Val(x.Valor))
		for _, d := range x.Docs {
			a.Reg("E313", d.CodPart, d.Mod, d.Ser, "", d.Num, d.Chave, Data(d.DtDoc), d.CodItem, Val(d.Valor))
		}
	}
}

// Códigos da Tabela 5.4 usados no E250 e no E316 (o do FCP é o mesmo CodORFECEP).
const (
	codORICMS      = "000"
	codORSTInterna = "002"
	codORSTOutraUF = "999"
)

// escreverDifalST escreve os blocos E200 e E300 depois da apuração própria (E100 a E116).
func escreverDifalST(a *Arquivo, in Entrada, ufs []ApuracaoUF) {
	if in.DifalST == nil {
		return
	}
	leiaute, _ := VersaoLeiaute(in.Ini)
	mes := in.Fim.Format("012006")
	guia := func(reg, codOR string, valor decimal.Decimal, g Guia) {
		if valor.IsPositive() {
			a.Reg(reg, codOR, Val(valor), Data(g.Vencimento), g.CodReceita, "", "", "", "", mes)
		}
	}
	ind := func(tem bool) string {
		if tem {
			return "1"
		}
		return "0"
	}
	zero := Val(decimal.Zero)
	for _, u := range ufs {
		if !u.TemST {
			continue
		}
		s := u.ST
		a.Reg("E200", u.UF, Data(in.Ini), Data(in.Fim))
		a.Reg("E210", ind(s.movimento()), Val(s.Anterior), Val(s.Devolucoes), Val(s.Ressarcimentos), Val(s.OutrosCreditos), zero, Val(s.Debitos),
			Val(s.OutrosDebitos), zero, Val(s.DevedorAntesDeducoes), Val(s.Deducoes), Val(s.Recolher), Val(s.CredorTransportar), Val(s.DebitosEspeciais))
		escreverAjustes(a, in.DifalST.Ajustes, u.UF, []byte{AjusteST}, leiaute)
		codOR := codORSTOutraUF
		if u.UF == in.Estab.UF {
			codOR = codORSTInterna
		}
		guia("E250", codOR, s.TotalRecolhimento, u.Guias.ST)
	}
	for _, u := range ufs {
		if !u.TemDIFAL {
			continue
		}
		d, f := u.DIFAL, u.FCP
		a.Reg("E300", u.UF, Data(in.Ini), Data(in.Fim))
		a.Reg("E310", ind(d.movimento() || f.movimento()),
			Val(d.Anterior), Val(d.Debitos), Val(d.OutrosDebitos), Val(d.Creditos), Val(d.OutrosCreditos), Val(d.DevedorAntesDeducoes), Val(d.Deducoes), Val(d.Recolher), Val(d.CredorTransportar), Val(d.DebitosEspeciais),
			Val(f.Anterior), Val(f.Debitos), Val(f.OutrosDebitos), Val(f.Creditos), Val(f.OutrosCreditos), Val(f.DevedorAntesDeducoes), Val(f.Deducoes), Val(f.Recolher), Val(f.CredorTransportar), Val(f.DebitosEspeciais))
		escreverAjustes(a, in.DifalST.Ajustes, u.UF, []byte{AjusteDIFAL, AjusteFCP}, leiaute)
		guia("E316", codORICMS, d.TotalRecolhimento, u.Guias.DIFAL)
		guia("E316", CodORFECEP, f.TotalRecolhimento, u.Guias.FCP)
	}
}
