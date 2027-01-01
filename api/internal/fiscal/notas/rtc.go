package notas

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// IBS e CBS (Reforma Tributária, LC 214/2025) nas notas: o motor de cálculo é o pacote fiscal/ibscbs (porte das calculadoras
// da Receita); aqui ficam a escolha do modo por loja, a base de cálculo do item e o mapeamento para o XML e os totais.

const (
	modoNenhum      = "nenhum"
	modoInformativo = "informativo"
	modoEmitir      = "emitir"
)

// IBSCBSTributoItem é o resultado de um tributo (CBS, IBS da UF ou IBS do município) no item: alíquotas em pontos percentuais.
type IBSCBSTributoItem struct {
	Aliquota        string `json:"aliquota" doc:"pIBSUF, pIBSMun ou pCBS (pontos percentuais)"`
	Valor           string `json:"valor" doc:"Valor devido (depois do diferimento)"`
	Calculado       string `json:"calculado" doc:"Valor antes do diferimento"`
	Reducao         string `json:"reducao,omitempty" required:"false" doc:"pRedAliq: percentual de redução da alíquota (grupo gRed)"`
	AliquotaEfetiva string `json:"aliquota_efetiva,omitempty" required:"false" doc:"pAliqEfet: alíquota depois da redução"`
	Diferimento     string `json:"diferimento,omitempty" required:"false" doc:"pDif: percentual diferido (grupo gDif)"`
	ValorDiferido   string `json:"valor_diferido,omitempty" required:"false" doc:"vDif"`
	Memoria         string `json:"memoria,omitempty" required:"false" doc:"Memória de cálculo (texto da Receita, com a fundamentação legal)"`
}

// IBSCBSSimplesItem é o evento de tributação do Simples Nacional (NT 2026.005, a partir de 2027): informativo, não vai ao XML da nota.
type IBSCBSSimplesItem struct {
	ReceitaBruta string `json:"receita_bruta"`
	TipoReceita  int    `json:"tipo_receita" doc:"tpRBSN"`
	Base         string `json:"base"`
	AliquotaIBS  string `json:"aliquota_ibs,omitempty" required:"false" doc:"pIBSSN: alíquota efetiva do IBS do PGDAS (pontos percentuais)"`
	AliquotaCBS  string `json:"aliquota_cbs,omitempty" required:"false" doc:"pCBSSN: alíquota efetiva da CBS do PGDAS (pontos percentuais)"`
	ValorIBS     string `json:"valor_ibs"`
	ValorCBS     string `json:"valor_cbs"`
	IBSPendente  string `json:"ibs_pendente_suspenso"`
	CBSPendente  string `json:"cbs_pendente_suspensa"`
	Total        string `json:"total"`
	Memoria      string `json:"memoria,omitempty" required:"false"`
	Atividade    string `json:"atividade_sn,omitempty" required:"false" doc:"cAtivSN do item no cálculo; a devolução que espelha este gTribSN mantém o mesmo código"`
}

// IBSCBSTotaisNota é o IBSCBSTot da nota: soma dos valores publicados dos itens calculados.
type IBSCBSTotaisNota struct {
	IBSSN     string `json:"ibs_sn,omitempty" required:"false" doc:"vIBSSN do gTribSN do total (Simples Nacional, NT 2026.005)"`
	CBSSN     string `json:"cbs_sn,omitempty" required:"false" doc:"vCBSSN do gTribSN do total; vazio: a nota não inclui gTribSN"`
	Base      string `json:"base"`
	IBSUF     string `json:"ibs_uf"`
	IBSMun    string `json:"ibs_mun"`
	IBS       string `json:"ibs"`
	CBS       string `json:"cbs"`
	DifIBSUF  string `json:"dif_ibs_uf"`
	DifIBSMun string `json:"dif_ibs_mun"`
	DifCBS    string `json:"dif_cbs"`
}

func (s *Service) referenciaRTC(ctx context.Context) (*ibscbs.Referencia, error) {
	return s.rtc.Obter(ctx, s.db.App)
}

// ReferenciaRTC é a referência do IBS/CBS (tabelas rtc_*), a mesma para a NF-e, a NFC-e e a NFS-e (o notasservico a pede aqui).
func (s *Service) ReferenciaRTC(ctx context.Context) (*ibscbs.Referencia, error) {
	return s.referenciaRTC(ctx)
}

// AquecerReferenciaRTC carrega a referência na subida da API. A carga usa uma conexão do pool; feita sob demanda, dentro da transação
// da primeira nota e com o pool inteiro ocupado, ela esperaria uma conexão que nunca vem (503). Aqui o pool está vazio. Se falhar,
// o erro volta e a carga segue sob demanda, como antes.
func (s *Service) AquecerReferenciaRTC(ctx context.Context) error {
	_, err := s.referenciaRTC(ctx)
	return err
}

func zeroIBSCBS(situacao, classificacao string, simples bool) IBSCBSItem {
	return IBSCBSItem{Situacao: situacao, Classificacao: classificacao, Base: zero2(), ValorCBS: zero2(), ValorIBSUF: zero2(), ValorIBSMun: zero2(), Informativo: simples}
}

func decSeguro(d decimal.Decimal) string { return d.String() }

