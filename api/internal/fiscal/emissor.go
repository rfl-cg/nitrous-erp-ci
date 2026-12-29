// Package fiscal define o contrato independente do transporte e da persistência.
// O chamador aplica permissões, isolamento, numeração e persistência antes do envio.
package fiscal

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type Ambiente int

const (
	Producao    Ambiente = 1
	Homologacao Ambiente = 2
)

// Emissor não repete automaticamente operações: um timeout exige consulta pela
// chave antes de reenviar. Rejeições fiscais são Retorno, falhas locais são error.
type Emissor interface {
	Autorizar(context.Context, Nota) (Retorno, error)
	Consultar(context.Context, string) (Retorno, error)
	Cancelar(context.Context, Evento) (Retorno, error)
	CartaCorrecao(context.Context, Evento) (Retorno, error)
	Inutilizar(context.Context, Inutilizacao) (Retorno, error)
	StatusServico(context.Context) (Retorno, error)
}

// Valores decimais usam ponto, sem separador de milhar; não use float64.
// O enquadramento e os cálculos tributários são responsabilidade do chamador.
type Nota struct {
	// Contingência SVC e offline exigem data e justificativa.
	DataContingencia                      time.Time
	JustificativaContingencia             string
	Modelo, Serie, Numero                 int
	Ambiente                              Ambiente
	UF, CodigoMunicipio, NaturezaOperacao string
	Emissao                               time.Time
	DataSaida                             time.Time // opcional; só NF-e (dhSaiEnt)
	NFeReferenciadas                      []string  // chaves de 44 dígitos (NFref/refNFe)
	// X-42 (NT 2025.002 e 2026.008): finNFe 5 e 6 ainda não saem pelas telas; só o suporte mínimo do XML e das validações.
	TipoNotaDebito, TipoNotaCredito                                           string     // tpNFDebito (01 a 08) e tpNFCredito (01 a 06), com finNFe 6 e 5
	CompraGov                                                                 *CompraGov // ide/gCompraGov
	PagamentosAntecipados                                                     []string   // ide/gPagAntecipado/refNFe: NF-e de antecipação abatidas (1 a 99 chaves)
	AutorizadosXML                                                            []string   // CPF ou CNPJ autorizados a baixar o XML (autXML); no máximo 10
	TipoEmissao, TipoOperacao, Destino, Finalidade, ConsumidorFinal, Presenca int
	CodigoNumerico                                                            string // oito dígitos; vazio gera cNF criptograficamente aleatório
	Emitente                                                                  Emitente
	Destinatario                                                              *Destinatario
	Retirada, Entrega                                                         *LocalNota  // X-39 (NT 2026.007): depois de dest; nulo = não gera o grupo
	Exportacao                                                                *Exportacao `json:",omitempty"` // grupo exporta (ZA); nulo = não gera
	Itens                                                                     []Item
	Totais                                                                    Totais
	Pagamentos                                                                []Pagamento
	Transporte                                                                Transporte
	InformacoesAdicionais, InformacoesFisco                                   string
	ResponsavelTecnico                                                        *ResponsavelTecnico
	IndIntermed                                                               *int                 // ide/indIntermed (NT 2020.006): 0 sem intermediador, 1 em site ou plataforma de terceiros; nil não informa
	Intermediador                                                             *Intermediador       // infIntermed: obrigatório com IndIntermed=1 e proibido sem ele
	VinculosPagamento                                                         []PagamentoVinculado // YC (gPgtoVinc, NT 2026.006): transações de pagamento iniciadas antes da nota; vazio = sem vínculo

	OrigensDFe map[string]OrigemDFe `json:"-"` // dados extraídos dos XMLs de origem disponíveis
}

// Exportacao é o grupo exporta (ZA01 a ZA04): UF, local de embarque ou de transposição de fronteira e, se houver, o de despacho.
type Exportacao struct{ UFSaida, LocalEmbarque, LocalDespacho string }

