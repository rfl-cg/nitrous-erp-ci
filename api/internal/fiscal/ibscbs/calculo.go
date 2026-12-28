package ibscbs

import (
	"fmt"
	"sort"
	"strings"

	"github.com/shopspring/decimal"
)

// Estado do item no resultado (os mesmos nomes da Receita).
type Estado string

const (
	Calculado             Estado = "CALCULADO"
	InconsistenciaEntrada Estado = "INCONSISTENCIA_ENTRADA"
	NaoImplementado       Estado = "NAO_IMPLEMENTADO"
	FalhaTecnica          Estado = "FALHA_TECNICA"
)

// Erro segue o catálogo REG-xxx / CAL-xxx da Receita (o que existe aqui é o subconjunto que o motor usa).
type Erro struct {
	Codigo, Titulo, Detalhe, Campo string
}

func (e Erro) Error() string { return e.Codigo + " " + e.Titulo + ": " + e.Detalhe }

// Contexto é o que vale para a operação inteira.
type Contexto struct {
	Data      string // fato gerador, AAAA-MM-DD
	UF        string // sigla da UF do destino (IBS UF)
	Municipio int    // código IBGE do município do fato gerador (IBS município); 0 = não informado
	Modelo    int    // 55 NF-e, 65 NFC-e, 91 NFS-e
}

// AliquotasNominais são alíquotas informadas em pontos percentuais (só a partir de 2027).
type AliquotasNominais struct{ CBS, IBSUF, IBSMun *decimal.Decimal }

// Item é a entrada do cálculo de um item.
type Item struct {
	Numero          int
	CST, CClassTrib string
	NCM, NBS        string
	Base            decimal.Decimal // base de cálculo do IBS/CBS (veja BaseUnificada)
	Quantidade      decimal.Decimal
	Aliquotas       *AliquotasNominais
	// Regular preenchido = tributação regular informada (CST 550 etc.); o motor ainda não calcula esse grupo.
	CSTReg, CClassTribReg string
}

type Reducao struct{ PRedAliq, PAliqEfet decimal.Decimal }
type Diferimento struct{ PDif, VDif decimal.Decimal }

// TributoItem é o resultado de um tributo (CBS, IBS UF ou IBS município) no item.
type TributoItem struct {
	Aliquota    decimal.Decimal // pontos percentuais, 4 casas (pIBSUF, pIBSMun, pCBS)
	Reducao     *Reducao        // gRed
	Diferimento *Diferimento    // gDif
	Calculado   decimal.Decimal // valor antes do diferimento
	Valor       decimal.Decimal // valor devido (vIBSUF, vIBSMun, vCBS)
	Memoria     string
}

// ResultadoItem é o item calculado. Grupo é nulo quando a situação tributária não gera o grupo de valores (isenção, imunidade...).
type ResultadoItem struct {
	Numero          int
	Estado          Estado
	Erros           []Erro
	CST, CClassTrib string
	Situacao        string // descrição do CST
	Tratamento      string // descrição do tratamento
	Fundamento      string // texto curto da fundamentação legal
	VBC             decimal.Decimal
	IBSUF, IBSMun   *TributoItem
	CBS             *TributoItem
	VIBS            decimal.Decimal // vIBSUF + vIBSMun publicados
}

// TemGrupo diz se há grupo gIBSCBS de valores (CST 000, 010, 011, 200, 220, 221, 222, 510, 515, 830).
func (r ResultadoItem) TemGrupo() bool { return r.CBS != nil }

// Resultado de uma operação: os itens e os totais.
type Resultado struct {
	Itens  []ResultadoItem
	Totais Totais
}

// Totais do documento (IBSCBSTot), somas dos valores publicados dos itens calculados.
type Totais struct {
	VBCIBSCBS           decimal.Decimal
	VDifIBSUF, VIBSUF   decimal.Decimal
	VDifIBSMun, VIBSMun decimal.Decimal
	VIBS                decimal.Decimal
	VDifCBS, VCBS       decimal.Decimal
}

