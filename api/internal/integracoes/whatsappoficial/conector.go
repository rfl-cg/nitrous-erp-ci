// Package whatsappoficial é o conector do WhatsApp OFICIAL (WhatsApp Business Cloud API, da Meta) na Central de integrações. Guarda,
// por empresa e cifrados no cofre da Central, o token de acesso, o segredo do aplicativo, o verify token do webhook e os ids do número e
// da conta (WABA); o envio e o recebimento são do motor de mensagens (platform/mensageria), que lê estas credenciais pela Central.
package whatsappoficial

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/whatsapp/graph"
)

// Provedor é o id do cartão no catálogo da Central (o mesmo do transporte).
const Provedor = graph.Provedor

// Nomes dos campos guardados (os mesmos que o motor de mensagens lê).
const (
	CampoToken         = "access_token"
	CampoAppSecret     = "app_secret"
	CampoVerifyToken   = "verify_token"
	CampoPhoneNumberID = "phone_number_id"
	CampoWABAID        = "waba_id"
)

// MinVerifyToken é o tamanho mínimo do verify token (ele protege a configuração do webhook contra quem adivinha o endereço).
const MinVerifyToken = 16

// Conector implementa integracoes.Conector (conexão por chaves).
type Conector struct{ cli *graph.Cliente }

var _ integracoes.Conector = (*Conector)(nil)

// Novo cria o conector sobre o cliente da Graph API (o endereço vem da configuração; nos testes, do falso).
func Novo(cli *graph.Cliente) *Conector { return &Conector{cli: cli} }

func (c *Conector) ID() string { return Provedor }

func (c *Conector) Campos() []integracoes.Campo {
	return []integracoes.Campo{
		{Nome: CampoPhoneNumberID, Rotulo: "ID do número de telefone", Obrigatorio: true, Ajuda: "Painel da Meta › WhatsApp › Configuração da API. É o «Phone number ID», só números."},
		{Nome: CampoWABAID, Rotulo: "ID da conta do WhatsApp Business (WABA)", Obrigatorio: true, Ajuda: "Mesma tela da Meta: «WhatsApp Business Account ID», só números. Serve para listar os modelos aprovados."},
		{Nome: CampoToken, Rotulo: "Token de acesso", Secreto: true, Obrigatorio: true, Ajuda: "Token permanente de um usuário do sistema, com as permissões whatsapp_business_messaging e whatsapp_business_management."},
		{Nome: CampoAppSecret, Rotulo: "Segredo do aplicativo (app secret)", Secreto: true, Obrigatorio: true, Ajuda: "Painel do aplicativo na Meta › Configurações › Básico. O Nitrous confere com ele a assinatura de cada aviso recebido."},
		{Nome: CampoVerifyToken, Rotulo: "Token de verificação do webhook", Secreto: true, Obrigatorio: true, Ajuda: "Texto secreto que você inventa (mínimo 16 caracteres) e cola igual no campo «Verify token» do webhook na Meta."},
	}
}

func (c *Conector) Iniciar(context.Context, integracoes.IniciarEntrada) (string, error) {
	return "", integracoes.ErrSemOAuth
}

func soDigitos(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return len(s) <= 30
}

// Testar confere a credencial na Meta: o número (e o token) e a lista de modelos (o WABA). Nada é enviado a ninguém.
func (c *Conector) Testar(ctx context.Context, cred integracoes.Credenciais, _ string) (integracoes.Teste, error) {
	cr := graph.Cred{Token: strings.TrimSpace(cred[CampoToken]), PhoneNumberID: strings.TrimSpace(cred[CampoPhoneNumberID]), WABAID: strings.TrimSpace(cred[CampoWABAID])}
	switch {
	case !soDigitos(cr.PhoneNumberID):
		return integracoes.Teste{}, errors.New("o ID do número de telefone tem só números")
	case !soDigitos(cr.WABAID):
		return integracoes.Teste{}, errors.New("o ID da conta (WABA) tem só números")
	case cr.Token == "":
		return integracoes.Teste{}, errors.New("informe o token de acesso")
	case strings.TrimSpace(cred[CampoAppSecret]) == "":
		return integracoes.Teste{}, errors.New("informe o segredo do aplicativo")
	case len(strings.TrimSpace(cred[CampoVerifyToken])) < MinVerifyToken:
		return integracoes.Teste{}, errors.New("o token de verificação precisa de pelo menos 16 caracteres")
	}
	if !c.cli.Disponivel() {
		return integracoes.Teste{}, errors.New("o WhatsApp oficial não está ligado neste servidor")
	}
	n, err := c.cli.Numero(ctx, cr)
	if err != nil {
		return integracoes.Teste{}, erroDaMeta(err)
	}
	if _, err := c.cli.Modelos(ctx, cr); err != nil {
		return integracoes.Teste{}, erroDaMeta(err)
	}
	apelido := strings.TrimSpace(n.NomeVerificado)
	if apelido == "" {
		apelido = strings.TrimSpace(n.NumeroExibicao)
	}
	return integracoes.Teste{ExtContaID: cr.PhoneNumberID, Apelido: apelido, Escopos: []string{"mensagens", "modelos"}}, nil
}

func erroDaMeta(err error) error {
	var e *graph.Erro
	if errors.As(err, &e) {
		return errors.New(e.Mensagem())
	}
	return errors.New("não consegui falar com a Meta agora")
}