// entradaRTC reúne o que o cálculo do IBS/CBS precisa de um item (a base é a unificada da NF-e/NFC-e, 2 casas).
type entradaRTC struct {
	Modo, UF    string
	Municipio   int
	Modelo, CRT int
	Presenca    int // indPres da nota
	// EnderecoDest: a nota leva o endereço do destinatário (E05 enderDest). O local de entrega (G01) o Nitrous ainda não gera.
	EnderecoDest   bool
	ContribuinteIS bool
	Data           time.Time
	Regra          RegraTributacao
	NCM            string
	Quantidade     decimal.Decimal
	Produtos       decimal.Decimal // vProd
	Frete          decimal.Decimal
	Seguro         decimal.Decimal
	Outras         decimal.Decimal
	Desconto       decimal.Decimal
	SNPIBS         string
	SNPCBS         string
	Numero         int
	// EmiteSimples: loja CRT 1 ou 2 sem regime regular, em «emitir», com nota de 2027 em diante: o item leva o gTribSN (NT 2026.005) e, no
	// excesso de sublimite (CRT 2), também o gIBSCBS do regime regular com a CBS zerada.
	EmiteSimples bool
	AtividadeSN  string // cAtivSN do item; 90 (operação não tributável) não compõe a receita bruta do Simples
}

// emiteSimplesRTC diz se a nota da loja leva o grupo IBSCBS com gTribSN (NT 2026.005 §2.3): a loja do Simples (CRT 1, ou CRT 2 no
// excesso de sublimite) sem opção pelo regime regular, com o IBS/CBS em «emitir» (a chave fica desligada até o contador confirmar as alíquotas do PGDAS), em nota emitida a
// partir de 01/01/2027. Antes disso, ou fora desse caso, nada muda no XML.
func emiteSimplesRTC(cfg FiscalConfig, emissao time.Time) bool {
	return cfg.IBSCBSModo == modoEmitir && (cfg.CRT == 1 || cfg.CRT == 2) && regimeNaEmissao(cfg, emissao) == fiscal.RegimeIBSCBSNenhum && fiscal.IBSCBSSimplesVigente(emissao)
}

// regimeNaEmissao é o tpRegimeIBSCBS que a nota emitida em `emissao` leva (0 antes de 14/12/2026).
func regimeNaEmissao(cfg FiscalConfig, emissao time.Time) int {
	if cfg.IBSCBSRegime == nil || !fiscal.SimplesRTCVigente(emissao) {
		return fiscal.RegimeIBSCBSNenhum
	}
	return fiscal.RegimeIBSCBSNaEmissao(*cfg.IBSCBSRegime, emissao)
}

// exigeAtividadeSN diz se a nota emitida em `emissao` leva o cAtivSN por item (a tela mostra a atividade do Simples em cada item).
func exigeAtividadeSN(cfg FiscalConfig, emissao time.Time) bool {
	return fiscal.SimplesRTCVigente(emissao) && fiscal.ExigeAtividadeSN(cfg.CRT, regimeNaEmissao(cfg, emissao))
}

// atividadeSNItem escolhe o cAtivSN do item (NT 2026.005 §2.2) e diz se o 90 foi sugerido. A escolha do item vale sempre; sem ela, a
// partir de 2027 devolução, transferência, remessa e bonificação levam 90 (fiscal.SugereAtividadeSN90) e o resto leva a atividade da
// loja. Sem atividade gravada na loja nada é sugerido: o cAtivSN só sai depois que o contador confirma a atividade (decisão da X-30).
func atividadeSNItem(cfg FiscalConfig, emissao time.Time, finalidade, tipoOperacao int, cfop, escolhida string) (string, bool) {
	if !exigeAtividadeSN(cfg, emissao) {
		return "", false
	}
	if escolhida != "" {
		return escolhida, false
	}
	if cfg.AtividadeSN != "" && fiscal.IBSCBSSimplesVigente(emissao) && fiscal.SugereAtividadeSN90(finalidade, tipoOperacao, cfop) {
		return fiscal.AtividadeSNNaoTributavel, cfg.AtividadeSN != fiscal.AtividadeSNNaoTributavel
	}
	return cfg.AtividadeSN, false
}