// Calcular calcula todos os itens e totaliza. Itens com erro não entram nos totais (como na Receita).
func (r *Referencia) Calcular(ctx Contexto, itens []Item) Resultado {
	out := Resultado{Itens: make([]ResultadoItem, 0, len(itens))}
	for _, it := range itens {
		ri := r.CalcularItem(ctx, it)
		out.Itens = append(out.Itens, ri)
		if ri.Estado != Calculado || !ri.TemGrupo() {
			continue
		}
		t := &out.Totais
		t.VBCIBSCBS = t.VBCIBSCBS.Add(ri.VBC)
		t.VIBSUF = t.VIBSUF.Add(ri.IBSUF.Valor)
		t.VIBSMun = t.VIBSMun.Add(ri.IBSMun.Valor)
		t.VCBS = t.VCBS.Add(ri.CBS.Valor)
		t.VIBS = t.VIBS.Add(ri.VIBS)
		if d := ri.IBSUF.Diferimento; d != nil {
			t.VDifIBSUF = t.VDifIBSUF.Add(d.VDif)
		}
		if d := ri.IBSMun.Diferimento; d != nil {
			t.VDifIBSMun = t.VDifIBSMun.Add(d.VDif)
		}
		if d := ri.CBS.Diferimento; d != nil {
			t.VDifCBS = t.VDifCBS.Add(d.VDif)
		}
	}
	return out
}

func erro(cod, titulo, detalhe, campo string) *Erro {
	return &Erro{Codigo: cod, Titulo: titulo, Detalhe: detalhe, Campo: campo}
}

// classificacaoVigente acha o cClassTrib vigente na data (a classificação, a situação, o vínculo situação-tributo e o tributo vigentes). Desde 2027 o mesmo código aparece em duas linhas (CBS/IBS e Imposto Seletivo,
// 000001–000006, 200001–200008, 400001), então, como a Receita (buscarClassificacaoTributaria), só vale a linha cuja situação está ligada ao
// tributo CBS; entre elas vale a do CST pedido (sitID, 0 = qualquer). Sem a do CST devolve a primeira da CBS, para o REG-006 explicar.
func (r *Referencia) classificacaoVigente(codigo, data string, sitID int) *Classificacao {
	var primeira *Classificacao
	for _, c := range r.classPorCod[codigo] {
		if !c.Vale(data) || !r.situacaoLigada(c.SituacaoID, TributoCBS, data) {
			continue
		}
		if sitID == 0 || c.SituacaoID == sitID {
			return c
		}
		if primeira == nil {
			primeira = c
		}
	}
	return primeira
}

// situacaoLigada diz se a situação tributária está ligada ao tributo na data, como o JOIN da Receita (buscarClassificacaoTributaria): a situação,
// o vínculo (rtc_tributo_situacao) e o próprio tributo precisam estar vigentes.
func (r *Referencia) situacaoLigada(sitID, tributo int, data string) bool {
	if s := r.Situacoes[sitID]; s == nil || !s.Vale(data) {
		return false
	}
	if t, ok := r.tributoVig[tributo]; !ok || !t.Vale(data) {
		return false
	}
	for _, v := range r.tributoSit {
		if v.A == sitID && v.B == tributo && v.Vale(data) {
			return true
		}
	}
	return false
}

func (r *Referencia) situacaoVigente(cst, data string, tributo int) *Situacao {
	for _, v := range r.tributoSit {
		if !v.Vale(data) || v.B != tributo {
			continue
		}
		if s := r.Situacoes[v.A]; s != nil && s.CST == cst && s.Vale(data) {
			return s
		}
	}
	return nil
}

func (r *Referencia) tratamentoDe(classID int, data string) *Tratamento {
	for _, v := range r.tratClass {
		if v.A == classID && v.Vale(data) {
			if t := r.Tratamentos[v.B]; t != nil && t.Vale(data) {
				return t
			}
		}
	}
	return nil
}

func (r *Referencia) fundamentoDe(classID int, data string) *fundamento {
	for i := range r.fundamentos {
		if r.fundamentos[i].ClassID == classID && r.fundamentos[i].Vale(data) {
			return &r.fundamentos[i]
		}
	}
	return nil
}

func (r *Referencia) reducaoDe(classID, tributo int, data string) (decimal.Decimal, bool) {
	for _, x := range r.reducoes {
		if x.ClassID == classID && x.TributoID == tributo && x.Vale(data) {
			return x.Valor, true
		}
	}
	return decimal.Zero, false
}