// Intermediador é o grupo infIntermed: quem intermediou a transação (marketplace, plataforma de delivery).
type Intermediador struct{ CNPJ, IDCadastro string }
type Endereco struct{ Logradouro, Numero, Complemento, Bairro, CodigoMunicipio, Municipio, UF, CEP, Telefone string }
type Emitente struct {
	CNPJ, IE, Nome, Fantasia string
	CRT                      int
	// RegimeIBSCBS é o emit/tpRegimeIBSCBS (NT 2026.005, C21a): 0 = não informa. Só sai a partir de InicioSimplesRTC (quem monta a nota decide).
	RegimeIBSCBS int
	// ExclusivoIBSCBS (X-41, NT 2026.007): contribuinte exclusivo de IBS/CBS sem inscrição estadual; o XML omite emit/IE e o ICMS.
	ExclusivoIBSCBS bool
	Endereco        Endereco
}
type Destinatario struct {
	Documento, Nome, IE, Email string
	IndicadorIE                int
	Endereco                   *Endereco
}
type DIFAL struct{ Base, BaseFCP, AliquotaDestino, AliquotaInterestadual, AliquotaFCP, ValorDestino, ValorFCP string }

// DFeReferenciado aponta para o documento original e, quando disponível, seu atributo det/@nItem.
type DFeReferenciado struct {
	ChaveAcesso string `json:"chave_acesso" xml:"chaveAcesso" doc:"Chave de acesso do documento de origem"`
	NItem       int    `json:"n_item,omitempty" xml:"nItem" required:"false" minimum:"1" maximum:"990" doc:"Número do item no XML de origem"`
}

type Item struct {
	DIFAL *DIFAL
	IS    *ImpostoSeletivo
	// Grupo det/imposto/IBSCBS (NT 2025.002); nulo = a nota não leva IBS/CBS neste item.
	IBSCBS *IBSCBS
	// AtividadeSN é o det/prod/cAtivSN (NT 2026.005, I17d): vazio = não informa. Só sai a partir de InicioSimplesRTC (quem monta a nota decide).
	AtividadeSN                                                                             string
	Codigo, EAN, Descricao, NCM, CEST, CFOP, Unidade, Quantidade, ValorUnitario, ValorTotal string
	Frete, Seguro, Desconto, OutrasDespesas                                                 string
	ICMS                                                                                    ICMS
	IPI                                                                                     *IPI
	IPIDevolvido                                                                            *IPIDevolvido

	PIS, COFINS Contribuicao

	ValorUnitarioLiquido string `json:",omitempty"` // vUnComLiq
	ValorTotalLiquido    string `json:",omitempty"` // vProdLiq

	DFeReferenciado *DFeReferenciado `json:",omitempty"`
}

// IBSCBS é o grupo det/imposto/IBSCBS (TTribNFe). Grupo nulo = só CST e cClassTrib (isenção, imunidade: sem grupo de valores).
// Alíquotas em pontos percentuais e valores em reais, como texto decimal; quem monta (ibscbs) já arredondou, o XML só formata.
type IBSCBS struct {
	CST, Classificacao string
	Grupo              *IBSCBSGrupo
	// TribSN é o gTribSN (NT 2026.005, UB115a a UB115g): composição do IBS e da CBS do Simples Nacional, a partir de 2027. Nulo = não informa.
	TribSN *TribSN
}

// TribSN é o gTribSN do item: gIBSSN (UB115b, ausente quando PIBSSN é vazio, como no CRT 2) e gCBSSN (UB115e, sempre). Alíquotas
// efetivas do PGDAS em pontos percentuais e valores em reais, já arredondados.
type TribSN struct {
	PIBSSN, VIBSSN string
	PCBSSN, VCBSSN string
}

// TribSNTotais é o IBSCBSTot/gTribSN (W59h): soma dos vIBSSN e vCBSSN dos itens (rejeições 1277 e 1284).
type TribSNTotais struct{ VIBSSN, VCBSSN string }

// IBSCBSGrupo é o gIBSCBS: base e os três tributos (IBS da UF, IBS do município e CBS).
type IBSCBSGrupo struct {
	Base          string
	IBSUF, IBSMun IBSCBSTributo
	CBS           IBSCBSTributo
	ValorIBS      string // vIBS = vIBSUF + vIBSMun
}

type IBSCBSTributo struct {
	Aliquota, Valor     string
	PRedAliq, PAliqEfet string // gRed, quando PRedAliq != ""
	PDif, VDif          string // gDif, quando PDif != ""
}

