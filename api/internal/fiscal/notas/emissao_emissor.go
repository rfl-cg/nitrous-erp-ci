package notas

import (
	"context"
	"crypto/x509"
	"fmt"
	"nitrous/api/internal/platform/br"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/mail"
)

// FabricaEmissor monta o emissor a partir da configuração pronta do motor (certificado, UF, ambiente, modelo e CSC).
// O padrão é sefaz.Novo; os testes trocam por um cliente apontado para um servidor SEFAZ falso.
type FabricaEmissor func(sefaz.Config) (fiscal.Emissor, error)

// ConfigEmissao define como o Nitrous emite. Zero = emissão real pelo motor próprio.
type ConfigEmissao struct {
	// Simulado usa o emissor simulado: nada vai à SEFAZ e toda nota sai marcada "sem valor fiscal". Só para testes e demonstração.
	Simulado bool
	// DiretorioSchemas (opcional: sobrepõe o pacote XSD embutido) e XMLLint são do motor (validação XSD obrigatória antes de transmitir).
	DiretorioSchemas    string
	XMLLint             string
	NFCeQRVersaoTravada int // 0 usa a configuração da loja; 2 ou 3 força a versão
	Fabrica             FabricaEmissor
	Mail                mail.Sender
	AppURL              string
	// PrazoCancelamento é o prazo para cancelar uma nota autorizada. Zero usa o prazo padrão. A NFC-e da BA tem prazo fixo.
	PrazoCancelamento time.Duration
	// IntervaloAdocao é a espera mínima entre duas tentativas de «Adotar» da mesma nota (a distribuição por chave da SEFAZ recusa
	// consultas repetidas). Zero = 1 minuto; negativo desliga (testes).
	IntervaloAdocao time.Duration
	// Agora (só testes) é o relógio da data de emissão: o rascunho sem data e o envio. Nil = o relógio do servidor.
	Agora func() time.Time
	// URLsMDFe e RaizesMDFe apontam o MDF-e para outros endereços HTTPS (servidor falso nos testes). Zero usa a SVRS de homologação.
	URLsMDFe   map[string]string
	RaizesMDFe *x509.CertPool
}

// ConfigurarEmissao é chamada na montagem do app (e pelos testes, antes das requisições).
func (s *Service) ConfigurarEmissao(c ConfigEmissao) { s.emi.Store(&c) }

func (s *Service) configEmissao() ConfigEmissao {
	if c := s.emi.Load(); c != nil {
		return *c
	}
	return ConfigEmissao{}
}

// ConfiguracaoEmissao é a configuração em uso (os testes trocam só o relógio sem perder o resto).
func (s *Service) ConfiguracaoEmissao() ConfigEmissao { return s.configEmissao() }

// Agora é o relógio da emissão para os outros services fiscais decidirem regras por data (fora do real só nos testes).
func (s *Service) Agora() time.Time { return s.agoraDaEmissao() }

// agoraDaEmissao é o instante que vira a data de emissão da nota.
func (s *Service) agoraDaEmissao() time.Time {
	if f := s.configEmissao().Agora; f != nil {
		return f()
	}
	return time.Now()
}

// emissorDaLoja devolve o emissor da loja para o modelo e o ambiente. Em modo real abre o A1 do cofre (só em memória).
func (s *Service) emissorDaLoja(ctx context.Context, tx pgx.Tx, cfg FiscalConfig, modelo int, ambiente int) (fiscal.Emissor, error) {
	return s.emissorDaNota(ctx, tx, cfg, modelo, ambiente, 1)
}