// CodigoUF devolve o código IBGE da UF (0 se desconhecida).
func (r *Referencia) CodigoUF(sigla string) int { return r.ufCodigo[strings.ToUpper(sigla)] }

// TemGrupoValores diz se o CST vigente na data leva o grupo gIBSCBS de valores (ind_gIBSCBS): isenção e imunidade não levam.
func (r *Referencia) TemGrupoValores(cst, data string) bool {
	sit := r.situacaoVigente(cst, data, TributoCBS)
	return sit != nil && sit.GIBSCBS
}

// CalcularItem aplica as regras da Receita a um item (CalculoCbsIbsService/CalculoTributoService).
func (r *Referencia) CalcularItem(ctx Contexto, it Item) ResultadoItem {
	res := ResultadoItem{Numero: it.Numero, CST: it.CST, CClassTrib: it.CClassTrib, Estado: Calculado}
	falha := func(e *Erro, est Estado) ResultadoItem {
		res.Estado = est
		res.Erros = append(res.Erros, *e)
		return res
	}
	if ctx.Data == "" {
		return falha(erro("REG-021", "Data do fato gerador não informada", "Informe a data do fato gerador.", ""), InconsistenciaEntrada)
	}
	sit := r.situacaoVigente(it.CST, ctx.Data, TributoCBS)
	sitID := 0
	if sit != nil {
		sitID = sit.ID
	}
	cl := r.classificacaoVigente(it.CClassTrib, ctx.Data, sitID)
	if cl == nil {
		return falha(erro("REG-005", "Classificação tributária não encontrada", fmt.Sprintf("O cClassTrib %s não existe na base vigente em %s.", it.CClassTrib, ctx.Data), "cClassTrib"), InconsistenciaEntrada)
	}
	if sit == nil {
		return falha(erro("REG-004", "Situação tributária não encontrada", fmt.Sprintf("O CST %s não existe para a CBS em %s.", it.CST, ctx.Data), "cst"), InconsistenciaEntrada)
	}
	if cl.SituacaoID != sit.ID {
		return falha(erro("REG-006", "Classificação tributária não vinculada à situação tributária", fmt.Sprintf("O cClassTrib %s não pertence ao CST %s.", it.CClassTrib, it.CST), "cClassTrib"), InconsistenciaEntrada)
	}
	res.Situacao = sit.Descricao
	if e := r.validarDocumento(ctx, it, cl); e != nil {
		return falha(e, InconsistenciaEntrada)
	}
	tr := r.tratamentoDe(cl.ID, ctx.Data)
	if tr == nil {
		return falha(erro("REG-008", "Tratamento de classificação não encontrado", "Não há tratamento tributário vigente para o cClassTrib "+it.CClassTrib+".", "cClassTrib"), InconsistenciaEntrada)
	}
	res.Tratamento = tr.Descricao
	if f := r.fundamentoDe(cl.ID, ctx.Data); f != nil {
		res.Fundamento = f.Curto
	}
	// Grupos que o motor ainda não calcula: a emissão deve ser bloqueada, nunca omitida em silêncio.
	switch {
	case it.CSTReg != "" || it.CClassTribReg != "":
		return falha(erro("REG-NI-001", "Tributação regular não implementada", "O grupo gTribRegular (CST de suspensão com tributação regular) ainda não é calculado.", "tributacaoRegular"), NaoImplementado)
	case sit.GIBSCBSMono || tr.PossuiMonofasia || cl.GMono:
		return falha(erro("REG-NI-003", "Monofasia não implementada", "Tributação monofásica (CST 620, combustíveis) ainda não é calculada.", "cClassTrib"), NaoImplementado)
	case tr.PossuiAjuste || sit.GAjusteCompetencia:
		return falha(erro("REG-NI-002", "Ajustes não implementados", "CST de ajuste (811) ainda não é calculado (como na calculadora da Receita).", "cClassTrib"), NaoImplementado)
	case sit.GTransfCred || sit.GCredPresIBSZFM:
		return falha(erro("REG-NI-004", "Transferência de crédito e ajuste da ZFM não implementados", "CST 800 e 810 ainda não são calculados.", "cClassTrib"), NaoImplementado)
	case cl.GCredPresOper || cl.GEstornoCred:
		return falha(erro("REG-NI-005", "Crédito presumido e estorno não implementados", "Os grupos de crédito presumido e de estorno de crédito ainda não são calculados.", "cClassTrib"), NaoImplementado)
	}
	// Alíquotas nominais: proibidas antes de 2027 e obrigatórias depois (REG-036/037).
	if it.Aliquotas != nil && ctx.Data < "2027-01-01" {
		return falha(erro("REG-036", "Alíquotas nominais informadas indevidamente", "As alíquotas nominais não podem ser informadas para fato gerador anterior a 01/01/2027.", "aliquotasNominais"), InconsistenciaEntrada)
	}
	if ctx.Data >= "2027-01-01" && (it.Aliquotas == nil || it.Aliquotas.CBS == nil || it.Aliquotas.IBSUF == nil || it.Aliquotas.IBSMun == nil) && sit.GIBSCBS {
		return falha(erro("REG-037", "Alíquotas nominais não informadas", "Para fato gerador a partir de 01/01/2027 informe as alíquotas de CBS, IBS UF e IBS município.", "aliquotasNominais"), InconsistenciaEntrada)
	}
	if !sit.GIBSCBS {
		return res // isenção, imunidade etc.: sem grupo de valores
	}
	if it.Base.IsNegative() {
		return falha(erro("REG-025", "Base de cálculo inválida", "A base de cálculo do IBS/CBS não pode ser negativa.", "baseCalculo"), InconsistenciaEntrada)
	}
	var calc [3]*calcTrib
	for i, t := range []int{TributoCBS, TributoIBSUF, TributoIBSMun} {
		c, e := r.calcularTributo(t, ctx, it, cl, tr)
		if e != nil {
			est := FalhaTecnica
			if strings.HasPrefix(e.Codigo, "REG-NI") {
				est = NaoImplementado
			}
			return falha(e, est)
		}
		calc[i] = c
	}
	res.VBC = calc[0].base
	res.CBS, res.IBSUF, res.IBSMun = calc[0].publica(sit.GRed, sit.GDif, r, cl, tr, ctx, it), calc[1].publica(sit.GRed, sit.GDif, r, cl, tr, ctx, it), calc[2].publica(sit.GRed, sit.GDif, r, cl, tr, ctx, it)
	res.VIBS = res.IBSUF.Valor.Add(res.IBSMun.Valor)
	return res
}