// IBSCBSTotais é o total/IBSCBSTot (TIBSCBSMonoTot), soma dos valores publicados dos itens.
type IBSCBSTotais struct {
	Base                               string
	DifIBSUF, IBSUF, DifIBSMun, IBSMun string
	IBS, DifCBS, CBS                   string
	// SemGIBSCBS: nenhum item tem gIBSCBS (Simples sem regime regular, CRT 1): o total leva só vBCIBSCBS (zero) e gTribSN, sem gIBS e gCBS.
	SemGIBSCBS bool
	TribSN     *TribSNTotais // W59h; nulo = não informa
}

type ICMS struct {
	Origem                                                                                                                                       int
	CST, CSOSN, ModalidadeBC, Base, Aliquota, Valor, Reducao, BaseSTRetida, ValorSTRetido, AliquotaST, ValorSubstituto, AliquotaCredito, Credito string
	// Substituição tributária (CST 10, 30 e 70; CSOSN 201, 202 e 203). Modalidade vazia = 4 (margem de valor agregado).
	ModalidadeBCST, MVA, ReducaoST, BaseST, ValorST                           string
	BaseFCP, AliquotaFCP, ValorFCP, ValorOperacao, Diferimento, ValorDiferido string
	// Previsto liga o grupo NB01 (ICMSPrevistoPagtoAntecip, NT 2026.008) no lugar de CST/CSOSN: só NF-e de débito por pagamento
	// antecipado (tpNFDebito 06) ou compra governamental com tpOperGov 4. ValorPrevisto (vICMSPrevisto, 13v2) aceita "0.00".
	Previsto      bool
	ValorPrevisto string
}

// CompraGov é o grupo ide/gCompraGov (TCompraGov, NT 2025.002): compra por ente governamental.
type CompraGov struct {
	TipoEnte      int      // tpEnteGov: 1 União, 2 Estados, 3 DF, 4 Municípios, 5 Consórcio Público, 6 Comitê Gestor do IBS
	Redutor       string   // pRedutor: percentual de redução de alíquota (0 a 999.9999)
	TipoOperacao  int      // tpOperGov: 1 a 4
	DFeAnteriores []string // refDFeAnt: obrigatório para tpOperGov 2 e 3 (uma chave no 2), vedado para 1 e 4
}

// ImpostoSeletivo representa os valores de IS para a conferência da nota.
type ImpostoSeletivo struct {
	Base, Aliquota, Valor                    string
	AliquotaEspecifica, QuantidadeTributavel string
}

type IPIDevolvido struct{ Percentual, Valor string }

type IPI struct{ CST, Enquadramento, Base, Aliquota, Valor string }
type Contribuicao struct{ CST, Base, Aliquota, Valor string }
type Totais struct {
	ProdutosLiquidos                                                                                                                                                                  string `json:",omitempty"` // vProdLiqTot
	BaseICMS, ICMS, ICMSDesonerado, FCP, BaseST, ST, FCPST, FCPSTRetido, Produtos, Frete, Seguro, Desconto, II, IPI, IPIDevolvido, PIS, COFINS, OutrasDespesas, Nota, Tributos, Troco string
	IBSCBS                                                                                                                                                                            *IBSCBSTotais         // nulo = sem IBSCBSTot
	IS                                                                                                                                                                                string                // vIS do ISTot; vazio = grupo ausente
	Retencoes                                                                                                                                                                         *RetencoesFederaisNFe `json:",omitempty"` // retTrib; nulo = grupo ausente
}
type Pagamento struct {
	Meio, Valor                              string
	Integracao                               int
	CNPJCredenciadora, Bandeira, Autorizacao string
}
type Transporte struct {
	ModalidadeFrete int
	Transportador   *Transportador
	Retencao        *RetencaoICMSTransporte // retTransp
	Veiculo         *VeiculoNFe             // veicTransp
	Reboques        []VeiculoNFe            // reboque, até MaxReboques
	Volume          *VolumeNFe              `json:",omitempty"` // vol; nulo = grupo ausente
}

