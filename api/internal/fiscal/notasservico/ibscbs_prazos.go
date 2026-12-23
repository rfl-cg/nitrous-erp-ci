package notasservico

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
)

// rtc-55 · IBS/CBS na NFS-e em produção: quando o grupo vai na DPS e a partir de quando cada serviço é obrigado. Fontes (links e datas em
// docs/modulos/07d-ibs-cbs.md §9): Ato Conjunto RFB/CGIBS 4/2026 (30/07/2026), alterado pelo 7/2026 (11/11/2026), art. 1º, III e § 1º;
// Anexo I da NFS-e v1.01 de produção (09/02/2026), leiaute e regras E0187, E0234, E0850, E0903 e E0932.

const inicioGrupoNFSe = "2026-01-01" // E0850: antes desta competência o grupo não é aceito

const msgIBSCBSDesligado = "O envio do IBS/CBS da NFS-e em produção está desligado nesta loja: um administrador liga em Configurações da NFS-e. Ou volte a opção da loja para «nenhum» ou «informativo»."

// ibscbsNaProducao diz se a DPS de produção de uma loja que liberou o envio leva o grupo nesta competência (AAAA-MM-DD). Só o regime
// normal: o leiaute 1.01 não tem os campos do Simples (NT 009 §2.4) e a obrigação do MEI não foi confirmada; para eles a nota sai como
// antes, sem o grupo, em qualquer data.
func ibscbsNaProducao(regime, competencia string) bool {
	return regime == "normal" && competencia >= inicioGrupoNFSe
}

// cIndOp em que a Sefin exige o tomador (E0187) e o endereço dele (E0234).
var indOpExigeTomador = []string{"030102", "030103", "050102", "050103", "100101", "100102", "100201", "100301", "100302", "100401", "100501", "100502", "100601"}

// recusaTipoOperacao: nos subitens 25.05, 15.09, 17.12 e 10.05 a Sefin exige o tpOper (E0903), que a tela ainda não coleta.
func recusaTipoOperacao(codTributacao string) string {
	for _, p := range []string{"2505", "1509", "1712", "1005"} {
		if strings.HasPrefix(codTributacao, p) {
			return "IBS/CBS: para este serviço a Sefin exige o tipo de operação (tpOper, rejeição E0903), que o sistema ainda não preenche. Emita esta nota pelo Emissor Nacional."
		}
	}
	return ""
}

// cIndOp de operações com imóveis, em que a Sefin exige o grupo «imovel» fora dos subitens de construção civil (E0932).
var indOpImovel = []string{"020101", "020201", "020301"}

// recusaImovel: o sistema ainda não envia o grupo «imovel» (CIB ou endereço do imóvel).
func recusaImovel(codTributacao, indOp string) string {
	if slices.Contains(indOpImovel, indOp) && !slices.Contains(codigosConstrucao, codTributacao) {
		return "IBS/CBS: com o indicador de operação " + indOp + " a Sefin exige o grupo do imóvel (CIB ou endereço do imóvel, rejeição E0932), que o sistema ainda não envia. Emita esta nota pelo Emissor Nacional."
	}
	return ""
}

// recusaIBSCBSProducao é o que a Sefin recusaria no grupo e dá para conferir antes do envio; vazio = sem impedimento.
func recusaIBSCBSProducao(codTributacao, indOp string, tomador *fiscal.PessoaNFSe) string {
	if msg := recusaTipoOperacao(codTributacao); msg != "" {
		return msg
	}
	if msg := recusaImovel(codTributacao, indOp); msg != "" {
		return msg
	}
	if slices.Contains(indOpExigeTomador, indOp) && (tomador == nil || tomador.Endereco == nil) {
		return "IBS/CBS: com o indicador de operação " + indOp + " a Sefin exige o tomador com o endereço completo (rejeições E0187 e E0234)."
	}
	return ""
}

// inicioObrigatorio102: no 1.02 a Sefin rejeita a DPS sem o IBS/CBS a partir desta competência (E0855). O leiaute diz que para o
// optante do Simples o grupo só é obrigatório a partir de 2027.
const inicioObrigatorio102 = "2026-10-01"

// No Anexo I 1.02 a exigência do imóvel (E0932) alcança também 020202 e 020401, e a do endereço (E0239 e E0243, que substituem E0187
// e E0234) os cIndOp de bem móvel 010103 e 010106 (tabela «CÓDIGO_INDICADOR_OPERAÇÃO», local do fornecimento).
var (
	indOpImovel102       = append(slices.Clone(indOpImovel), "020202", "020401")
	indOpExigeTomador102 = append(slices.Clone(indOpExigeTomador), "010103", "010106")
)

// recusaImovel102 e recusaIBSCBS102 são as conferências do 1.02, nos dois ambientes. O tpOper só é exigido com tpEnteGov, que o
// sistema não envia.
func recusaImovel102(codTributacao, indOp string) string {
	if slices.Contains(indOpImovel102, indOp) && !slices.Contains(codigosConstrucao, codTributacao) {
		return "IBS/CBS: com o indicador de operação " + indOp + " a Sefin exige o grupo do imóvel (rejeição E0932), que o sistema ainda não envia. Emita esta nota pelo Emissor Nacional."
	}
	return ""
}