// validarDocumento confere o vínculo do cClassTrib com o tipo de documento e a nomenclatura (NCM/NBS) com o anexo.
func (r *Referencia) validarDocumento(ctx Contexto, it Item, cl *Classificacao) *Erro {
	if ctx.Modelo != 0 {
		var tipo *TipoDFE
		for i := range r.TiposDFE {
			if r.TiposDFE[i].Modelo == ctx.Modelo && r.TiposDFE[i].Vale(ctx.Data) {
				tipo = &r.TiposDFE[i]
			}
		}
		if tipo == nil {
			return erro("REG-028", "Tipo de documento fiscal não encontrado", fmt.Sprintf("O modelo %d não existe ou está fora de vigência em %s.", ctx.Modelo, ctx.Data), "tpDoc")
		}
		achou := false
		for _, v := range r.tipoDFEClass {
			if v.A == cl.ID && v.B == tipo.ID && v.Vale(ctx.Data) {
				achou = true
				break
			}
		}
		if !achou {
			return erro("REG-029", "Classificação tributária não vinculada ao tipo de documento", fmt.Sprintf("O cClassTrib %s não pode ser usado em %s.", cl.Codigo, tipo.Sigla), "cClassTrib")
		}
	}
	return r.criticarNCM(it.NCM, cl, ctx.Data)
}