// aplicarRTC calcula o IBS/CBS do item e grava o resultado em imp.IBSCBS. Em "emitir" (CRT 3) qualquer problema vira aviso e bloqueio
// de emissão (nunca se omite o grupo em silêncio); em "informativo" o problema só fica em ibscbs.erros e o item mantém o cálculo antigo.
func (s *Service) aplicarRTC(ctx context.Context, e entradaRTC, imp *ImpostosItem) {
	if e.Modo == modoNenhum {
		z := zeroIBSCBS(e.Regra.IBSCBS.Situacao, e.Regra.IBSCBS.Classificacao, true)
		z.Estado = modoNenhum
		imp.IBSCBS = z
		return
	}
	// Só «emitir» (CRT 3) transforma o problema em aviso e bloqueio da nota. Em «informativo» o IBS/CBS nunca impede emitir: o problema
	// fica em ibscbs.erros do item (a tela mostra), e a nota sai como sempre.
	problema := func(msg string) {
		imp.IBSCBS.Erros = append(imp.IBSCBS.Erros, msg)
		if e.Modo == modoEmitir && (e.CRT == 3 || e.EmiteSimples) {
			imp.Avisos = append(imp.Avisos, "IBS/CBS: "+msg)
			imp.BloqueiosEmissao = append(imp.BloqueiosEmissao, "IBS/CBS: "+msg)
		}
	}
	ref, err := s.referenciaRTC(ctx)
	if err != nil {
		problema("tabelas de referência indisponíveis: " + err.Error())
		return
	}
	data := e.Data.Format("2006-01-02")
	// Excesso de sublimite em «emitir»: desde 2027 o IBS sai do Simples (LC 123, art. 13-A) e vai no gIBSCBS pelo regime regular, com a
	// CBS zerada; a CBS continua no Simples, no gTribSN (NT 2026.005 §2.3).
	sublimite := e.EmiteSimples && e.CRT == 2
	if sublimite {
		imp.IBSCBS.Estado = "simples" // fica assim se o cálculo não fechar: a emissão recusa o item
		if strings.TrimSpace(e.SNPCBS) == "" {
			problema("informe a alíquota efetiva da CBS do PGDAS na configuração fiscal da loja: ela é informada no grupo gTribSN da nota.")
			return
		}
	}
	if e.CRT != 3 && !sublimite {
		// Simples Nacional: sem IBS/CBS na nota; a partir de 2027 o evento de tributação do Simples, quando as alíquotas do PGDAS estão informadas.
		imp.IBSCBS.Estado = "simples"
		if e.EmiteSimples {
			s.simplesEmitir(ref, e, data, imp, problema)
			return
		}
		if data >= "2027-01-01" && e.SNPIBS != "" && e.SNPCBS != "" {
			s.simplesRTC(ref, e, data, imp, problema)
		}
		return
	}
	// indPres 5 (presencial fora do estabelecimento) só exige o município do fato gerador do IBS/CBS (ide/cMunFGIBS, NT 2025.002) quando a nota
	// não leva o endereço do destinatário (E05) nem o local de entrega (G01): é a regra do leiauteNFe_v4.00.xsd. Com endereço a SEFAZ usa o dele.
	// O cMunFGIBS ainda não é gerado, então só sem endereço a nota fica bloqueada em «emitir» (em vez de seguir para uma rejeição).
	if e.Modo == modoEmitir && e.Presenca == 5 && !e.EnderecoDest {
		problema(msgRTCPresencaForaSemEndereco)
		return
	}
	base, err := ibscbs.CalcularBaseUnificada(ibscbs.ComponentesBase{
		"vProd": e.Produtos, "vFrete": e.Frete, "vSeg": e.Seguro, "vOutro": e.Outras, "vDesc": e.Desconto,
		"vICMS": num.DecOuZero(imp.ICMS.Valor), "vFCP": num.DecOuZero(imp.ICMS.ValorFCP), "vPIS": num.DecOuZero(imp.PIS.Valor), "vCOFINS": num.DecOuZero(imp.COFINS.Valor),
		"vICMSUFDest": difalValor(imp, false), "vFCPUFDest": difalValor(imp, true),
	}, e.Data.Year(), ibscbs.NaturezaBem, e.Modelo)
	if err != nil {
		problema(err.Error())
		return
	}
	item := ibscbs.Item{Numero: e.Numero, CST: e.Regra.IBSCBS.Situacao, CClassTrib: strings.TrimSpace(e.Regra.IBSCBS.Classificacao), NCM: e.NCM,
		Base: ibscbs.ArredondarValor(base.RG), Quantidade: e.Quantidade}
	if item.CClassTrib == "" {
		problema("informe o cClassTrib (classificação tributária) na regra de IBS/CBS do grupo de tributação.")
		return
	}
	var faltam, alertas []string
	if data >= "2027-01-01" { // a partir de 2027 as alíquotas são informadas (REG-037): a regra do grupo ou a oficial da data
		item.Aliquotas, faltam, alertas = aliquotasNominais(ref, e.Regra.IBSCBS, item.CClassTrib, e.UF, e.Municipio, data, sublimite)
	}
	// O NCM indica quais bens podem sofrer IS. A condição do emitente (LC 214, art. 424) vem da configuração da loja.
	// Para contribuinte com NCM sujeito ao IS, «emitir» bloqueia e «informativo» avisa.
	var avisosIS []string
	if e.ContribuinteIS && ref.ImpostoSeletivoAplicavel(e.NCM, data) {
		msg := msgRTCImpostoSeletivo(e.NCM)
		if e.Modo == modoEmitir {
			imp.IBSCBS = IBSCBSItem{Situacao: item.CST, Classificacao: item.CClassTrib, Estado: string(ibscbs.NaoImplementado), DataFatoGerador: data, Erros: []string{msg},
				Base: zero2(), ValorCBS: zero2(), ValorIBSUF: zero2(), ValorIBSMun: zero2(), ValorIBS: zero2()}
			imp.Avisos = append(imp.Avisos, "IBS/CBS: "+msg)
			imp.BloqueiosEmissao = append(imp.BloqueiosEmissao, "IBS/CBS: "+msg)
			return
		}
		avisosIS = append(avisosIS, msg)
	}
	res := ref.CalcularItem(ibscbs.Contexto{Data: data, UF: e.UF, Municipio: e.Municipio, Modelo: e.Modelo}, item)
	out := IBSCBSItem{Situacao: res.CST, Classificacao: res.CClassTrib, Estado: string(res.Estado), DataFatoGerador: data,
		Base: zero2(), ValorCBS: zero2(), ValorIBSUF: zero2(), ValorIBSMun: zero2(), ValorIBS: zero2(), Tratamento: res.Tratamento, Fundamento: res.Fundamento}
	if res.Estado != ibscbs.Calculado {
		msgs := faltam
		for _, er := range res.Erros {
			msgs = append(msgs, er.Codigo+" "+er.Titulo+": "+er.Detalhe)
		}
		for _, msg := range msgs {
			out.Erros = append(out.Erros, msg)
			if e.Modo == modoEmitir && (e.CRT == 3 || sublimite) {
				imp.Avisos = append(imp.Avisos, "IBS/CBS: "+msg)
				imp.BloqueiosEmissao = append(imp.BloqueiosEmissao, "IBS/CBS: "+msg)
			}
		}
		// Informativo: mantém o cálculo antigo (alíquotas da regra) para a tela; o XML nunca recebe um grupo com erro.
		if e.Modo != modoEmitir {
			legado := imp.IBSCBS
			legado.Estado, legado.Erros, legado.DataFatoGerador = out.Estado, out.Erros, data
			out = legado
		}
		out.Erros, out.Alertas = append(out.Erros, avisosIS...), alertas
		imp.IBSCBS = out
		return
	}
	out.Grupo = res.TemGrupo()
	out.Emite = e.Modo == modoEmitir
	if res.TemGrupo() {
		out.Base, out.ValorCBS, out.ValorIBSUF, out.ValorIBSMun, out.ValorIBS = num.S2(res.VBC), num.S2(res.CBS.Valor), num.S2(res.IBSUF.Valor), num.S2(res.IBSMun.Valor), num.S2(res.VIBS)
		out.CBS, out.IBSUF, out.IBSMun = tributoItem(res.CBS), tributoItem(res.IBSUF), tributoItem(res.IBSMun)
	}
	out.Erros, out.Alertas = append(out.Erros, avisosIS...), alertas
	imp.IBSCBS = out
	if sublimite {
		s.simplesRTC(ref, e, data, imp, problema)
		if sn := imp.IBSCBS.Simples; sn == nil || sn.AliquotaCBS == "" {
			problema("não foi possível calcular a CBS do Simples Nacional deste item; confira o cClassTrib e a alíquota do PGDAS.")
			imp.IBSCBS.Simples = nil
		}
	}
}

