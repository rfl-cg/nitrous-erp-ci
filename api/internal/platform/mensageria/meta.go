package mensageria

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"nitrous/api/internal/platform/whatsapp/graph"
)

// WhatsApp OFICIAL (Meta, Cloud API): segundo transporte do WhatsApp, o provedor «meta_cloud». É só um provedor a mais do motor de
// mensagens: a fila, as tentativas, o consentimento, os limites, a caixa de conversas e a IA são os de sempre. As credenciais (token,
// ids, segredo do aplicativo e verify token) ficam cifradas na Central de integrações, não no canal: Service.Credenciais as entrega
// já abertas, e só dentro de uma chamada.
//
// Regras da Meta que o motor aplica: texto livre e arquivo só dentro de 24 h da última mensagem do cliente (janela de serviço);
// fora dela, só modelo aprovado. O custo vem da categoria de cada mensagem (service, utility, marketing, authentication), guardada na fila.

// Campos das credenciais que este provedor lê (iguais aos do conector da Central, integracoes/whatsappoficial).
const (
	credToken         = "access_token"
	credAppSecret     = "app_secret"
	credVerifyToken   = "verify_token"
	credPhoneNumberID = "phone_number_id"
	credWABAID        = "waba_id"
)

// ErroSemConexao: a empresa não tem a conta do WhatsApp oficial conectada na Central de integrações.
var ErroSemConexao = errors.New("a conta do WhatsApp oficial não está conectada na Central de integrações")

func credDe(cred map[string]string) (graph.Cred, bool) {
	c := graph.Cred{Token: cred[credToken], PhoneNumberID: cred[credPhoneNumberID], WABAID: cred[credWABAID]}
	return c, c.Token != "" && c.PhoneNumberID != ""
}

// MetaCloud entrega o WhatsApp de cada empresa pela API oficial da Meta. Um número por empresa (o da conexão dela na Central).
type MetaCloud struct {
	Cliente *graph.Cliente
	// Arquivos devolve os bytes de uma chave do armazenamento (documentos).
	Arquivos func(ctx context.Context, ref string) ([]byte, error)

	memoriaEnvios
}

func (*MetaCloud) Nome() string       { return ProvedorMetaCloud }
func (*MetaCloud) Tipos() []string    { return []string{CanalWhatsApp} }
func (p *MetaCloud) Disponivel() bool { return p.Cliente.Disponivel() }

// traduz a falha da Meta: recusa do cliente (token, número sem WhatsApp, fora da janela, modelo) não adianta repetir; rede e 5xx voltam à fila.
func traduzirMeta(err error) error {
	var e *graph.Erro
	if !errors.As(err, &e) {
		return Falha("provedor_fora_do_ar", "o servidor da Meta não respondeu", err)
	}
	var codigo string
	switch {
	case e.ForaDaJanela():
		codigo = "fora_da_janela"
	case e.TokenInvalido():
		codigo = "token_invalido"
	case e.Definitivo():
		codigo = "recusado_pela_meta"
	default:
		return Falha("provedor_fora_do_ar", e.Mensagem(), err)
	}
	return Permanente(Falha(codigo, e.Mensagem(), err))
}

func (p *MetaCloud) subir(ctx context.Context, cr graph.Cred, m Mensagem) (string, error) {
	if p.Arquivos == nil {
		return "", Permanente(Falha("sem_armazenamento", "o arquivo não está disponível", errors.New("sem armazenamento")))
	}
	dados, err := p.Arquivos(ctx, m.ArquivoRef)
	if err != nil {
		return "", Falha("arquivo_ilegivel", "não foi possível ler o arquivo para enviar", err)
	}
	if len(dados) == 0 || len(dados) > maxDocumento {
		return "", Permanente(Falha("arquivo_invalido", "o arquivo está vazio ou grande demais", fmt.Errorf("%d bytes", len(dados))))
	}
	id, err := p.Cliente.SubirMidia(ctx, cr, m.ArquivoNome, m.ArquivoTipo, dados)
	if err != nil {
		return "", traduzirMeta(err)
	}
	return id, nil
}