func recusaIBSCBS102(codTributacao, indOp string, tomador *fiscal.PessoaNFSe) string {
	if msg := recusaImovel102(codTributacao, indOp); msg != "" {
		return msg
	}
	if slices.Contains(indOpExigeTomador102, indOp) && (tomador == nil || tomador.Endereco == nil) {
		return "IBS/CBS: com o indicador de operação " + indOp + " a Sefin exige o tomador com o endereço completo (rejeições E0239 e E0243)."
	}
	return ""
}

// PrazoIBSCBS é uma data de início da obrigatoriedade do IBS/CBS na NFS-e. Só informação: nada liga sozinho.
type PrazoIBSCBS struct {
	Data     string `json:"data" doc:"Início da obrigatoriedade (AAAA-MM-DD)"`
	Servicos string `json:"servicos" doc:"A que serviços a data vale"`
}

const (
	fontePrazosIBSCBS = "Ato Conjunto RFB/CGIBS nº 4/2026, alterado pelo nº 7/2026. Serviços prestados ou intermediados por plataforma digital: 01/03/2027. Até 31/12/2026 a falta do IBS/CBS não faz a Sefin rejeitar a nota (aviso do CGNFS-e de 07/08/2026), mas a obrigação continua valendo."
	fonteSimples      = " Simples Nacional: o leiaute em vigor (1.01) não tem os campos do Simples (NT 009 §2.4; o XSD 1.02 de 08/12/2026 também não os traz), por isso o Nitrous não envia o grupo IBS/CBS na nota de produção, mesmo com a chave ligada. A obrigação começa em 01/01/2027 ou 01/03/2027, conforme o serviço; o envio será habilitado quando o leiaute oficial trouxer os campos."
	fonteMEI          = " MEI: a obrigação não foi confirmada em fonte oficial (as datas acima são as do Simples Nacional) e o Nitrous não envia o grupo IBS/CBS na nota de produção, mesmo com a chave ligada."
)

// prazosIBSCBS monta as datas que valem para os serviços da empresa (códigos de tributação nacional, 6 números) no regime da loja.
// Sem atividade cadastrada, mostra o quadro geral.
func prazosIBSCBS(regime string, codigos []string) []PrazoIBSCBS {
	simples := regime != "normal"
	// Alíneas do art. 1º, III: b e c (1.03, 1.05, 1.09 e 16.01), d (demais da LC 116) e e a h (o resto, códigos 99).
	dataLista, dataForaDaLista, dataEspeciais := "2026-10-01", "2027-01-01", "2027-03-01"
	if simples {
		dataLista = "2027-01-01"
	}
	grupos := map[string][]string{}
	for _, c := range codigos {
		if len(c) != 6 {
			continue
		}
		data, rotulo := dataLista, c[:2]+"."+c[2:4]
		switch {
		case strings.HasPrefix(c, "99"):
			data = dataForaDaLista
		case c[:4] == "0103" || c[:4] == "0105" || c[:4] == "0109" || c[:4] == "1601":
			data = dataEspeciais
		}
		rotulo = strings.TrimPrefix(rotulo, "0")
		if !slices.Contains(grupos[data], rotulo) {
			grupos[data] = append(grupos[data], rotulo)
		}
	}
	out := []PrazoIBSCBS{}
	if len(grupos) == 0 {
		if !simples {
			return []PrazoIBSCBS{
				{dataLista, "Serviços da lista da LC 116 sujeitos ao ISS (a maioria)"},
				{dataForaDaLista, "Locações, bens imateriais, condomínios e serviços fora da lista"},
				{dataEspeciais, "Subitens 1.03, 1.05, 1.09 e 16.01"},
			}
		}
		return []PrazoIBSCBS{
			{dataForaDaLista, "Serviços em geral, locações, bens imateriais e condomínios"},
			{dataEspeciais, "Subitens 1.03, 1.05, 1.09 e 16.01"},
		}
	}
	datas := make([]string, 0, len(grupos))
	for d := range grupos {
		datas = append(datas, d)
	}
	sort.Strings(datas)
	for _, d := range datas {
		sort.Strings(grupos[d])
		out = append(out, PrazoIBSCBS{d, "Serviços " + strings.Join(grupos[d], ", ")})
	}
	return out
}

// preencherPrazos completa a configuração devolvida com as datas e a fonte.
func preencherPrazos(ctx context.Context, tx pgx.Tx, c *ConfigNFSe) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT codigo_tributacao FROM nfse_atividades WHERE ativa AND codigo_tributacao <> '' ORDER BY 1`)
	if err != nil {
		return err
	}
	codigos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	c.IBSCBSPrazos = prazosIBSCBS(c.Regime, codigos)
	c.IBSCBSFonte = fontePrazosIBSCBS
	switch c.Regime {
	case "sn", "sn_excesso":
		c.IBSCBSFonte += fonteSimples
	case "mei":
		c.IBSCBSFonte += fonteMEI
	}
	return nil
}