// emissorDaNota é o emissor do autorizador da forma de emissão: a NF-e do servidor reserva (6 e 7) é enviada, consultada e
// cancelada nele (NT 2013.007, §04); as demais, na SEFAZ de origem.
func (s *Service) emissorDaNota(ctx context.Context, tx pgx.Tx, cfg FiscalConfig, modelo int, ambiente int, forma int) (fiscal.Emissor, error) {
	if ctx.Value(contextoHomologacao{}) == true {
		if ambiente != 2 {
			return nil, apperr.Conflict("O roteiro de homologação recusa emissor de Produção (tpAmb=1).")
		}
		if err := somenteHomologacao(cfg); err != nil {
			return nil, err
		}
	}
	c := s.configEmissao()
	if c.Simulado {
		em := emissorSimulado{
			perderEnvioNormal:    strings.Contains(cfg.RazaoSocial, "SIMULAR ENVIO PERDIDO"),
			confirmarEnvioNormal: strings.Contains(cfg.RazaoSocial, "SIMULAR ENVIO CONFIRMADO"),
			indisponivel:         strings.Contains(cfg.RazaoSocial, "SIMULAR INDISPONIBILIDADE"),
			rejeitarOffline:      strings.Contains(cfg.RazaoSocial, "SIMULAR REJEICAO OFFLINE"),
			rejeitarHomologacao:  strings.Contains(cfg.RazaoSocial, "SIMULAR REJEICAO HOMOLOGACAO"),
		}
		if ehSVC(forma) {
			// O servidor reserva é outro autorizador: a queda simulada é só a da SEFAZ da UF.
			em.perderEnvioNormal, em.indisponivel = false, false
			em.svcInativo = strings.Contains(cfg.RazaoSocial, "SIMULAR SVC INATIVO")
			em.svcSemResposta = strings.Contains(cfg.RazaoSocial, "SIMULAR SVC SEM RESPOSTA")
		}
		// As opções por loja vêm da razão social; o estado das ciências é do service e atravessa as chamadas.
		return &destinatarioSimulado{emissorSimulado: em, estado: s.ciencias}, nil
	}
	if s.cofre == nil {
		e := apperr.InvalidMsg("O servidor ainda não tem a chave de criptografia dos certificados (NITROUS_FISCAL_KEY). Avise o administrador.").(*apperr.Error)
		e.Code = CodigoSemChaveFiscal
		return nil, e
	}
	cert, err := s.CertificadoDaLoja(ctx, tx, cfg.LojaID)
	if err != nil {
		if _, ok := apperr.As(err); ok {
			return nil, err
		}
		return nil, apperr.InvalidMsg("O certificado digital da loja não pôde ser aberto: " + err.Error() + ".")
	}
	sc := sefaz.Config{DiretorioSchemas: c.DiretorioSchemas, ExecutavelXMLLint: c.XMLLint, UF: cfg.UF, Ambiente: fiscal.Ambiente(ambiente), Modelo: modelo, Certificado: cert, ExclusivoIBSCBS: cfg.PerfilEmissor == PerfilExclusivoIBSCBS}
	sc.Contingencia = nomeSVC(forma)
	if modelo == NFCe {
		if sc.NFCe, err = s.configNFCeDaLoja(ctx, tx, cfg, ambiente); err != nil {
			return nil, err
		}
	}
	var em fiscal.Emissor
	if c.Fabrica != nil {
		em, err = c.Fabrica(sc)
	} else {
		em, err = sefaz.Novo(sc)
	}
	if err != nil {
		return nil, apperr.InvalidMsg("Não foi possível preparar a emissão: " + err.Error() + ".")
	}
	return em, nil
}

// configNFCeDaLoja abre o CSC da loja somente para emissão com QR v2.
func (s *Service) configNFCeDaLoja(ctx context.Context, tx pgx.Tx, cfg FiscalConfig, ambiente int) (sefaz.ConfigNFCe, error) {
	if cfg.versaoQRDaLoja(ambiente, s.configEmissao().NFCeQRVersaoTravada) == 3 {
		return sefaz.ConfigNFCe{QRVersao3: true}, nil
	}
	return s.configNFCeV2(ctx, tx, cfg, ambiente)
}

// configNFCeV2 guarda o CSC aberto apenas em memória, fora de logs e respostas.
func (s *Service) configNFCeV2(ctx context.Context, tx pgx.Tx, cfg FiscalConfig, ambiente int) (sefaz.ConfigNFCe, error) {
	token, cif, err := lerCredencialCSC(ctx, tx, cfg.LojaID, ambiente)
	if err != nil {
		return sefaz.ConfigNFCe{}, err
	}
	id, _ := strconv.Atoi(token)
	if id < 1 || len(cif) == 0 {
		return sefaz.ConfigNFCe{}, apperr.InvalidMsg("Informe o ID do token e o CSC da NFC-e em Fiscal › Impostos e certificado › Configurações, ou altere o QR Code de " + nomeAmbienteNFCe(ambiente) + " para a versão 3.")
	}
	csc, err := s.cofre.Decifrar(cif, contextoSegredo(ctx, cfg.LojaID, "csc"))
	if err != nil {
		return sefaz.ConfigNFCe{}, apperr.InvalidMsg("Não foi possível abrir o CSC salvo. Informe-o novamente em Fiscal › Impostos e certificado › Configurações.")
	}
	return sefaz.ConfigNFCe{IDToken: id, CSC: string(csc)}, nil
}