const msgRTCPresencaForaSemEndereco = "operação presencial fora do estabelecimento (indPres 5) sem endereço do destinatário nem local de entrega exige o município do fato gerador (cMunFGIBS), que ainda não é gerado; informe o endereço do destinatário, use outro tipo de atendimento ou mantenha a loja em «informativo»."

func msgRTCImpostoSeletivo(ncm string) string {
	return "REG-NI-006 Imposto Seletivo não implementado: o NCM " + ncm + " está sujeito ao Imposto Seletivo e o cálculo do IS ainda não existe; a nota não pode ser emitida com IBS/CBS sem ele."
}

// bloqueiosRTCDevolucao devolve os bloqueios de IBS/CBS que continuam valendo quando os valores do item vêm da nota de origem.
// A regra da natureza de devolução não recalcula o item; só a estrutura da nota (indPres 5 sem endereço) e o IS, que o motor ainda
// não calcula, impedem a emissão. Só vale em «emitir» no regime normal, como em aplicarRTC.
func (s *Service) bloqueiosRTCDevolucao(ctx context.Context, e entradaRTC) []string {
	if e.Modo != modoEmitir || e.CRT != 3 {
		return nil
	}
	var bloqueios []string
	if e.Presenca == 5 && !e.EnderecoDest {
		bloqueios = append(bloqueios, "IBS/CBS: "+msgRTCPresencaForaSemEndereco)
	}
	if e.ContribuinteIS {
		ref, err := s.referenciaRTC(ctx)
		if err != nil {
			bloqueios = append(bloqueios, "IBS/CBS: tabelas de referência indisponíveis: "+err.Error())
		} else if ref.ImpostoSeletivoAplicavel(e.NCM, e.Data.Format("2006-01-02")) {
			bloqueios = append(bloqueios, "IBS/CBS: "+msgRTCImpostoSeletivo(e.NCM))
		}
	}
	return bloqueios
}

func difalValor(imp *ImpostosItem, fcp bool) decimal.Decimal {
	if imp.DIFAL == nil {
		return decimal.Zero
	}
	if fcp {
		return num.DecOuZero(imp.DIFAL.ValorFCP)
	}
	return num.DecOuZero(imp.DIFAL.ValorDestino)
}

func tributoItem(t *ibscbs.TributoItem) *IBSCBSTributoItem {
	o := &IBSCBSTributoItem{Aliquota: decSeguro(t.Aliquota), Valor: num.S2(t.Valor), Calculado: num.S2(t.Calculado), Memoria: t.Memoria}
	if t.Reducao != nil {
		o.Reducao, o.AliquotaEfetiva = decSeguro(t.Reducao.PRedAliq), decSeguro(t.Reducao.PAliqEfet)
	}
	if t.Diferimento != nil {
		o.Diferimento, o.ValorDiferido = decSeguro(t.Diferimento.PDif), num.S2(t.Diferimento.VDif)
	}
	return o
}

