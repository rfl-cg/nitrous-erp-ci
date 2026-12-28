package notasservico

import (
	"context"
	"strconv"
	"strings"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/ibscbs"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// X-12b · escolha do cIndOp e do cClassTrib do IBS/CBS na NFS-e. O NBS decide quais combinações valem (rtc_classif_nbs_indop_lc); quando há
// mais de uma, o cIndOp depende da operação e alguém escolhe: a atividade de serviço guarda a escolha padrão e a nota pode trocá-la.

// OpcaoIBSCBS é uma combinação válida de cIndOp e cClassTrib para um NBS.
type OpcaoIBSCBS struct {
	IndicadorOperacao      string `json:"indicador_operacao" doc:"cIndOp: indicador da operação (6 números)"`
	TipoOperacao           string `json:"tipo_operacao" doc:"Descrição da operação"`
	LocalIncidencia        string `json:"local_incidencia" doc:"Onde o IBS/CBS incide nesta operação"`
	CST                    string `json:"cst" doc:"CST do IBS/CBS (3 números)"`
	Classificacao          string `json:"classificacao" doc:"cClassTrib (6 números)"`
	ClassificacaoDescricao string `json:"classificacao_descricao"`
}

// OpcoesIBSCBS é o que a tela e o MCP precisam para escolher: as combinações válidas do NBS na data.
type OpcoesIBSCBS struct {
	NBS                string        `json:"nbs"`
	Data               string        `json:"data" doc:"Data de referência (AAAA-MM-DD): as combinações mudam com a vigência"`
	Total              int           `json:"total"`
	EscolhaObrigatoria bool          `json:"escolha_obrigatoria" doc:"Verdadeiro quando há mais de uma combinação: sem escolha a emissão do IBS/CBS é recusada"`
	Opcoes             []OpcaoIBSCBS `json:"opcoes"`
}

// OpcoesIBSCBS lista as combinações cIndOp/cClassTrib válidas para o NBS (9 números) na data (padrão: hoje). Só leitura; HTTP e MCP chamam este service.
func (s *Service) OpcoesIBSCBS(ctx context.Context, nbs, data string) (OpcoesIBSCBS, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.ver|fiscal.nfse.ver|fiscal.nfse.criar|fiscal.nfse.editar"); err != nil {
		return OpcoesIBSCBS{}, err
	}
	f := apperr.Fields{}
	nbs, data = br.Digits(nbs), strings.TrimSpace(data)
	if !br.DigitosExatos(nbs, 9) {
		f.Add("nbs", "O código NBS tem 9 números.")
	}
	if data == "" {
		data = br.Hoje()
	} else {
		br.ParseDataMsg(f, "data", data, br.MsgDataCurta)
	}
	if err := f.Err(); err != nil {
		return OpcoesIBSCBS{}, err
	}
	ref, err := s.fiscal.ReferenciaRTC(ctx)
	if err != nil {
		return OpcoesIBSCBS{}, err
	}
	return opcoesDe(ref, nbs, data), nil
}

func opcoesDe(ref *ibscbs.Referencia, nbs, data string) OpcoesIBSCBS {
	out := OpcoesIBSCBS{NBS: nbs, Data: data, Opcoes: []OpcaoIBSCBS{}}
	for _, c := range ref.OpcoesNFSe(nbs, data) {
		out.Opcoes = append(out.Opcoes, OpcaoIBSCBS{IndicadorOperacao: c.IndicadorOperacao, TipoOperacao: c.TipoOperacao, LocalIncidencia: c.LocalIncidencia, CST: c.CST,
			Classificacao: c.Classificacao, ClassificacaoDescricao: c.ClassificacaoDescricao})
	}
	out.Total = len(out.Opcoes)
	out.EscolhaObrigatoria = out.Total > 1
	return out
}

// escolhaIBSCBS normaliza e valida a escolha (cIndOp e cClassTrib juntos, ou nenhum dos dois). Com NBS de 9 números ela precisa ser uma das
// combinações válidas do NBS na data. Devolve os dois códigos ou vazios.
func (s *Service) escolhaIBSCBS(ctx context.Context, f apperr.Fields, nbs, data, indOp, classTrib string) (string, string, error) {
	indOp, classTrib = br.Digits(indOp), br.Digits(classTrib)
	if indOp == "" && classTrib == "" {
		return "", "", nil
	}
	if !br.DigitosExatos(indOp, 6) {
		f.Add("ibscbs_ind_op", "O cIndOp tem 6 números: escolha a operação na lista.")
	}
	if !br.DigitosExatos(classTrib, 6) {
		f.Add("ibscbs_class_trib", "O cClassTrib tem 6 números: escolha a classificação na lista.")
	}
	if !br.DigitosExatos(indOp, 6) || !br.DigitosExatos(classTrib, 6) {
		return "", "", nil
	}
	if !br.DigitosExatos(nbs, 9) {
		f.Add("ibscbs_class_trib", "Informe o NBS (9 números) para escolher o cIndOp e o cClassTrib do IBS/CBS.")
		return "", "", nil
	}
	ref, err := s.fiscal.ReferenciaRTC(ctx)
	if err != nil {
		return "", "", err
	}
	if _, err := ref.ValidarEscolhaNFSe(nbs, data, indOp, classTrib); err != nil {
		f.Add("ibscbs_class_trib", "IBS/CBS: "+err.Error()+".")
		return "", "", nil
	}
	return indOp, classTrib, nil
}