// criticarNCM porta NcmAplicavelService: cClassTrib com anexo vigente exige NCM completo que conste do anexo (prefixos),
// salvo exceção específica. Rejeita quando !A ou quando (E e !S).
func (r *Referencia) criticarNCM(ncm string, cl *Classificacao, data string) *Erro {
	var vinc []ncmApl
	for _, a := range r.ncmAplic {
		if a.ClassID == cl.ID && a.Vale(data) {
			vinc = append(vinc, a)
		}
	}
	if len(vinc) == 0 {
		return nil // sem anexo: aceita qualquer NCM
	}
	if len(ncm) != 8 {
		return erro("REG-015", "NCM completo não informado", "O cClassTrib "+cl.Codigo+" tem anexo e exige o NCM de 8 dígitos.", "ncm")
	}
	a, e, s := false, false, false
	for _, v := range vinc {
		if !strings.HasPrefix(ncm, v.NCM) {
			continue
		}
		a = true
		temExc := false
		for _, x := range r.excNCM {
			if x.NcmAplID == v.ID && x.Vale(data) {
				temExc = true
				if strings.HasPrefix(ncm, x.NCM) {
					e = true
				}
			}
		}
		if !temExc {
			s = true
		}
	}
	if !a || (e && !s) {
		return erro("REG-011", "NCM não vinculada", fmt.Sprintf("O NCM %s não está vinculado ao cClassTrib %s.", ncm, cl.Codigo), "ncm")
	}
	return nil
}

// ImpostoSeletivoAplicavel diz se o NCM (8 dígitos) está sujeito ao Imposto Seletivo na data. Espelha existeIncidenciaImpostoSeletivo da Receita:
// a incidência é a existência do registro de alíquota do IS, ad valorem OU ad rem, por NCM (prefixo), na vigência e sem exceção vigente; o NCM
// precisa existir em rtc_ncm. O IS só vale a partir de 2027 (ANO_LIMITE_SUPERIOR_ALIQUOTAS_NOMINAIS). O motor ainda não calcula o IS: quem emite
// (notas) bloqueia o item que cai aqui.
func (r *Referencia) ImpostoSeletivoAplicavel(ncm, data string) bool {
	if len(ncm) != 8 || data < "2027-01-01" || !r.ncmExiste[ncm] {
		return false
	}
	return incideIS(ncm, data, r.isProdutos, r.isExcecoes) || incideIS(ncm, data, r.isAdRem, r.isAdRemExc)
}

// ImpostoSeletivoNBS é o mesmo para o NBS (9 dígitos) de um serviço: só existe o ad valorem por NBS (existeNbsAdValorem da Receita). Na base
// 1.7.2 não há NBS com IS (a V0053 removeu o do concurso de prognóstico), então hoje devolve falso; a regra fica pronta para quando houver.
func (r *Referencia) ImpostoSeletivoNBS(nbs, data string) bool {
	if len(nbs) != 9 || data < "2027-01-01" || !r.nbsExiste[nbs] {
		return false
	}
	return incideIS(nbs, data, r.isServicos, r.isServicosExc)
}

// incideIS: alguma linha vigente cujo código é prefixo de cod, sem exceção vigente (a exceção vale se for prefixo de cod ou da própria linha).
func incideIS(cod, data string, linhas []isProduto, excecoes []isExcecao) bool {
	for _, p := range linhas {
		if !p.Vale(data) || !strings.HasPrefix(cod, p.NCM) {
			continue
		}
		excecao := false
		for _, e := range excecoes {
			if e.ProdutoID == p.ID && e.Vale(data) && (strings.HasPrefix(cod, e.NCM) || strings.HasPrefix(p.NCM, e.NCM)) {
				excecao = true
				break
			}
		}
		if !excecao {
			return true
		}
	}
	return false
}

// ClassificacaoPorCodigo devolve o cClassTrib vigente na data (nulo se não existir).
func (r *Referencia) ClassificacaoPorCodigo(codigo, data string) *Classificacao {
	return r.classificacaoVigente(codigo, data, 0)
}

// ClassificacaoNFSe é uma combinação válida de cIndOp e cClassTrib (com o CST) que a NFS-e pode usar para um NBS.
type ClassificacaoNFSe struct {
	CST, Classificacao, IndicadorOperacao, TipoOperacao string
	ClassificacaoDescricao, LocalIncidencia             string
}