// simplesRTC calcula o evento de tributação do Simples (informativo) para um item de loja CRT 1/2 a partir de 2027.
func (s *Service) simplesRTC(ref *ibscbs.Referencia, e entradaRTC, data string, imp *ImpostosItem, problema func(string)) {
	cl := ref.ClassificacaoPorCodigo(strings.TrimSpace(e.Regra.IBSCBS.Classificacao), data)
	tp := 1 // sem cClassTrib informado: receita bruta interna (tpRBSN 1)
	if cl != nil {
		tp = cl.TpRBSN
	}
	if e.AtividadeSN == fiscal.AtividadeSNNaoTributavel {
		tp = 0 // cAtivSN 90, operação não tributável: não é receita bruta do Simples (tpRBSN 0, NT 2026.005 §5, P27)
	}
	// A mesma alíquota vai ao cálculo e ao XML (pIBSSN/pCBSSN, até 4 casas); a configuração já recusa mais casas.
	pi, pc := num.DecOuZero(e.SNPIBS).Round(casasAliquotaPGDAS), num.DecOuZero(e.SNPCBS).Round(casasAliquotaPGDAS)
	base := e.Produtos.Add(e.Frete).Add(e.Seguro).Add(e.Outras).Sub(e.Desconto)
	r, err := ref.CalcularSimples(ibscbs.RegimeSimples{CRT: e.CRT}, data, ibscbs.ItemSimples{Numero: e.Numero, Base: base, TpRBSN: tp, PIBSSN: &pi, PCBSSN: &pc})
	if err != nil {
		imp.IBSCBS.Erros = append(imp.IBSCBS.Erros, "Simples Nacional: "+err.Error())
		return
	}
	if !r.Calculado {
		return
	}
	imp.IBSCBS.Simples = &IBSCBSSimplesItem{ReceitaBruta: num.S2(r.VRBSNItem), TipoReceita: r.TpRBSN, Base: num.S2(r.VBC), ValorIBS: num.S2(r.VIBSSN), ValorCBS: num.S2(r.VCBSSN),
		AliquotaIBS: decSeguro(r.PIBSSN), AliquotaCBS: decSeguro(r.PCBSSN),
		IBSPendente: num.S2(r.VIBSPendSusp), CBSPendente: num.S2(r.VCBSPendSusp), Total: num.S2(r.TotalItem), Memoria: r.Memoria, Atividade: e.AtividadeSN}
	if e.EmiteSimples && !r.GeraIBS {
		imp.IBSCBS.Simples.AliquotaIBS = "" // sublimite: o gTribSN sai sem o gIBSSN
	}
}

const msgDevolucaoSemTribSN = "IBS/CBS: a nota de origem não tem o grupo gTribSN do Simples Nacional; a devolução é emitida sem o grupo IBSCBS (NT 2026.005 §2.4)."

// espelharIBSCBSSimples prepara o IBSCBS da devolução da loja do Simples em «emitir» (NT 2026.005 §2.4): com gTribSN na origem, o
// grupo sai com os valores dela na data desta nota; sem gTribSN (NF-e do fornecedor do regime normal, ou origem de antes de 2027), a
// devolução sai sem o grupo IBSCBS, sem bloqueio. No excesso de sublimite (comGrupo, CRT 2) a loja informa o gIBSCBS: o da origem é
// espelhado mesmo sem gTribSN. Diz se descartou um grupo da origem (para avisar).
func espelharIBSCBSSimples(g *IBSCBSItem, emissao time.Time, comGrupo bool) bool {
	if g.Simples != nil || comGrupo && g.Estado == string(ibscbs.Calculado) {
		g.Emite, g.DataFatoGerador = true, emissao.In(brt).Format("2006-01-02")
		return false
	}
	descartou := g.Estado != ""
	*g = IBSCBSItem{}
	return descartou
}

// atividadeDaOrigem é o cAtivSN que a devolução mantém quando espelha o gTribSN da nota de origem: o da origem, sem o 90 automático
// (os valores espelhados compõem a receita bruta). Sem o código gravado na origem, vale a atividade da loja. Vazio = regra automática.
func atividadeDaOrigem(imp *ImpostosItem, cfg FiscalConfig) string {
	if imp == nil || imp.IBSCBS.Simples == nil {
		return ""
	}
	if a := imp.IBSCBS.Simples.Atividade; a != "" {
		return a
	}
	return cfg.AtividadeSN
}

// simplesEmitir monta o IBSCBS do item da loja do Simples em «emitir» (NT 2026.005 §2.3, CRT 1 sem regime regular): CST e cClassTrib da
// regra do grupo e o gTribSN com as alíquotas efetivas do PGDAS e o valor do cálculo do Simples (fiscal/ibscbs/simples.go). Sem gIBSCBS.
// Qualquer falta bloqueia a emissão: em «emitir» nunca se omite o grupo em silêncio.
func (s *Service) simplesEmitir(ref *ibscbs.Referencia, e entradaRTC, data string, imp *ImpostosItem, problema func(string)) {
	g := &imp.IBSCBS
	g.Situacao, g.Classificacao, g.DataFatoGerador = strings.TrimSpace(e.Regra.IBSCBS.Situacao), strings.TrimSpace(e.Regra.IBSCBS.Classificacao), data
	if len(g.Situacao) != 3 || len(g.Classificacao) != 6 {
		problema("informe o CST (3 dígitos) e o cClassTrib (6 dígitos) na regra de IBS/CBS do grupo de tributação: a nota do Simples inclui o grupo IBSCBS a partir de 2027.")
		return
	}
	if e.SNPIBS == "" || e.SNPCBS == "" {
		problema("informe as alíquotas efetivas do IBS e da CBS do PGDAS na configuração fiscal da loja: elas são informadas no grupo gTribSN da nota.")
		return
	}
	s.simplesRTC(ref, e, data, imp, problema)
	if g.Simples == nil || g.Simples.AliquotaCBS == "" {
		problema("não foi possível calcular o IBS/CBS do Simples Nacional deste item; confira o cClassTrib e as alíquotas do PGDAS.")
		g.Simples = nil
		return
	}
	g.Emite = true
}