// msgISServico é o motivo do bloqueio de um serviço cujo NBS tem Imposto Seletivo (REG-NI-006): o cálculo do IS ainda não existe.
func msgISServico(nbs string) string {
	return "REG-NI-006 Imposto Seletivo não implementado: o NBS " + nbs + " está sujeito ao Imposto Seletivo e o cálculo do IS ainda não existe; a nota não pode ser emitida com IBS/CBS sem ele."
}

// avisoEscolhaIBSCBS é o aviso da nota (trava o botão Emitir) quando a loja envia IBS/CBS e o NBS tem Imposto Seletivo (a partir de 2027),
// várias combinações sem escolha ou, em produção liberada, um grupo que o sistema ainda não envia.
func (s *Service) avisoEscolhaIBSCBS(ctx context.Context, n NotaServico, cfg ConfigNFSe) []string {
	v102 := cfg.leiaute(n.Ambiente) == nfse.Versao102
	data := n.Competencia
	if data == "" {
		data = br.DataEm(n.Emissao)
	}
	inicio := inicioObrigatorio102
	if cfg.Regime != "normal" {
		inicio = inicioObrigatorio102Simples
	}
	envia := cfg.enviaIBSCBS(n.Ambiente)
	if v102 && !envia && data >= inicio {
		chave := "«IBS/CBS na NFS-e de produção»"
		if n.Ambiente == int(fiscal.Homologacao) {
			chave = "«IBS/CBS na NFS-e de homologação», que não altera a produção (a chave «IBS/CBS na NFS-e de produção» vale para as duas),"
		}
		msg := "IBS/CBS: no leiaute 1.02 a Sefin rejeita a nota sem ele nesta competência (E0855). Em Configurar a NFS-e, ative a chave " + chave + " e informe o NBS do serviço"
		if n.Substitui == nil { // a substituta segue o leiaute da original
			msg += ", ou desative o leiaute 1.02 para emitir no 1.01"
		}
		return []string{msg}
	}
	if !envia || !br.DigitosExatos(n.NBS, 9) {
		return nil
	}
	ref, err := s.fiscal.ReferenciaRTC(ctx)
	if err != nil {
		return nil
	}
	producao := n.Ambiente == int(fiscal.Producao) && cfg.IBSCBSProducao
	if producao {
		if !ibscbsNaProducao(cfg.Regime, data) {
			return nil // a nota sai sem o grupo: nada a escolher
		}
		if msg := recusaTipoOperacao(n.CodigoTributacao); msg != "" && !v102 {
			return []string{msg}
		}
	}
	if ref.ImpostoSeletivoNBS(n.NBS, data) {
		return []string{"IBS/CBS: " + msgISServico(n.NBS)}
	}
	indOp := n.IBSCBSIndOp
	if indOp == "" || n.IBSCBSClassTrib == "" {
		o := ref.OpcoesNFSe(n.NBS, data)
		if len(o) > 1 {
			return []string{"IBS/CBS: o NBS " + n.NBS + " tem " + strconv.Itoa(len(o)) + " combinações de cIndOp e cClassTrib; escolha a operação na atividade de serviço ou na nota"}
		}
		if len(o) == 1 {
			indOp = o[0].IndicadorOperacao
		}
	}
	var msg string
	switch {
	case v102:
		// CST sem tributação vai sem cIndOp, e sem ele não há o que exigir.
		for _, o := range ref.OpcoesNFSe(n.NBS, data) {
			if o.IndicadorOperacao == indOp && ref.TemGrupoValores(o.CST, data) {
				msg = recusaImovel(indOpImovel102, n.CodigoTributacao, indOp)
				break
			}
		}
	case producao:
		msg = recusaImovel(indOpImovel, n.CodigoTributacao, indOp)
	}
	if msg != "" {
		return []string{msg}
	}
	return nil
}