// OpcoesNFSe lista, pelo NBS (9 dígitos) e pela data, as combinações cIndOp/cClassTrib válidas (rtc_classif_nbs_indop_lc): só a prestação onerosa
// que não é aquisição do exterior, sem repetição, na ordem do cIndOp e do cClassTrib. Vazia se o NBS não tem classificação vigente.
func (r *Referencia) OpcoesNFSe(nbs, data string) []ClassificacaoNFSe {
	var cand []ClassificacaoNFSe
	chaves := map[string]bool{}
	for _, x := range r.nbsClass {
		if x.NBS != nbs || !x.Vale(data) || !x.PsOnerosa || x.AdqExterior {
			continue
		}
		cl := r.Classificacoes[x.ClassID]
		if cl == nil || !cl.Vale(data) {
			continue
		}
		var cst string
		if s := r.Situacoes[cl.SituacaoID]; s != nil {
			cst = s.CST
		}
		var ind *indicador
		for i := range r.indicadores {
			if r.indicadores[i].ID == x.IndOpID && r.indicadores[i].Vale(data) {
				ind = &r.indicadores[i]
			}
		}
		if ind == nil || ind.Codigo == "" {
			continue
		}
		c := ClassificacaoNFSe{CST: cst, Classificacao: cl.Codigo, IndicadorOperacao: ind.Codigo, TipoOperacao: ind.Tipo, ClassificacaoDescricao: cl.Descricao, LocalIncidencia: ind.Local}
		k := c.CST + "|" + c.Classificacao + "|" + c.IndicadorOperacao
		if !chaves[k] {
			chaves[k] = true
			cand = append(cand, c)
		}
	}
	sort.Slice(cand, func(i, j int) bool {
		if cand[i].IndicadorOperacao != cand[j].IndicadorOperacao {
			return cand[i].IndicadorOperacao < cand[j].IndicadorOperacao
		}
		return cand[i].Classificacao < cand[j].Classificacao
	})
	return cand
}

// ValidarEscolhaNFSe confere se a combinação cIndOp/cClassTrib escolhida é uma das válidas para o NBS na data e a devolve.
func (r *Referencia) ValidarEscolhaNFSe(nbs, data, indOp, classTrib string) (ClassificacaoNFSe, error) {
	opcoes := r.OpcoesNFSe(nbs, data)
	if len(opcoes) == 0 {
		return ClassificacaoNFSe{}, fmt.Errorf("o NBS %s não tem classificação de IBS/CBS vigente em %s (rtc_classif_nbs_indop_lc)", nbs, data)
	}
	for _, c := range opcoes {
		if c.IndicadorOperacao == indOp && c.Classificacao == classTrib {
			return c, nil
		}
	}
	return ClassificacaoNFSe{}, fmt.Errorf("a combinação cIndOp %s / cClassTrib %s não se aplica ao NBS %s em %s: escolha uma das %d combinações válidas", indOp, classTrib, nbs, data, len(opcoes))
}

// ResolverNFSe acha, pelo NBS e pela data, o cClassTrib e o cIndOp da NFS-e. Com escolha (indOp e classTrib não vazios) ela precisa ser uma das
// válidas; sem escolha vale a única combinação do NBS e, havendo várias, devolve erro com a lista para a pessoa escolher.
func (r *Referencia) ResolverNFSe(nbs, data, indOp, classTrib string) (ClassificacaoNFSe, error) {
	if indOp != "" || classTrib != "" {
		return r.ValidarEscolhaNFSe(nbs, data, indOp, classTrib)
	}
	cand := r.OpcoesNFSe(nbs, data)
	switch len(cand) {
	case 0:
		return ClassificacaoNFSe{}, fmt.Errorf("o NBS %s não tem classificação de IBS/CBS vigente em %s (rtc_classif_nbs_indop_lc)", nbs, data)
	case 1:
		return cand[0], nil
	}
	var lista []string
	for i, c := range cand {
		if i == 4 {
			lista = append(lista, "…")
			break
		}
		lista = append(lista, fmt.Sprintf("cIndOp %s / cClassTrib %s (%s)", c.IndicadorOperacao, c.Classificacao, c.TipoOperacao))
	}
	return ClassificacaoNFSe{}, fmt.Errorf("o NBS %s tem %d combinações possíveis de IBS/CBS em %s e o cIndOp depende da operação: escolha a combinação na atividade de serviço ou na nota: %s", nbs, len(cand), data, strings.Join(lista, "; "))
}