// totaisIBSCBS soma os valores publicados dos itens calculados; nulo se nenhum item tem grupo de valores nem gTribSN.
func totaisIBSCBS(itens []NotaItem) *IBSCBSTotaisNota {
	var base, uf, mun, cbs, dUF, dMun, dCBS, ibsSN, cbsSN decimal.Decimal
	tem, temSN := false, false
	for _, it := range itens {
		g := it.Impostos.IBSCBS
		if g.Emite && g.Simples != nil {
			temSN = true
			ibsSN, cbsSN = ibsSN.Add(num.DecOuZero(g.Simples.ValorIBS)), cbsSN.Add(num.DecOuZero(g.Simples.ValorCBS))
		}
		if !g.Emite || g.Estado != string(ibscbs.Calculado) || g.CBS == nil {
			continue
		}
		tem = true
		base = base.Add(num.DecOuZero(g.Base))
		uf, mun, cbs = uf.Add(num.DecOuZero(g.IBSUF.Valor)), mun.Add(num.DecOuZero(g.IBSMun.Valor)), cbs.Add(num.DecOuZero(g.CBS.Valor))
		dUF, dMun, dCBS = dUF.Add(num.DecOuZero(g.IBSUF.ValorDiferido)), dMun.Add(num.DecOuZero(g.IBSMun.ValorDiferido)), dCBS.Add(num.DecOuZero(g.CBS.ValorDiferido))
	}
	if !tem && !temSN {
		return nil
	}
	t := &IBSCBSTotaisNota{Base: num.S2(base), IBSUF: num.S2(uf), IBSMun: num.S2(mun), IBS: num.S2(uf.Add(mun)), CBS: num.S2(cbs), DifIBSUF: num.S2(dUF), DifIBSMun: num.S2(dMun), DifCBS: num.S2(dCBS)}
	if temSN {
		t.IBSSN, t.CBSSN = num.S2(ibsSN), num.S2(cbsSN)
	}
	return t
}

// ---------- XML ----------

func rtcAliq(s string) string { return sefaz.AliquotaRTC(s) }

func rtcTributoXML(t *IBSCBSTributoItem) fiscal.IBSCBSTributo {
	o := fiscal.IBSCBSTributo{Aliquota: rtcAliq(t.Aliquota), Valor: t.Valor}
	if t.Reducao != "" {
		o.PRedAliq, o.PAliqEfet = rtcAliq(t.Reducao), rtcAliq(t.AliquotaEfetiva)
	}
	if t.Diferimento != "" {
		o.PDif, o.VDif = rtcAliq(t.Diferimento), t.ValorDiferido
	}
	return o
}

// ibscbsParaMotor monta o grupo do item; nil quando a loja não emite IBS/CBS. Item com problema bloqueia a emissão (já registrado
// em BloqueiosEmissao); aqui só se recusa a gerar um grupo incompleto.
// espelho: devolução vinculada, cujo IBSCBS veio da nota de origem (não é recalculado).
func ibscbsParaMotor(it NotaItem, cfg FiscalConfig, data time.Time, espelho bool, f *problemas) *fiscal.IBSCBS {
	if emiteSimplesRTC(cfg, data) {
		return ibscbsSimplesParaMotor(it, cfg, data, espelho, f)
	}
	if cfg.IBSCBSModo != modoEmitir || cfg.CRT != 3 {
		return nil
	}
	g := it.Impostos.IBSCBS
	if g.Estado != string(ibscbs.Calculado) {
		f.item(it, "IBS/CBS não calculado ("+g.Estado+"): corrija o grupo de tributação e recalcule o rascunho antes de emitir.")
		return nil
	}
	// A devolução leva as alíquotas da nota de origem, mesmo de outro ano (NT 2025.002: UB18-10, UB37-10 e UB56 não valem para ela).
	// O ano é o do dhEmi (fuso da loja), o mesmo que escolheu as alíquotas no rascunho.
	if !espelho && g.DataFatoGerador != "" && g.DataFatoGerador[:4] != strconv.Itoa(data.Year()) {
		f.item(it, "IBS/CBS foi calculado para "+g.DataFatoGerador+": recalcule o rascunho antes de emitir: abra, confira a data de emissão e salve (as regras variam de um ano para o outro).")
		return nil
	}
	return grupoIBSCBSXML(g)
}

// grupoIBSCBSXML monta o IBSCBS do item com o gIBSCBS calculado (sem o gIBSCBS quando a situação tributária não o gera).
func grupoIBSCBSXML(g IBSCBSItem) *fiscal.IBSCBS {
	out := &fiscal.IBSCBS{CST: g.Situacao, Classificacao: g.Classificacao}
	if g.CBS != nil {
		out.Grupo = &fiscal.IBSCBSGrupo{Base: g.Base, IBSUF: rtcTributoXML(g.IBSUF), IBSMun: rtcTributoXML(g.IBSMun), CBS: rtcTributoXML(g.CBS), ValorIBS: g.ValorIBS}
	}
	return out
}

