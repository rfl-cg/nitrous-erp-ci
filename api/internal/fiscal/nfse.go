package fiscal

import (
	"context"
	"fmt"
	"time"
)

// EmissorNFSe é independente de NF-e/NFC-e: NFS-e não usa cStat nem CC-e.
// O chamador controla tenant, permissões, numeração e persistência. Em timeout,
// consulte pelo IdDPS antes de reenviar; nenhum método faz retry automático.
type EmissorNFSe interface {
	Emitir(context.Context, DPS) (RetornoNFSe, error)
	Consultar(context.Context, string) (RetornoNFSe, error)
	ConsultarDPS(context.Context, string) (RetornoNFSe, error)
	Cancelar(context.Context, CancelamentoNFSe) (RetornoNFSe, error)
	Substituir(context.Context, DPS, SubstituicaoNFSe) (RetornoNFSe, error)
	BaixarXML(context.Context, string) ([]byte, error)
	BaixarDANFSe(context.Context, string) ([]byte, error)
}

type RegimeNFSe struct {
	// SimplesNacional: 1 não optante, 2 MEI, 3 ME/EPP.
	SimplesNacional int
	// Apuracao: 1 todos SN, 2 ISS fora SN, 3 todos fora SN; somente ME/EPP.
	Apuracao int
	// Especial: 0 nenhum, 1 cooperativa, 2 estimativa, 3 microempresa municipal,
	// 4 notário, 5 autônomo, 6 sociedade de profissionais, 9 outros.
	Especial int
}

type PessoaNFSe struct {
	Documento, InscricaoMunicipal, Nome, Telefone, Email string
	Endereco                                             *Endereco
}

type PrestadorNFSe struct {
	PessoaNFSe
	Regime RegimeNFSe
}

type ServicoNFSe struct {
	CodigoTributacaoNacional, CodigoTributacaoMunicipal, NBS string
	Descricao, MunicipioPrestacao                            string
	// InformacoesComplementares vira infoCompl/xInfComp (até 2000 caracteres): o que a loja e a nota querem ver na NFS-e.
	InformacoesComplementares string
	// Obra é o grupo serv/obra (construção civil); nil = a DPS sai sem ele.
	Obra *ObraNFSe
}

// ObraNFSe identifica a obra do serviço: exatamente um de CodigoObra (CNO/CEI), CIB ou Endereco.
type ObraNFSe struct {
	InscricaoImobiliaria, CodigoObra, CIB string
	Endereco                              *Endereco
}

// Valores decimais são textuais, sem cálculo ou arredondamento implícito.
type ValoresNFSe struct {
	Servicos, DescontoIncondicionado, DescontoCondicionado, DeducaoReducao string
	// Total aproximado de tributos: escolha uma das alternativas, explicitamente.
	NaoInformarTributos bool
	PercentualSimples   string
	TotaisTributos      *TotaisTributosNFSe
}

type TotaisTributosNFSe struct{ Federal, Estadual, Municipal string }

type ISSQNNFSe struct {
	// Tributacao: 1 tributável, 2 imune, 3 exportação, 4 não incidência.
	Tributacao int
	// Retencao: 1 não retido, 2 tomador. Intermediário exige suporte futuro.
	Retencao      int
	Aliquota      string
	TipoImunidade *int
	Suspensao     *SuspensaoISSNFSe
}

type SuspensaoISSNFSe struct {
	Tipo     int
	Processo string
}

type PISCOFINSNFSe struct {
	CST, Base, AliquotaPIS, AliquotaCOFINS, PIS, COFINS string
	TipoRetencao                                        *int
}

type TributosFederaisNFSe struct {
	PISCOFINS        *PISCOFINSNFSe
	CSLL, IRRF, INSS string // valores retidos; INSS vira vRetCP
}

type DPS struct {
	Ambiente             Ambiente
	Serie                int
	Numero               int64
	Emissao, Competencia time.Time
	MunicipioEmissao     string
	Prestador            PrestadorNFSe
	Tomador              *PessoaNFSe
	Servico              ServicoNFSe
	Valores              ValoresNFSe
	ISSQN                ISSQNNFSe
	Federais             TributosFederaisNFSe
	Substituicao         *SubstituicaoNFSe
	// Leiaute é a versão do XML: "" ou "1.01" (padrão) e "1.02", que só sai com a chave da loja (nfse102-56).
	Leiaute string
	// Grupo infDPS/IBSCBS (só o que o prestador informa; os valores de IBS/CBS vêm calculados pela Sefin). Nulo = sem o grupo.
	IBSCBS *IBSCBSDPS
}

type SubstituicaoNFSe struct{ Chave, Motivo, Justificativa string }
type CancelamentoNFSe struct {
	Chave, DocumentoAutor, Justificativa string
	Motivo                               int
	Data                                 time.Time
	Leiaute                              string // o da nota cancelada (ver DPS.Leiaute)
}

type ErroNFSe struct{ Codigo, Descricao, Complemento, Mensagem string }

type RetornoNFSe struct {
	IdDPS, Chave, IdEvento, MunicipioIncidencia string
	XML, XMLEvento                              []byte
	Erros, Alertas                              []ErroNFSe
	Simulado                                    bool
}

// Aceita indica documento devolvido, não presume a situação atual da nota.
// Uma consulta de XML não confirma ausência de eventos de cancelamento.
func (r RetornoNFSe) Aceita() bool {
	return len(r.Erros) == 0 && ((r.Chave != "" && len(r.XML) > 0) || (r.IdEvento != "" && len(r.XMLEvento) > 0))
}

func (r RetornoNFSe) Mensagem() string {
	if len(r.Erros) > 0 {
		erro := r.Erros[0]
		mensagem := erro.Descricao
		if mensagem == "" {
			mensagem = erro.Mensagem
		}
		if mensagem == "" {
			mensagem = "Requisição rejeitada pelo Sistema Nacional"
		}
		return fmt.Sprintf("NFS-e %s: %s", erro.Codigo, mensagem)
	}
	if r.Simulado {
		return "NFS-e simulada, sem validade fiscal"
	}
	if r.Aceita() {
		return "Documento NFS-e recebido pelo Sistema Nacional"
	}
	return "Consulta NFS-e concluída"
}

// IBSCBSDPS é o infDPS/IBSCBS (TCRTCInfoIBSCBS) do leiaute da NFS-e nacional. Os pacotes v1.01 de produção e de produção restrita
// têm o grupo com estruturas diferentes (ver nfse.GerarDPS). Só a classificação e o contexto da operação: o cálculo é da Sefin.
type IBSCBSDPS struct {
	FinalidadeConsumo  int    // indFinal: 0 não é consumidor final, 1 consumidor final
	IndicadorOperacao  string // cIndOp (6 dígitos, tabela rtc_indicador_operacao)
	IndicadorDestino   int    // indDest: 0 o destinatário é o tomador, 1 outro destinatário
	CST, Classificacao string
	TipoEnteGov        int // tpEnteGov (0 = não é compra governamental)
	// LiberadoProducao: a loja liberou o envio em produção (rtc-55). Sem isso o gerador recusa a DPS de produção com o grupo.
	LiberadoProducao bool
	// SemIndicador: só no leiaute 1.02, o CST não tem o grupo gIBSCBS (ind_gIBSCBS = 0) e a DPS vai sem cIndOp (rejeição E0859).
	SemIndicador bool
}