// emissorSimulado reaproveita fiscal.Simulado, mas passa a nota pelo mesmo gerador de XML do motor (para que a simulação
// barre o que o motor barraria) e devolve um XML de aparência autorizada, sem assinatura e marcado como simulação.
// Nomes mágicos no destinatário provocam rejeição, denegação ou autorização com alerta, para testar as telas sem a SEFAZ.
type emissorSimulado struct {
	fiscal.Simulado
	perderEnvioNormal    bool
	confirmarEnvioNormal bool
	indisponivel         bool
	rejeitarOffline      bool
	rejeitarHomologacao  bool
	svcInativo           bool
	svcSemResposta       bool // o envio ao servidor reserva não tem retorno (para o reenvio)
}

const textoSimulacao = "SIMULAÇÃO — sem valor fiscal"

func (e emissorSimulado) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.Retorno{}, err
	}
	if e.perderEnvioNormal && n.Modelo == NFCe && n.TipoEmissao == 1 {
		return fiscal.Retorno{}, fmt.Errorf("timeout aguardando a SEFAZ (simulada)")
	}
	if e.indisponivel {
		return fiscal.Retorno{}, fmt.Errorf("SEFAZ indisponivel (simulada)")
	}
	if e.svcSemResposta {
		return fiscal.Retorno{}, fmt.Errorf("timeout aguardando o servidor reserva (simulado)")
	}
	if e.rejeitarHomologacao && ctx.Value(contextoHomologacao{}) == true {
		return fiscal.Retorno{CStat: 778, XMotivo: "Rejeição simulada do roteiro de homologação", Simulado: true}, nil
	}
	if e.rejeitarOffline && n.TipoEmissao == 9 {
		return fiscal.Retorno{CStat: 778, XMotivo: "Rejeicao simulada da contingencia", Simulado: true}, nil
	}
	for _, it := range n.Itens {
		if it.NCM == "00000000" {
			return fiscal.Retorno{CStat: 778, XMotivo: "NCM inexistente no conteudo do documento (simulada)", Simulado: true}, nil
		}
	}
	xml, chave, err := sefaz.GerarXML(n)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	if d := n.Destinatario; d != nil {
		nome := strings.ToUpper(d.Nome)
		switch {
		case strings.Contains(nome, "SIMULAR REJEICAO DESCONHECIDA"):
			// FIS-02: cStat 225 (falha no schema do lote, MOC) fica fora do catálogo de explicações: a nota mostra só o texto original.
			// Não é 999: o motor trata o 999 como resposta incerta (respostaIncerta) e deixa a nota aguardando confirmação.
			return fiscal.Retorno{CStat: 225, XMotivo: "Rejeição: Falha no Schema XML do lote de NFe (simulada)", Simulado: true}, nil
		case strings.Contains(nome, "SIMULAR REJEICAO"):
			return fiscal.Retorno{CStat: 778, XMotivo: "Rejeição: Informado NCM inexistente (simulada)", Simulado: true}, nil
		case strings.Contains(nome, "SIMULAR DENEGACAO"):
			return fiscal.Retorno{CStat: 302, XMotivo: "Uso Denegado: Irregularidade fiscal do destinatário (simulada)", Simulado: true}, nil
		case strings.Contains(nome, "SIMULAR FALHA"):
			return fiscal.Retorno{}, fmt.Errorf("falha de comunicação com SEFAZ; consulte a chave antes de reenviar (simulada)")
		}
	}
	// «SIMULAR ALERTA» no destinatário: autorização com alerta (cStat 120, NT 2026.002), com os avisos no protocolo.
	cstat, alertas := 100, []string(nil)
	if d := n.Destinatario; d != nil && strings.Contains(strings.ToUpper(d.Nome), "SIMULAR ALERTA") {
		cstat, alertas = 120, []string{"Destinatário com pendência cadastral na UF (simulada)", "Confira a inscrição estadual do destinatário (simulada)"}
	}
	msgs := ""
	for i, a := range alertas {
		msgs += `<cMsg>` + strconv.Itoa(3001+i) + `</cMsg><xMsg>` + a + `</xMsg>`
	}
	prot := fmt.Sprintf("SIMULADO-%07d", n.Numero)
	supl := ""
	if n.Modelo == 65 {
		supl = `<infNFeSupl><qrCode>https://simulado.nitrous.test/nfce/qrcode?p=` + chave + `</qrCode><urlChave>https://simulado.nitrous.test/nfce/consulta</urlChave></infNFeSupl>`
	}
	corpo := strings.TrimPrefix(string(xml), `<?xml version="1.0" encoding="UTF-8"?>`)
	corpo = strings.TrimSpace(corpo)
	if supl != "" {
		corpo = strings.Replace(corpo, "</NFe>", supl+"</NFe>", 1)
	}
	proc := `<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">` + corpo +
		`<protNFe versao="4.00"><infProt><tpAmb>` + strconv.Itoa(int(n.Ambiente)) + `</tpAmb><chNFe>` + chave + `</chNFe><dhRecbto>` + time.Now().Format(time.RFC3339) +
		`</dhRecbto><nProt>` + prot + `</nProt><cStat>` + strconv.Itoa(cstat) + `</cStat><xMotivo>` + textoSimulacao + `</xMotivo>` + msgs + `</infProt></protNFe></nfeProc>`
	return fiscal.Retorno{CStat: cstat, XMotivo: textoSimulacao, Chave: chave, Protocolo: prot, Alertas: alertas, XMLAutorizado: []byte(proc), Simulado: true}, nil
}

