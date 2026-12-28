package sped

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/token"
)

// Estabelecimento é a inscrição estadual que escritura (o SPED é um arquivo por IE, não por empresa).
type Estabelecimento struct {
	Nome, Fantasia, CNPJ, UF, IE, CodMun, IM, Suframa string
	CEP, End, Num, Compl, Bairro, Fone, Email         string
	CRT                                               int
}

// Contador é o registro 0100 (quem assina a escrituração).
type Contador struct {
	Nome, CPF, CRC, CNPJ, CEP, End, Num, Compl, Bairro, Fone, Email, CodMun string
}

// Participante é o registro 0150 (cliente, fornecedor, transportador).
type Participante struct {
	Cod, Nome, CNPJ, CPF, IE, CodMun, Suframa, End, Num, Compl, Bairro string
}

// Produto é o registro 0200.
type Produto struct {
	Cod, Descr, Barras, Unid, NCM, CEST, Tipo string
	// NCMDispensavel: item que só está no K200 e não é importado nem sujeito à ST. O Guia não exige o NCM dele (0200, campo 08),
	// então a falta vira aviso.
	NCMDispensavel bool `json:"-"`
	// Excluido: só está no estoque e o cadastro foi excluído depois da data. Não se edita mais, então a falta de NCM só avisa.
	Excluido bool `json:"-"`
}

// Linha de item de um documento (C170; também alimenta o C190).
type ItemDoc struct {
	Num                            int
	CodItem, Descr                 string
	Unid                           string
	Qtd, VlItem, VlDesc            decimal.Decimal
	CST, CFOP                      string
	BC, Aliq, Vl                   decimal.Decimal
	BCST, AliqST, VlST             decimal.Decimal
	RedBC                          decimal.Decimal
	VlFCP, VlFCPUFDest             decimal.Decimal // vFCP e vFCPUFDest da nota (não entram no C170/C190; alimentam o FECEP do E116 e o C101)
	VlICMSUFDest                   decimal.Decimal `json:"-"` // vICMSUFDest da nota (C101 e E300)
	VlFCPST                        decimal.Decimal `json:"-"` // vFCPST da NF-e recebida: o Guia o soma ao ICMS-ST (C190) e ao VL_OPR
	STSemCredito                   decimal.Decimal `json:"-"` // ICMS-ST e FCP-ST de compra sem crédito, já somados ao VlItem (semCreditoDeST)
	UsoConsumo                     bool            `json:"-"` // uso e consumo marcado na compra: sem crédito de ICMS e de PIS/Cofins
	Ativo                          bool            `json:"-"` // ativo imobilizado marcado na compra: sem crédito direto (CIAP, F120/F130)
	BCSemCredito, ICMSSemCredito   decimal.Decimal `json:"-"` // o que a linha de uso e consumo deixou de creditar (saem também do C100)
	CSTIPI                         string
	BCIPI, AliqIPI, VlIPI          decimal.Decimal
	CSTPIS                         string
	BCPIS, AliqPIS, VlPIS          decimal.Decimal
	CSTCofins                      string
	BCCofins, AliqCofins, VlCofins decimal.Decimal
}

// Documento é o C100: NF-e (55) ou NFC-e (65), entrada ou saída.
type Documento struct {
	Oper                                       string // 0 entrada, 1 saída
	Emit                                       string // 0 emissão própria, 1 terceiros
	CodPart                                    string
	Mod                                        string
	Sit                                        string // 00 regular, 02 cancelada, 04 denegada
	Ser                                        string
	Num                                        string
	Chave                                      string
	DtDoc                                      time.Time
	DtES                                       time.Time
	VlDoc, VlDesc, VlMerc, VlFrt, VlSeg, VlOut decimal.Decimal
	IndFrt                                     string
	BCICMS, ICMS, BCST, ST, IPI, PIS, Cofins   decimal.Decimal
	Itens                                      []ItemDoc
	UFNota                                     string `json:"-"` // UF do destinatário na nota emitida (confere a do 0150)
}