// ibscbsSimplesParaMotor monta o IBSCBS do item da loja do Simples (CST, cClassTrib e gTribSN, sem gIBSCBS). Na devolução sem gTribSN na
// origem (estado vazio: o rascunho espelhou a origem, NT 2026.005 §2.4) o item sai sem o grupo. O ano compara no horário de Brasília,
// como o InicioIBSCBSSimples e a data do fato gerador do rascunho: a loja em UTC−4/−5 não fica bloqueada entre 00h de Brasília e a
// meia-noite local.
func ibscbsSimplesParaMotor(it NotaItem, cfg FiscalConfig, data time.Time, espelho bool, f *problemas) *fiscal.IBSCBS {
	g := it.Impostos.IBSCBS
	if g.Estado == "" && g.Simples == nil {
		return nil
	}
	if g.DataFatoGerador != "" && g.DataFatoGerador[:4] != strconv.Itoa(data.In(brt).Year()) || g.DataFatoGerador == "" && g.Simples == nil {
		f.item(it, "o IBS/CBS do Simples foi calculado para outra data: recalcule o rascunho antes de emitir (o grupo gTribSN vale a partir de 2027).")
		return nil
	}
	sn := g.Simples
	// Excesso de sublimite devolvendo nota sem gTribSN (fornecedor do regime normal): o gIBSCBS da origem, sozinho.
	if espelho && cfg.CRT == 2 && sn == nil && g.Emite {
		return grupoIBSCBSXML(g)
	}
	if !g.Emite || sn == nil || sn.AliquotaCBS == "" {
		f.item(it, "IBS/CBS do Simples não calculado: confira o CST e o cClassTrib do grupo de tributação e as alíquotas do PGDAS, e recalcule o rascunho antes de emitir.")
		return nil
	}
	// Excesso de sublimite: sem o gIBSCBS calculado não há IBS a informar.
	if cfg.CRT == 2 && !espelho && g.Estado != string(ibscbs.Calculado) {
		f.item(it, "IBS/CBS não calculado ("+g.Estado+"): corrija o grupo de tributação e recalcule o rascunho antes de emitir.")
		return nil
	}
	// Rascunho calculado com outras alíquotas do PGDAS (a configuração mudou depois): o gTribSN sairia com a alíquota antiga. A devolução
	// vinculada mantém as alíquotas da nota de origem. No sublimite o IBS não é do PGDAS.
	ibsMudou := cfg.CRT == 1 && !num.DecOuZero(sn.AliquotaIBS).Equal(num.DecOuZero(cfg.IBSCBSSNPIBS).Round(casasAliquotaPGDAS))
	if !espelho && (ibsMudou || !num.DecOuZero(sn.AliquotaCBS).Equal(num.DecOuZero(cfg.IBSCBSSNPCBS).Round(casasAliquotaPGDAS))) {
		f.item(it, "as alíquotas do PGDAS do rascunho (IBS "+sn.AliquotaIBS+"%, CBS "+sn.AliquotaCBS+"%) diferem das registradas na configuração fiscal: recalcule o rascunho e confira a data de emissão antes de emitir.")
		return nil
	}
	out := grupoIBSCBSXML(g)
	out.TribSN = &fiscal.TribSN{PCBSSN: rtcAliq(sn.AliquotaCBS), VCBSSN: sn.ValorCBS}
	if sn.AliquotaIBS != "" {
		out.TribSN.PIBSSN, out.TribSN.VIBSSN = rtcAliq(sn.AliquotaIBS), sn.ValorIBS
	}
	return out
}

func totaisIBSCBSParaMotor(n NotaFiscal, cfg FiscalConfig, emissao time.Time) *fiscal.IBSCBSTotais {
	t := n.Totais.IBSCBS
	if emiteSimplesRTC(cfg, emissao) {
		if t == nil {
			return nil
		}
		var sn *fiscal.TribSNTotais
		if t.CBSSN != "" {
			sn = &fiscal.TribSNTotais{VIBSSN: t.IBSSN, VCBSSN: t.CBSSN}
		}
		if slices.ContainsFunc(n.Itens, func(it NotaItem) bool { return it.Impostos.IBSCBS.Emite && it.Impostos.IBSCBS.CBS != nil }) {
			return &fiscal.IBSCBSTotais{Base: t.Base, IBSUF: t.IBSUF, IBSMun: t.IBSMun, IBS: t.IBS, CBS: t.CBS, DifIBSUF: t.DifIBSUF, DifIBSMun: t.DifIBSMun, DifCBS: t.DifCBS, TribSN: sn}
		}
		if sn == nil {
			return nil
		}
		return &fiscal.IBSCBSTotais{Base: "0.00", SemGIBSCBS: true, TribSN: sn}
	}
	if cfg.IBSCBSModo != modoEmitir || cfg.CRT != 3 || t == nil {
		return nil
	}
	return &fiscal.IBSCBSTotais{Base: t.Base, IBSUF: t.IBSUF, IBSMun: t.IBSMun, IBS: t.IBS, CBS: t.CBS, DifIBSUF: t.DifIBSUF, DifIBSMun: t.DifIBSMun, DifCBS: t.DifCBS}
}

var _ = fmt.Sprintf

// ---------- Explicar um cálculo (HTTP e MCP chamam este mesmo service) ----------