func (e emissorSimulado) Cancelar(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	r, err := e.Simulado.Cancelar(ctx, v)
	r.Protocolo = fmt.Sprintf("SIMULADO-C%06d", v.Sequencia)
	return r, err
}

func (e emissorSimulado) CartaCorrecao(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	r, err := e.Simulado.CartaCorrecao(ctx, v)
	r.Protocolo = fmt.Sprintf("SIMULADO-E%06d", v.Sequencia)
	return r, err
}

// VincularPagamento e CancelarVinculo (X-37): protocolos simulados distintos por tipo e sequência.
func (e emissorSimulado) VincularPagamento(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	r, err := e.Simulado.VincularPagamento(ctx, v)
	r.Protocolo = fmt.Sprintf("SIMULADO-V%06d", v.Sequencia)
	return r, err
}

func (e emissorSimulado) CancelarVinculo(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	r, err := e.Simulado.CancelarVinculo(ctx, v)
	r.Protocolo = fmt.Sprintf("SIMULADO-X%06d", v.Sequencia)
	return r, err
}

func (e emissorSimulado) Inutilizar(ctx context.Context, v fiscal.Inutilizacao) (fiscal.Retorno, error) {
	r, err := e.Simulado.Inutilizar(ctx, v)
	r.Protocolo = fmt.Sprintf("SIMULADO-I%d", v.NumeroInicial)
	return r, err
}

// Consultar confirma a chave simulada no roteiro de homologação ou na conciliação de um envio normal simulado.
func (e emissorSimulado) Consultar(ctx context.Context, chave string) (fiscal.Retorno, error) {
	if len(chave) == 44 && (ctx.Value(contextoHomologacao{}) == true ||
		(e.confirmarEnvioNormal && chave[20:22] == "65" && chave[34] == '1')) {
		n, _ := strconv.Atoi(chave[25:34])
		return fiscal.Retorno{CStat: 100, XMotivo: textoSimulacao, Chave: chave, Protocolo: fmt.Sprintf("SIMULADO-%07d", n), Simulado: true}, ctx.Err()
	}
	return fiscal.Retorno{CStat: 217, XMotivo: "Rejeição: NF-e não consta na base de dados da SEFAZ (simulada)", Chave: chave, Simulado: true}, ctx.Err()
}