func (d Documento) semMovimento() bool { return d.Sit != "00" }

// ItemInventario é o H010.
type ItemInventario struct {
	Cod, Unid           string
	Qtd, VlUnit, VlItem decimal.Decimal
}

type Inventario struct {
	Data   time.Time
	Motivo string // 01 a 06
	Itens  []ItemInventario
}

// ParamsICMS são os dados da apuração que não saem das notas.
type ParamsICMS struct {
	SaldoCredorAnterior decimal.Decimal
	CodReceita          string    // COD_REC do E116 (código da receita estadual do ICMS a recolher)
	Vencimento          time.Time // DT_VCTO do E116
	// FECEP (Bahia): soma do vFCP das saídas próprias autorizadas. Vai como débito especial (E110 campo 15 + E111 BA050005) e como
	// E116 COD_OR 006, recolhido em separado (DAE 2036). Fonte: Portaria SEFAZ-BA 160/2019, art. 1º, III, «b» e «c», e IV
	// (https://www.legisweb.com.br/legislacao/?id=383828). O vICMS da nota não inclui o vFCP, então o FECEP não está nos débitos do
	// E110 e não cabe a forma «a» (estorno de débito, BA030012), que só serve quando o adicional entra na alíquota do ICMS.
	FECEP           decimal.Decimal
	CodReceitaFECEP string    // COD_REC do E116 006; vazio = CodFECEPReceita
	VencimentoFECEP time.Time // DT_VCTO do E116 006; zero = Vencimento
}

// Constantes do FECEP na EFD da Bahia.
const (
	CodORFECEP       = "006"      // Tabela 5.4 do Ato COTEPE: ICMS resultante da alíquota adicional dos itens do FECEP
	CodAjusteFECEPBA = "BA050005" // Tabela 5.1.1 da BA: DÉBITO ESPECIAL - Lançamento relativo ao FECEP
	CodFECEPReceita  = "2036"     // DAE do FECEP nas operações próprias (Portaria SEFAZ-BA 133/2002, art. 1º, IV, redação da 160/2019)
	DescAjusteFECEP  = "Lancamento relativo ao FECEP (Portaria SEFAZ 160/2019)"
)

type Entrada struct {
	Ini, Fim      time.Time
	Estab         Estabelecimento
	Contador      Contador
	Participantes []Participante
	Produtos      []Produto
	Docs          []Documento
	Inventario    *Inventario
	ICMS          ParamsICMS
	ItensDeSaida  bool // C170 também nas saídas próprias (algumas UFs pedem)
	Retificadora  bool
	// COD_CTA do plano do contador (de-para, CT-06) para o C170 das saídas e das entradas. Vazio = o campo sai em branco e não há 0500.
	ContaSaida, ContaEntrada string
	// DifalST liga o C101 e os blocos E200 (ST) e E300 (DIFAL e FCP do destino). nil = desligado: o arquivo sai como sempre.
	DifalST *DifalST
	// Estoque liga o bloco K (K200). nil = desligado: o bloco K só abre e fecha.
	Estoque *EstoqueEscriturado
}

// Apuracao são os totais do E110, devolvidos para o resumo da geração e para o saldo credor do mês seguinte.
type Apuracao struct {
	Debitos, Creditos, SaldoCredorAnterior, SaldoApurado, ICMSRecolher, SaldoCredorTransportar, FECEP decimal.Decimal
}

type Resultado struct {
	Linhas   [][]string
	Conteudo []byte
	SHA256   string
	Contagem map[string]int `json:"-"`
	Apuracao Apuracao
	UFs      []ApuracaoUF // ST e DIFAL por UF, só com a chave ligada
}

type chaveC190 struct{ cst, cfop, aliq string }

type totalC190 struct {
	opr, bc, icms, bcst, st, red, ipi decimal.Decimal
}