// VolumeNFe é o grupo vol já no formato do esquema; campo vazio fica fora do XML.
type VolumeNFe struct{ Quantidade, Especie, Marca, Numeracao, PesoLiquido, PesoBruto string }
type Transportador struct{ Documento, Nome, IE, Endereco, Municipio, UF string }
type ResponsavelTecnico struct{ CNPJ, Contato, Email, Telefone string }
type Evento struct {
	Chave, CNPJ, Protocolo, Justificativa, Correcao, ChaveSubstituta string
	Sequencia                                                        int
	Data                                                             time.Time
	// X-37: eventos da NT 2026.006. Vinculo é a transação do 110300; ProtocoloEvento e TipoEventoAlvo apontam o evento que o 110001
	// cancela (a Sequencia do 110001 é a do evento cancelado, MOC P15).
	Vinculo         *PagamentoVinculado
	ProtocoloEvento string
	TipoEventoAlvo  string
}

// EmissorVinculo é o contrato dos eventos de vínculo de pagamento (X-37, NT 2026.006 v1.01 e NT 2025.002 RTC §8.13). Fica separado de
// Emissor para que os emissores que não o implementam sigam valendo; o serviço confere com uma asserção de tipo.
type EmissorVinculo interface {
	// VincularPagamento envia o evento 110300 (Evento.Vinculo e Evento.Protocolo da nota autorizada).
	VincularPagamento(context.Context, Evento) (Retorno, error)
	// CancelarVinculo envia o evento genérico 110001 para um 110300 já registrado (Evento.ProtocoloEvento, Evento.Sequencia do 110300).
	CancelarVinculo(context.Context, Evento) (Retorno, error)
}

type Inutilizacao struct {
	CNPJ, Justificativa                            string
	Ano, Modelo, Serie, NumeroInicial, NumeroFinal int
}
type Retorno struct {
	CStat                     int
	XMotivo, Chave, Protocolo string
	// Alertas são os avisos (cMsg/xMsg, até 5) que a SEFAZ anexa a uma autorização com alerta (cStat 120, NT 2026.002).
	Alertas       []string
	XMLAutorizado []byte
	XMLResposta   []byte
	Simulado      bool
}

// CStatAutorizado diz se o cStat do protocolo é de nota autorizada: 100 (autorizado), 120 (autorizado com alerta, NT 2026.002;
// a nota fica gravada na SEFAZ e vale como as demais) ou 150 (autorizado fora do prazo).
func CStatAutorizado(c int) bool { return c == 100 || c == 120 || c == 150 }

func (r Retorno) Autorizada() bool { return CStatAutorizado(r.CStat) }
func (r Retorno) Denegada() bool   { return r.CStat == 110 || r.CStat == 301 || r.CStat == 302 }

// MotivoAutorizada é o texto guardado na nota autorizada: o xMotivo e, quando a SEFAZ autorizou com alerta, os alertas dela
// («Alerta da SEFAZ: …»), para que o usuário os veja onde já vê o motivo da nota.
func (r Retorno) MotivoAutorizada() string {
	// Os alertas vêm antes da orientação: o motivo é cortado em 300/500 caracteres e o texto da SEFAZ não pode se perder.
	motivo := r.XMotivo
	if len(r.Alertas) > 0 {
		motivo += " Alerta da SEFAZ: " + strings.Join(r.Alertas, " | ")
	}
	if r.CStat == 120 {
		motivo = "Nota autorizada com alerta: " + motivo + ". Se o alerta for do destinatário, confira o cadastro do cliente com o contador."
	}
	return motivo
}