// fusoUF devolve o fuso da UF: o dhEmi precisa sair com o deslocamento do estado do emitente.
func fusoUF(uf string) *time.Location {
	nome := "America/Sao_Paulo"
	switch uf {
	case "AC":
		nome = "America/Rio_Branco"
	case "AM", "RR", "RO":
		nome = "America/Manaus"
	case "MT":
		nome = "America/Cuiaba"
	case "MS":
		nome = "America/Campo_Grande"
	}
	if l, err := time.LoadLocation(nome); err == nil {
		return l
	}
	off := -3
	switch nome {
	case "America/Rio_Branco":
		off = -5
	case "America/Manaus", "America/Cuiaba", "America/Campo_Grande":
		off = -4
	}
	return time.FixedZone(nome, off*3600)
}

type prazoEvento struct {
	modelo, evento int
}

const (
	eventoCancelamentoNormal       = 110111
	eventoCancelamentoSubstituicao = 110112
)

// A chave registra a UF autorizadora da nota, mesmo se o cadastro da loja mudar.
var prazosCancelamentoPorUF = map[string]map[prazoEvento]time.Duration{
	br.CodigoUF("BA"): { // RICMS-BA, arts. 92 e 107-H.
		{NFe, eventoCancelamentoNormal}:  24 * time.Hour,
		{NFCe, eventoCancelamentoNormal}: 30 * time.Minute,
	},
}

func (s *Service) prazoCancelamento(modelo int, chave string) time.Duration {
	return s.prazoEventoCancelamento(modelo, eventoCancelamentoNormal, chave)
}

func (s *Service) prazoEventoCancelamento(modelo, evento int, chave string) time.Duration {
	if evento == eventoCancelamentoSubstituicao {
		return 168 * time.Hour
	}
	var prazoUF time.Duration
	if len(chave) == 44 {
		prazoUF = prazosCancelamentoPorUF[chave[:2]][prazoEvento{modelo, evento}]
	}
	if modelo == NFCe && prazoUF > 0 {
		return prazoUF
	}
	if p := s.configEmissao().PrazoCancelamento; p > 0 {
		return p
	}
	if prazoUF > 0 {
		return prazoUF
	}
	return 24 * time.Hour
}

// PrazoCancelamento é o prazo de cancelamento normal de uma nota autorizada (a mesma regra da emissão, usada em nota.PrazoCancelar);
// a camada «Fiscal» da Agenda (AG-09b) consulta aqui em vez de recontar.
func (s *Service) PrazoCancelamento(modelo int, chave string) time.Duration {
	return s.prazoCancelamento(modelo, chave)
}

func novoID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// tempoEnvio é quanto um envio à SEFAZ pode durar antes de o bloqueio da nota ser considerado vencido (processo caído).
const tempoEnvio = 3 * time.Minute

func (s *Service) linkDanfe(token string) string {
	base := strings.TrimRight(s.configEmissao().AppURL, "/")
	if base == "" || token == "" {
		return ""
	}
	return base + "/nfe/danfe/" + token
}

func (e emissorSimulado) StatusServico(ctx context.Context) (fiscal.Retorno, error) {
	if e.indisponivel {
		return fiscal.Retorno{}, fmt.Errorf("SEFAZ indisponivel (simulada)")
	}
	if e.svcInativo {
		return fiscal.Retorno{CStat: 114, XMotivo: "SVC desabilitada pela SEFAZ de Origem (simulada)", Simulado: true}, ctx.Err()
	}
	return e.Simulado.StatusServico(ctx)
}
func (e emissorSimulado) PrepararOffline(ctx context.Context, n fiscal.Nota) (fiscal.DocumentoContingencia, error) {
	if err := fiscal.ValidarContingencia(n); err != nil {
		return fiscal.DocumentoContingencia{}, err
	}
	b, k, err := sefaz.GerarXML(n)
	if err != nil {
		return fiscal.DocumentoContingencia{}, err
	}
	b = []byte(strings.Replace(string(b), "</NFe>", `<infNFeSupl><qrCode>https://simulado.nitrous.test/nfce/qrcode?p=`+k+`|2|2</qrCode></infNFeSupl></NFe>`, 1))
	return fiscal.DocumentoContingencia{Chave: k, XML: b, Simulado: true}, ctx.Err()
}