// Gerar monta o arquivo dos blocos 0, C, D, E, G, H, K, 1 e 9. D e G só abrem e encerram (o sistema não guarda CT-e nem o
// cadastro do ativo imobilizado; Validar e a coleta avisam); o K só leva o estoque escriturado (K200) e só com in.Estoque.
// A validação dos dados (Validar) é de quem chama; aqui só se monta.
func Gerar(in Entrada) Resultado {
	a := Novo()
	cod, _ := VersaoLeiaute(in.Ini)
	fin := "0"
	if in.Retificadora {
		fin = "1"
	}
	e := in.Estab
	a.Reg("0000", cod, fin, Data(in.Ini), Data(in.Fim), e.Nome, e.CNPJ, "", e.UF, e.IE, e.CodMun, e.IM, e.Suframa, "A", "1")
	a.Reg("0001", "0")
	a.Reg("0005", e.Fantasia, e.CEP, e.End, e.Num, e.Compl, e.Bairro, e.Fone, "", e.Email)
	ufs := Apurar(in)
	for _, u := range ufs {
		if u.IEST != "" {
			a.Reg("0015", u.UF, u.IEST)
		}
	}
	docs := in.Docs
	if in.DifalST != nil {
		docs = semCreditoDeST(in.Docs)
	}
	escreverContador(a, in.Contador)
	escreverParticipantes(a, in.Participantes)
	var unids []string
	for _, p := range in.Produtos {
		unids = append(unids, p.Unid)
	}
	for _, d := range docs {
		for _, it := range d.Itens {
			unids = append(unids, it.Unid)
		}
	}
	if in.Inventario != nil {
		for _, it := range in.Inventario.Itens {
			unids = append(unids, it.Unid)
		}
	}
	escreverUnidades(a, unids...)
	escreverProdutos(a, in.Produtos, true)

	// ---- Bloco C ----
	if len(docs) == 0 {
		a.Reg("C001", "1")
	} else {
		a.Reg("C001", "0")
	}
	var deb, cred decimal.Decimal
	contasUsadas := map[string]bool{} // COD_CTA que algum C170 de fato cita
	for _, d := range docs {
		if d.semMovimento() {
			a.Reg("C100", d.Oper, d.Emit, "", d.Mod, d.Sit, d.Ser, d.Num, d.Chave, "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "")
			continue
		}
		dtes := d.DtES
		if dtes.IsZero() {
			dtes = d.DtDoc
		}
		a.Reg("C100", d.Oper, d.Emit, d.CodPart, d.Mod, d.Sit, d.Ser, d.Num, d.Chave, Data(d.DtDoc), Data(dtes), Val(d.VlDoc), "", Val(d.VlDesc), "0,00", Val(d.VlMerc),
			d.IndFrt, Val(d.VlFrt), Val(d.VlSeg), Val(d.VlOut), Val(d.BCICMS), Val(d.ICMS), Val(d.BCST), Val(d.ST), Val(d.IPI), Val(d.PIS), Val(d.Cofins), "0,00", "0,00")
		if in.DifalST != nil {
			if fcp, dest := difalDoDocumento(d); fcp.IsPositive() || dest.IsPositive() {
				// Na saída, o DIFAL do destino vai em VL_ICMS_UF_DEST. Na entrada própria (devolução) o guia inverte: o vendedor passa a ser
				// o destino, e o valor da UF do cliente vai em VL_ICMS_UF_REM, que o campo 06 do E310 soma. A parte da origem é zero desde 2019.
				destino, remetente := dest, decimal.Zero
				if d.Oper == "0" {
					destino, remetente = remetente, destino
				}
				a.Reg("C101", Val(fcp), Val(destino), Val(remetente))
			}
		}
		if d.Oper == "0" || in.ItensDeSaida {
			for i, it := range d.Itens {
				n := it.Num
				if n == 0 {
					n = i + 1
				}
				if c := contaC170(in, d); c != "" {
					contasUsadas[c] = true
				}
				a.Reg("C170", fmt.Sprint(n), it.CodItem, it.Descr, Qtd(it.Qtd), it.Unid, Val(it.VlItem), Val(it.VlDesc), "0", it.CST, it.CFOP, "",
					Val(it.BC), Aliq(it.Aliq), Val(it.Vl), Val(it.BCST), Aliq(it.AliqST), Val(it.VlST), "0", it.CSTIPI, enq(it.CSTIPI), Val(it.BCIPI), Aliq(it.AliqIPI), Val(it.VlIPI),
					it.CSTPIS, Val(it.BCPIS), Aliq(it.AliqPIS), "", "", Val(it.VlPIS), it.CSTCofins, Val(it.BCCofins), Aliq(it.AliqCofins), "", "", Val(it.VlCofins), contaC170(in, d), "0,00")
			}
		}
		grupos := map[chaveC190]*totalC190{}
		var ordem []chaveC190
		for _, it := range d.Itens {
			k := chaveC190{it.CST, it.CFOP, Aliq(it.Aliq)}
			g := grupos[k]
			if g == nil {
				g = &totalC190{}
				grupos[k] = g
				ordem = append(ordem, k)
			}
			g.opr = g.opr.Add(it.VlItem).Sub(it.VlDesc).Add(it.VlIPI).Add(it.VlST)
			g.bc, g.icms = g.bc.Add(it.BC), g.icms.Add(it.Vl)
			g.bcst, g.st = g.bcst.Add(it.BCST), g.st.Add(it.VlST)
			g.red, g.ipi = g.red.Add(it.RedBC), g.ipi.Add(it.VlIPI)
		}
		slices.SortFunc(ordem, func(x, y chaveC190) int {
			return strings.Compare(x.cst+"|"+x.cfop+"|"+x.aliq, y.cst+"|"+y.cfop+"|"+y.aliq)
		})
		for _, k := range ordem {
			g := grupos[k]
			a.Reg("C190", k.cst, k.cfop, k.aliq, Val(g.opr), Val(g.bc), Val(g.icms), Val(g.bcst), Val(g.st), Val(g.red), Val(g.ipi), "")
			if d.Oper == "1" {
				deb = deb.Add(g.icms)
			} else {
				cred = cred.Add(g.icms)
			}
		}
	}

	// 0500 (Guia Prático EFD ICMS/IPI 3.1.8: 7 campos, sem COD_CTA_REF/CNPJ_EST): só as contas que algum C170 cita.
	// Fica no bloco 0 mesmo emitido depois do bloco C, porque o arquivo agrupa os registros por bloco.
	for i, x := range []struct{ cod, nome string }{{in.ContaSaida, "Receita de vendas"}, {in.ContaEntrada, "Compras de mercadorias para revenda"}} {
		if x.cod == "" || !contasUsadas[x.cod] || (i == 1 && x.cod == in.ContaSaida) {
			continue
		}
		a.Reg("0500", Data(in.Ini), "04", "A", "1", x.cod, x.nome)
	}

	// ---- Bloco D (transportes) ----
	a.Reg("D001", "1")

	// ---- Bloco E: apuração do ICMS ----
	ap := Apuracao{Debitos: deb, Creditos: cred, SaldoCredorAnterior: in.ICMS.SaldoCredorAnterior}
	ap.SaldoApurado = deb.Sub(cred).Sub(ap.SaldoCredorAnterior)
	if ap.SaldoApurado.IsPositive() {
		ap.ICMSRecolher = ap.SaldoApurado
	} else {
		ap.SaldoCredorTransportar = ap.SaldoApurado.Neg()
	}
	a.Reg("E001", "0")
	a.Reg("E100", Data(in.Ini), Data(in.Fim))
	fecep := decimal.Zero
	if in.Estab.UF == "BA" && in.ICMS.FECEP.IsPositive() {
		fecep = in.ICMS.FECEP.Round(2)
	}
	ap.FECEP = fecep
	a.Reg("E110", Val(deb), "0,00", "0,00", "0,00", Val(cred), "0,00", "0,00", "0,00", Val(ap.SaldoCredorAnterior), Val(ap.SaldoApurado.Abs().Mul(boolDec(ap.SaldoApurado.IsPositive()))),
		"0,00", Val(ap.ICMSRecolher), Val(ap.SaldoCredorTransportar), Val(fecep))
	if fecep.IsPositive() {
		campos := []string{"E111", CodAjusteFECEPBA, DescAjusteFECEP, Val(fecep)}
		if cod, _ := VersaoLeiaute(in.Ini); cod >= "021" {
			campos = append(campos, "0") // IND_BENEFICIO (novo no leiaute 021)
		}
		a.Reg(campos...)
	}
	if ap.ICMSRecolher.IsPositive() {
		a.Reg("E116", "000", Val(ap.ICMSRecolher), Data(in.ICMS.Vencimento), in.ICMS.CodReceita, "", "", "", "", in.Fim.Format("012006"))
	}
	if fecep.IsPositive() {
		venc, rec := in.ICMS.VencimentoFECEP, in.ICMS.CodReceitaFECEP
		if venc.IsZero() {
			venc = in.ICMS.Vencimento
		}
		if rec == "" {
			rec = CodFECEPReceita
		}
		a.Reg("E116", CodORFECEP, Val(fecep), Data(venc), rec, "", "", "", "FECEP 2% (Lei 7.014/96, art. 16-A)", in.Fim.Format("012006"))
	}

	escreverDifalST(a, in, ufs)

	// ---- Bloco G (CIAP) ----
	a.Reg("G001", "1")

	// ---- Bloco H (inventário) ----
	if in.Inventario != nil && len(in.Inventario.Itens) > 0 {
		inv := in.Inventario
		var total decimal.Decimal
		for _, it := range inv.Itens {
			total = total.Add(it.VlItem)
		}
		a.Reg("H001", "0")
		a.Reg("H005", Data(inv.Data), Val(total), inv.Motivo)
		itens := slices.Clone(inv.Itens)
		slices.SortFunc(itens, func(x, y ItemInventario) int { return strings.Compare(x.Cod, y.Cod) })
		for _, it := range itens {
			a.Reg("H010", it.Cod, it.Unid, Qtd(it.Qtd), Preco(it.VlUnit), Val(it.VlItem), "0", "", "", "", Val(it.VlItem))
		}
	} else {
		a.Reg("H001", "1")
	}

	// ---- Bloco K (só o estoque escriturado) e bloco 1 ----
	escreverBlocoK(a, in)
	a.Reg("1001", "0")
	a.Reg("1010", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N", "N")

	linhas := a.Fechar()
	cont := map[string]int{}
	for _, l := range linhas {
		cont[l[0]]++
	}
	b := Bytes(linhas)
	return Resultado{Linhas: linhas, Conteudo: b, SHA256: token.HashHexDe(b), Contagem: cont, Apuracao: ap, UFs: ufs}
}

func boolDec(b bool) decimal.Decimal {
	if b {
		return decimal.NewFromInt(1)
	}
	return decimal.Zero
}

// enq: COD_ENQ do IPI só vai quando há CST de IPI (o enquadramento legal do comércio costuma ser 999 «sem enquadramento»).
func enq(cst string) string {
	if cst == "" {
		return ""
	}
	return "999"
}

// contaC170 é o COD_CTA do item: a conta de receita nas saídas, a de compras nas entradas.
func contaC170(in Entrada, d Documento) string {
	if d.Oper == "1" {
		return in.ContaSaida
	}
	return in.ContaEntrada
}

// DispensadaDeEFD diz se a loja não escritura a EFD ICMS/IPI: Simples Nacional (CRT 1) sem a chave «EFD obrigatória». O CRT 2
// (excesso de sublimite) apura o ICMS fora do DAS e escritura sempre.
func DispensadaDeEFD(crt int, obrigatoria bool) bool { return crt == 1 && !obrigatoria }