type ExplicarIBSCBSInput struct {
	Data           string `json:"data,omitempty" required:"false" doc:"Fato gerador, AAAA-MM-DD; vazio: hoje"`
	UF             string `json:"uf" minLength:"2" maxLength:"2" doc:"UF do destino (IBS da UF)"`
	Municipio      string `json:"municipio,omitempty" required:"false" doc:"Código IBGE do município do fato gerador (IBS municipal)"`
	Modelo         int    `json:"modelo,omitempty" required:"false" enum:"55,65,91" doc:"55 NF-e (padrão), 65 NFC-e ou 91 NFS-e"`
	CST            string `json:"cst" doc:"CST do IBS/CBS (3 dígitos)"`
	Classificacao  string `json:"classificacao" doc:"cClassTrib (6 dígitos)"`
	NCM            string `json:"ncm,omitempty" required:"false" doc:"NCM de 8 dígitos (produtos)"`
	NBS            string `json:"nbs,omitempty" required:"false" doc:"NBS de 9 dígitos (serviços)"`
	Base           string `json:"base" doc:"Base de cálculo do IBS/CBS, em reais (use a base unificada: vProd + frete + seguro + outras − desconto − ICMS − PIS/COFINS até 2026)" jsonschema:"Base de cálculo do IBS/CBS, em reais (use a base unificada: vProd + frete + seguro + outras − desconto − ICMS − PIS/COFINS até 2026) (vírgula também é aceita; no máximo 2 casas)"`
	Quantidade     string `json:"quantidade,omitempty" required:"false" jsonschema:"quantidade do item (aceita vírgula)"`
	AliquotaCBS    string `json:"aliquota_cbs,omitempty" required:"false" doc:"Alíquota nominal da CBS em pontos percentuais; só a partir de 2027. Vazia usa a oficial publicada para a data"`
	AliquotaIBSUF  string `json:"aliquota_ibs_uf,omitempty" required:"false" jsonschema:"alíquota do IBS da UF, em pontos percentuais"`
	AliquotaIBSMun string `json:"aliquota_ibs_mun,omitempty" required:"false" jsonschema:"alíquota do IBS municipal, em pontos percentuais"`
}

type ExplicacaoIBSCBS struct {
	Estado     string             `json:"estado" doc:"CALCULADO, INCONSISTENCIA_ENTRADA, NAO_IMPLEMENTADO ou FALHA_TECNICA"`
	Erros      []string           `json:"erros"`
	CST        string             `json:"cst"`
	Situacao   string             `json:"situacao"`
	Tratamento string             `json:"tratamento"`
	Fundamento string             `json:"fundamento"`
	Base       string             `json:"base"`
	CBS        *IBSCBSTributoItem `json:"cbs,omitempty" required:"false"`
	IBSUF      *IBSCBSTributoItem `json:"ibs_uf,omitempty" required:"false"`
	IBSMun     *IBSCBSTributoItem `json:"ibs_mun,omitempty" required:"false"`
	ValorIBS   string             `json:"valor_ibs"`
	Versao     string             `json:"versao_base" doc:"Versão da base de dados da Receita usada (tabelas rtc_*)"`
}

// ExplicarIBSCBS calcula um item com o motor da Receita e devolve a memória de cálculo e a fundamentação. Não grava nada.
func (s *Service) ExplicarIBSCBS(ctx context.Context, in ExplicarIBSCBSInput) (ExplicacaoIBSCBS, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver|fiscal.notas.criar|fiscal.notas.editar"); err != nil {
		return ExplicacaoIBSCBS{}, err
	}
	f := apperr.Fields{}
	data := strings.TrimSpace(in.Data)
	if data == "" {
		data = time.Now().In(brt).Format("2006-01-02")
	} else {
		br.ParseDataMsg(f, "data", data, br.MsgDataCurta)
	}
	modelo := in.Modelo
	if modelo == 0 {
		modelo = NFe
	}
	base := num.DecCampo(f, "base", in.Base, true)
	qtd := decimal.NewFromInt(1)
	if strings.TrimSpace(in.Quantidade) != "" {
		qtd = num.DecCampo(f, "quantidade", in.Quantidade, false)
	}
	var nominais *ibscbs.AliquotasNominais
	if in.AliquotaCBS != "" || in.AliquotaIBSUF != "" || in.AliquotaIBSMun != "" {
		c, u, m := num.DecCampo(f, "aliquota_cbs", in.AliquotaCBS, false), num.DecCampo(f, "aliquota_ibs_uf", in.AliquotaIBSUF, false), num.DecCampo(f, "aliquota_ibs_mun", in.AliquotaIBSMun, false)
		nominais = &ibscbs.AliquotasNominais{CBS: &c, IBSUF: &u, IBSMun: &m}
	}
	if err := f.Err(); err != nil {
		return ExplicacaoIBSCBS{}, err
	}
	ref, err := s.referenciaRTC(ctx)
	if err != nil {
		return ExplicacaoIBSCBS{}, err
	}
	mun, _ := strconv.Atoi(strings.TrimSpace(in.Municipio))
	nominais = completarComOficiais(ref, nominais, in, strings.TrimSpace(in.Classificacao), mun, data)
	res := ref.CalcularItem(ibscbs.Contexto{Data: data, UF: strings.ToUpper(strings.TrimSpace(in.UF)), Municipio: mun, Modelo: modelo},
		ibscbs.Item{Numero: 1, CST: strings.TrimSpace(in.CST), CClassTrib: strings.TrimSpace(in.Classificacao), NCM: br.Digits(in.NCM), NBS: br.Digits(in.NBS), Base: base, Quantidade: qtd, Aliquotas: nominais})
	out := ExplicacaoIBSCBS{Estado: string(res.Estado), Erros: []string{}, CST: res.CST, Situacao: res.Situacao, Tratamento: res.Tratamento, Fundamento: res.Fundamento, Base: num.S2(res.VBC), ValorIBS: num.S2(res.VIBS), Versao: ref.Versao}
	for _, e := range res.Erros {
		out.Erros = append(out.Erros, e.Codigo+" "+e.Titulo+": "+e.Detalhe)
	}
	if res.TemGrupo() {
		out.CBS, out.IBSUF, out.IBSMun = tributoItem(res.CBS), tributoItem(res.IBSUF), tributoItem(res.IBSMun)
	}
	return out, nil
}
