// Package whatsapp envia mensagens de texto (códigos de verificação) pelo WhatsApp. Em produção, por uma Evolution API própria
// (auto-hospedada, código aberto; veja evolution.go); em desenvolvimento, testes e CI, por um simulador em memória. Os números
// trafegam sempre em E.164 (+55...). A chave da Evolution vem do ambiente e nunca vai para o log nem para as mensagens de erro.
package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Mensagem é uma mensagem de WhatsApp a enviar. Para é um número E.164 válido (veja Normalizar).
type Mensagem struct {
	Para       string
	Texto      string
	Referencia string // rótulo curto para rastrear (nunca dado pessoal)
}

// Estado da conexão do número da plataforma com o WhatsApp.
type Estado struct {
	Conectado bool   // o número está pareado e pode enviar
	Situacao  string // "conectado", "conectando", "desconectado" ou "ausente" (a instância ainda não existe)
}

// QR é o pareamento pedido ao provedor: a imagem do QR code (data URL PNG) e o código de pareamento, quando houver.
type QR struct {
	Imagem string // data:image/png;base64,...
	Codigo string
}

// Provedor entrega mensagens de WhatsApp e informa se o número está conectado.
type Provedor interface {
	Nome() string
	Enviar(ctx context.Context, m Mensagem) (id string, err error)
	Estado(ctx context.Context) (Estado, error)
}

// Conexao é o que a tela de administração da plataforma usa para conectar, ler o QR code e desconectar o número.
type Conexao interface {
	Provedor
	Conectar(ctx context.Context) (QR, error)
	Desconectar(ctx context.Context) error
}

// Erro é a falha devolvida pelo provedor. Não carrega o corpo da resposta, a chave nem o número.
type Erro struct {
	Status int
	Op     string
	Causa  error // só um erro sem dado sensível (ex.: rede.ErrCorpoGrande), para errors.Is
}

func (e *Erro) Unwrap() error { return e.Causa }

// ErrMidiaGrande é o arquivo recebido acima do limite de quem o pede.
var ErrMidiaGrande = errors.New("whatsapp: arquivo grande demais")

func (e *Erro) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("whatsapp: falha de rede em %s", e.Op)
	}
	return fmt.Sprintf("whatsapp: o provedor recusou %s (HTTP %d)", e.Op, e.Status)
}

// Recusado diz se o provedor respondeu recusando o pedido (400 ou 404: número sem WhatsApp, instância sem aparelho), em vez de
// estar fora do ar: repetir do mesmo jeito não adianta.
func Recusado(err error) bool {
	var e *Erro
	return errors.As(err, &e) && (e.Status == 400 || e.Status == 404)
}

// ErrNumeroInvalido: o texto não é um celular brasileiro.
var ErrNumeroInvalido = errors.New("número de celular inválido")

// Normalizar converte um celular brasileiro digitado de qualquer jeito ("(71) 99999-1234", "71999991234", "+55 71 99999-1234",
// "5571999991234") para E.164 ("+5571999991234"). Só celulares do Brasil: DDD de 11 a 99 e o nono dígito. Outros países e
// números fixos são recusados (evita rotas internacionais caras e números que não recebem WhatsApp).
func Normalizar(entrada string) (string, error) { return normalizar(entrada, false) }

// NormalizarTelefone é o Normalizar que aceita também o fixo do Brasil (DDD + 8 dígitos, começando de 2 a 5):
// "(75) 3221-6181" vira "+557532216181". Não serve para enviar WhatsApp; serve para reconhecer um telefone e
// mascará-lo (SEG-24).
func NormalizarTelefone(entrada string) (string, error) { return normalizar(entrada, true) }

func normalizar(entrada string, fixo bool) (string, error) {
	var b strings.Builder
	temMais := false
	for i, r := range strings.TrimSpace(entrada) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0:
			temMais = true
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", ErrNumeroInvalido
		}
	}
	d := b.String()
	switch {
	case temMais && strings.HasPrefix(d, "55"):
		d = d[2:]
	case temMais:
		return "", ErrNumeroInvalido
	case len(d) == 13 && strings.HasPrefix(d, "55"):
		d = d[2:]
	case fixo && len(d) == 12 && strings.HasPrefix(d, "55"):
		d = d[2:]
	case len(d) == 12 && strings.HasPrefix(d, "055"): // não ocorre; mantém a regra explícita
		return "", ErrNumeroInvalido
	}
	d = strings.TrimPrefix(d, "0") // 0 de tronco: 071...
	celular := len(d) == 11 && d[2] == '9'
	fixoOK := fixo && len(d) == 10 && d[2] >= '2' && d[2] <= '5'
	if !celular && !fixoOK || d[0] == '0' {
		return "", ErrNumeroInvalido
	}
	if ddd := d[:2]; ddd < "11" || ddd > "99" {
		return "", ErrNumeroInvalido
	}
	return "+55" + d, nil
}

// Mascarar mostra só o DDD e os quatro últimos dígitos: "(71) •••••-1234"; o fixo (de NormalizarTelefone) sai
// "(75) ••••-6181". Número que não seja E.164 do Brasil vira "••••".
func Mascarar(e164 string) string {
	if !strings.HasPrefix(e164, "+55") || len(e164) != 13 && len(e164) != 14 {
		return "••••"
	}
	return "(" + e164[3:5] + ") " + strings.Repeat("•", len(e164)-9) + "-" + e164[len(e164)-4:]
}

// BaixadorMidia é opcional: o provedor que consegue baixar o áudio de uma mensagem recebida (CO-03/CO-04: nota de voz da equipe).
// O áudio fica só na memória, nunca em disco; acima de max bytes o download é recusado.
type BaixadorMidia interface {
	BaixarAudio(ctx context.Context, mensagemID string, max int) ([]byte, error)
}