// MotivoComOrientacao preserva o motivo oficial e acrescenta a ação para rejeições cadastrais.
func (r Retorno) MotivoComOrientacao() string {
	var orientacao string
	switch r.CStat {
	case 209:
		orientacao = "Corrija a inscrição estadual (IE) nos dados fiscais da loja. Confira o número e o dígito verificador na SEFAZ da UF da loja."
	case 178:
		orientacao = "Confira o CNPJ da loja nos dados fiscais. Se estiver correto, confirme o cadastro do emitente na Receita Federal e o credenciamento na SEFAZ."
	case 179:
		orientacao = "Confirme a situação do CNPJ da loja na Receita Federal e solicite ao contador para regularizá-lo antes de emitir."
	case 180:
		orientacao = "Confira o CRT da loja com o contador e ajuste o regime tributário nos dados fiscais para corresponder ao cadastro da Receita Federal."
	case 181:
		orientacao = "Confira o CNPJ do destinatário no cadastro do cliente."
	case 182:
		orientacao = "Confirme se o CNPJ do cliente está ativo na Receita Federal e confira a situação da IE na SEFAZ."
	case 187:
		orientacao = "Confira o CNPJ da loja autora do evento nos dados fiscais e confirme seu cadastro na Receita Federal e na SEFAZ."
	case 170:
		orientacao = "Confirme a situação do CNPJ da loja autora do evento e solicite ao contador para regularizá-lo antes de repetir o evento."
	case 466:
		orientacao = "O vínculo de pagamento só pode ser enviado pelo emitente da nota; confira se a loja e o certificado são os do emitente."
	case 1273:
		orientacao = "Use um meio da tabela do Informe Técnico 2026.001 (boleto, Pix, TED, Pix automático ou TEF); cartão e dinheiro não entram no vínculo."
	case 1274:
		orientacao = "Confira o CNPJ do recebedor da transação (14 caracteres, com os dígitos verificadores) em Fiscal › Transações de pagamento."
	case 459:
		orientacao = "A SEFAZ não encontrou o evento a cancelar. Use «Conferir com a SEFAZ» no vínculo para atualizar a situação."
	case 460:
		orientacao = "O protocolo do evento difere do registrado na SEFAZ. Use «Conferir com a SEFAZ» para atualizar o vínculo."
	case 1113, 1178:
		orientacao = "O cancelamento de evento precisa ter o mesmo autor e o mesmo órgão do evento cancelado: use o mesmo certificado e a mesma loja do vínculo."
	default:
		orientacao = OrientacaoLocalCCC(r.CStat) // X-39: locais de retirada e entrega no CCC (NT 2026.007)
		if orientacao == "" {
			return r.XMotivo
		}
	}
	if r.XMotivo == "" {
		return orientacao
	}
	return orientacao + " Motivo da SEFAZ: " + r.XMotivo
}

func (r Retorno) Mensagem() string {
	if r.Autorizada() {
		if r.CStat == 120 {
			return r.MotivoAutorizada()
		}
		return "Nota autorizada: " + r.MotivoAutorizada()
	}
	if r.Denegada() {
		return "Uso da nota denegado: " + r.XMotivo
	}
	return fmt.Sprintf("SEFAZ %d: %s", r.CStat, r.MotivoComOrientacao())
}

// EmissorContingencia amplia o contrato sem exigir novos métodos de emissores existentes.
type EmissorContingencia interface {
	Emissor
	PrepararOffline(context.Context, Nota) (DocumentoContingencia, error)
}

// DocumentoContingencia ainda depende de autorização; nunca contém protocolo.
type DocumentoContingencia struct {
	Chave    string
	XML      []byte
	Simulado bool
}

// SVCParaUF segue a relação do Portal Nacional (consultada em 08/11/2026).
// A escolha não significa que a SEFAZ ativou a contingência para a UF.
func SVCParaUF(uf string) (string, int, error) {
	switch uf {
	case "AC", "AL", "AP", "CE", "DF", "ES", "MG", "PA", "PB", "PI", "RJ", "RN", "RO", "RR", "RS", "SC", "SE", "SP", "TO":
		return "SVC-AN", 6, nil
	case "AM", "BA", "GO", "MA", "MS", "MT", "PE", "PR":
		return "SVC-RS", 7, nil
	default:
		return "", 0, fmt.Errorf("UF inválida para SVC")
	}
}

// ValidarContingencia também é usado pelo simulado, sem dependência do adaptador.
func ValidarContingencia(n Nota) error {
	tp := n.TipoEmissao
	if tp == 0 || tp == 1 {
		return nil
	}
	if tp == 9 {
		if n.Modelo != 65 {
			return fmt.Errorf("contingência offline exige NFC-e")
		}
	} else {
		_, esperado, err := SVCParaUF(n.UF)
		if err != nil {
			return err
		}
		if n.Modelo != 55 || tp != esperado {
			return fmt.Errorf("tipo de emissão SVC incompatível com UF ou modelo")
		}
	}
	l := utf8.RuneCountInString(strings.TrimSpace(n.JustificativaContingencia))
	if n.DataContingencia.IsZero() || l < 15 || l > 256 {
		return fmt.Errorf("contingência exige data e justificativa de 15 a 256 caracteres")
	}
	return nil
}