func (p *MetaCloud) Enviar(ctx context.Context, c Conta, m Mensagem) (Resultado, error) {
	if id, ja := p.jaEnviada(m.Chave); ja { // deduplicação por Chave (obrigatória)
		return Resultado{IDExterno: id}, nil
	}
	cr, ok := credDe(c.Credenciais)
	if !ok {
		return Resultado{}, Permanente(Falha("sem_credenciais", "a conta do WhatsApp oficial não está conectada", ErroSemConexao))
	}
	var id string
	var err error
	switch {
	case m.Modelo != nil:
		mod := graph.ModeloAEnviar{Nome: m.Modelo.Nome, Idioma: m.Modelo.Idioma, Variaveis: m.Modelo.Variaveis}
		if m.ArquivoRef != "" { // modelo com cabeçalho de documento: o PDF do pedido ou do boleto
			mid, e := p.subir(ctx, cr, m)
			if e != nil {
				return Resultado{}, e
			}
			mod.Documento = &graph.Documento{MidiaID: mid, Nome: m.ArquivoNome}
		}
		id, err = p.Cliente.EnviarModelo(ctx, cr, m.Destino, mod)
	case m.Tipo == TipoTexto:
		id, err = p.Cliente.EnviarTexto(ctx, cr, m.Destino, m.Texto)
	case m.Tipo == TipoDocumento || m.Tipo == TipoImagem:
		mid, e := p.subir(ctx, cr, m)
		if e != nil {
			return Resultado{}, e
		}
		if m.Tipo == TipoImagem {
			id, err = p.Cliente.EnviarImagem(ctx, cr, m.Destino, mid, m.Texto)
		} else {
			id, err = p.Cliente.EnviarDocumento(ctx, cr, m.Destino, graph.Documento{MidiaID: mid, Nome: m.ArquivoNome, Legenda: m.Texto})
		}
	default:
		return Resultado{}, Permanente(fmt.Errorf("tipo de mensagem %q não suportado", m.Tipo))
	}
	if err != nil {
		return Resultado{}, traduzirMeta(err)
	}
	p.lembrar(m.Chave, id)
	return Resultado{IDExterno: id}, nil
}

// ModelosDe lista os modelos de mensagem da conta da empresa na Meta (o Service os mostra e valida o envio).
func (p *MetaCloud) ModelosDe(ctx context.Context, c Conta) ([]graph.ModeloMeta, error) {
	cr, ok := credDe(c.Credenciais)
	if !ok || cr.WABAID == "" {
		return nil, ErroSemConexao
	}
	lista, err := p.Cliente.Modelos(ctx, cr)
	if err != nil {
		return nil, traduzirMeta(err)
	}
	return lista, nil
}

// provedorModelos é o que o Service pede ao provedor oficial; o MetaCloud o implementa.
type provedorModelos interface {
	ModelosDe(ctx context.Context, c Conta) ([]graph.ModeloMeta, error)
}

// contatoBR devolve o número do WhatsApp (wa_id) no formato guardado nas conversas. A Meta ainda entrega alguns celulares do Brasil sem
// o nono dígito (55 + DDD + 8 dígitos): sem acertar, o cliente teria duas conversas.
func contatoBR(waID string) string {
	d := strings.TrimPrefix(strings.TrimSpace(waID), "+")
	if len(d) == 12 && strings.HasPrefix(d, "55") && d[4] >= '6' && d[4] <= '9' {
		return d[:4] + "9" + d[4:]
	}
	return d
}

// BaixarMidia (L5) baixa o arquivo de uma mensagem recebida; ref é o id da mídia na Meta.
func (p *MetaCloud) BaixarMidia(ctx context.Context, c Conta, ref string, max int) ([]byte, error) {
	cr, ok := credDe(c.Credenciais)
	if !ok {
		return nil, errors.New("sem credenciais da Meta")
	}
	return p.Cliente.BaixarMidia(ctx, cr, ref, max)
}
