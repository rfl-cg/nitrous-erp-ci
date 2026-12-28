// Package mensageria é a base do envio por WhatsApp e Telegram (V-04), na mesma forma de platform/mail: uma interface de
// provedor trocável, um provedor falso para desenvolvimento e testes, a configuração do canal por empresa (credenciais
// cifradas no cofre), uma fila de saída (outbox) com tentativas, espera crescente e caixa dos mortos, o consentimento por
// contato (LGPD) e o limite de envio por empresa.
//
// Esta base NÃO fala com nenhum serviço real. Os adaptadores reais entram nas tarefas CH (whatsmeow para o WhatsApp dos
// clientes e bot do Telegram para a equipe); até lá os provedores «whatsmeow» e «telegram_bot» existem só como esqueleto
// (veja adaptadores.go) e o canal que os usa não liga. Plano e decisões: docs/modulos/mensageria.md.
package mensageria

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// Tipos de canal (o aplicativo de mensagem).
const (
	CanalWhatsApp = "whatsapp"
	CanalTelegram = "telegram"
)

// Provedores conhecidos (quem de fato entrega).
const (
	ProvedorFake        = "fake"
	ProvedorEvolution   = "evolution"  // CH: WhatsApp pela Evolution API, uma instância (um número) por empresa
	ProvedorMetaCloud   = "meta_cloud" // WhatsApp OFICIAL (Meta, Cloud API): as credenciais ficam na Central de integrações (meta.go)
	ProvedorWhatsmeow   = "whatsmeow"
	ProvedorTelegramBot = "telegram_bot"
)

// Tipos de mensagem.
const (
	TipoTexto     = "texto"
	TipoDocumento = "documento"
	TipoImagem    = "imagem"
)

// Finalidade diz a quem a mensagem vai: «cliente» exige consentimento do contato; «equipe» (avisos internos) não.
const (
	FinalidadeCliente = "cliente"
	FinalidadeEquipe  = "equipe"
	// FinalidadeResposta é a resposta a quem escreveu primeiro: não exige opt-in (o contato puxou a conversa), mas só vale
	// dentro de 24 h da última mensagem dele e nunca para quem revogou o consentimento depois. O modelo aprovado do WhatsApp oficial
	// enfileirado como resposta sai mesmo que a janela feche antes do envio.
	FinalidadeResposta = "resposta"
)

// Estados da mensagem na fila.
const (
	EstadoPendente     = "pendente"
	EstadoEmAndamento  = "em_andamento"
	EstadoEnviada      = "enviada"
	EstadoEntregue     = "entregue"
	EstadoLida         = "lida"
	EstadoMorta        = "morta" // caixa dos mortos: acabaram as tentativas ou o erro era definitivo
	EstadoBloqueada    = "bloqueada"
	MotivoSemConsent   = "sem consentimento do contato"
	MotivoCanalInativo = "canal desativado"
	MotivoSemJanela    = "a janela de 24 h da conversa já encerrou"
	// MotivoForaJanelaOficial: no WhatsApp oficial, fora da janela de 24 h só modelo aprovado sai (o texto livre não).
	MotivoForaJanelaOficial = "fora da janela de 24 h do WhatsApp oficial: só um modelo aprovado pode ser enviado"
	MotivoRevogado          = "o contato pediu para não receber mensagens"
	// MotivoPrazo e MotivoSilencio encerram o aviso com hora marcada (Entrada.ExpiraEm), que não se adia.
	MotivoPrazo    = "o prazo do aviso expirou antes do envio"
	MotivoSilencio = "horário de silêncio do canal: o aviso tem hora marcada e não é adiado"
	// MotivoSemPendencia encerra o aviso cujo assunto se resolveu antes do envio (ConferirNoEnvio).
	MotivoSemPendencia = "a solicitação já foi decidida ou venceu"
	// MotivoLimite: a mensagem sigilosa não espera a vez (o texto não fica guardado).
	MotivoLimite = "o limite de envio do canal foi atingido"
)

// Mensagem é o que o provedor recebe para enviar.
type Mensagem struct {
	Tipo        string // texto, documento ou imagem
	Destino     string // contato já normalizado (NormalizarContato)
	Texto       string // corpo, ou legenda quando há arquivo
	ArquivoRef  string // chave no armazenamento; o adaptador real resolve os bytes
	ArquivoNome string
	ArquivoTipo string // tipo MIME
	// Chave é a chave de idempotência da fila. O adaptador DEVE deduplicar por ela (guardar as chaves já enviadas, ou
	// repassá-la ao provedor): se o processo cair depois de o provedor aceitar e antes de a fila gravar o resultado, a
	// mensagem volta a ser enviada com a mesma Chave, e só a deduplicação do adaptador evita a mensagem repetida.
	Chave string
	// PossivelDuplicata: a tentativa anterior chegou a chamar o provedor e não gravou o resultado (queda do processo).
	// O adaptador confere a Chave antes de enviar; se já enviou, devolve o Resultado da primeira vez sem enviar de novo.
	PossivelDuplicata bool
	// Botoes são botões embutidos na mensagem (Telegram: inline keyboard). Cada linha é uma fileira de botões.
	Botoes [][]Botao
	// Modelo (WhatsApp oficial): mensagem de modelo aprovado pela Meta, que vale também fora da janela de 24 h. nil = texto livre ou arquivo.
	Modelo *ModeloEnvio
}

// ModeloEnvio é um modelo aprovado a enviar, com as variáveis do corpo na ordem ({{1}}, {{2}}…).
type ModeloEnvio struct {
	Nome      string   `json:"nome"`
	Idioma    string   `json:"idioma"`
	Variaveis []string `json:"variaveis"`
}

// Botao é um botão da mensagem: Texto aparece na tela e Dados voltam ao servidor quando a pessoa toca (callback do Telegram,
// até 64 bytes; quem enfileira assina). URL, quando preenchida, abre um link no lugar de devolver Dados.
type Botao struct {
	Texto string `json:"texto"`
	Dados string `json:"dados,omitempty"`
	URL   string `json:"url,omitempty"`
}

// Conta é o canal da empresa, com as credenciais já decifradas, só durante o envio.
type Conta struct {
	Tipo        string
	Remetente   string
	Instancia   string // CH: instância do número da empresa no provedor (gerada pelo servidor)
	Credenciais map[string]string
}

// Resultado do envio aceito pelo provedor.
type Resultado struct {
	IDExterno string // id da mensagem no provedor; os retornos de status chegam com ele
}

// Provedor entrega as mensagens de um tipo de canal. Os adaptadores reais (whatsmeow, Telegram) implementam esta interface.
type Provedor interface {
	// Nome é o identificador gravado em msg_canais.provedor.
	Nome() string
	// Tipos devolve os tipos de canal que o provedor atende.
	Tipos() []string
	// Disponivel diz se o provedor está implementado. Esqueletos devolvem false e não podem ser ligados.
	Disponivel() bool
	// Enviar entrega uma mensagem. É OBRIGATÓRIO deduplicar por Mensagem.Chave (veja o campo). Devolva ErroPermanente quando repetir não adianta (contato inexistente, conta
	// banida); qualquer outro erro é tratado como passageiro e volta para a fila com espera crescente.
	Enviar(ctx context.Context, c Conta, m Mensagem) (Resultado, error)
}

// ErroPermanente leva a mensagem direto para a caixa dos mortos, sem novas tentativas.
type ErroPermanente struct{ Err error }

func (e ErroPermanente) Error() string { return e.Err.Error() }
func (e ErroPermanente) Unwrap() error { return e.Err }

// ErroProvedor é o erro com a parte segura para guardar e mostrar: Codigo (curto, sem espaços, ex.: numero_sem_whatsapp)
// e Seguro (frase curta sem número, token ou resposta do provedor). Só estes dois vão para a coluna erro da fila; o
// detalhe de Err vai apenas para o log, com telefones e tokens mascarados. Erro comum vira «falha_no_envio».
type ErroProvedor struct {
	Codigo, Seguro string
	Err            error
}

func (e ErroProvedor) Error() string {
	if e.Err != nil {
		return e.Codigo + ": " + e.Err.Error()
	}
	return e.Codigo + ": " + e.Seguro
}
func (e ErroProvedor) Unwrap() error { return e.Err }

// Falha monta um ErroProvedor.
func Falha(codigo, seguro string, causa error) error {
	return ErroProvedor{Codigo: codigo, Seguro: seguro, Err: causa}
}

var (
	reDigitos = regexp.MustCompile(`\d{6,}`)
	reToken   = regexp.MustCompile(`[A-Za-z0-9_:\-]{24,}`)
)

// Mascarar tira de um texto de log os números longos (telefones, ids) e os trechos que parecem token.
func Mascarar(s string) string {
	s = reToken.ReplaceAllString(s, "***")
	return reDigitos.ReplaceAllString(s, "***")
}

// ErroSeguro devolve «codigo: texto curto» para a coluna erro. Não inclui nada que venha do provedor além do que o
// adaptador marcou como seguro.
func ErroSeguro(err error) string {
	var ep ErroProvedor
	codigo, detalhe := "falha_no_envio", "o provedor não confirmou o envio"
	if errors.As(err, &ep) {
		if ep.Codigo != "" {
			codigo = ep.Codigo
		}
		if ep.Seguro != "" {
			detalhe = Mascarar(ep.Seguro)
		}
	}
	s := codigo + ": " + detalhe
	s = texto.LimitarBytes(s, 160)
	return s
}

// Permanente marca o erro como definitivo.
func Permanente(err error) error { return ErroPermanente{Err: err} }

// ErrNaoImplementado é o erro dos esqueletos de provedor.
var ErrNaoImplementado = errors.New("provedor de mensagens ainda não implementado")

// Status é o retorno do provedor sobre uma mensagem já enviada.
type Status string

const (
	StatusEntregue Status = "entregue"
	StatusLida     Status = "lida"
	StatusFalhou   Status = "falhou"
)

// Espera é o tempo até a próxima tentativa depois da falha de número tentativa (1 = a primeira): 30 s, 1 min, 2 min, 4 min…
// no máximo 1 h. Os testes trocam esta função para não esperar.
var Espera = func(tentativa int) time.Duration {
	if tentativa < 1 {
		tentativa = 1
	}
	d := 30 * time.Second << min(tentativa-1, 10)
	return min(d, time.Hour)
}

// NormalizarContato deixa o contato no formato guardado: WhatsApp só com dígitos e o 55 do Brasil quando vier só com DDD;
// Telegram é o id numérico do chat (ou @usuário) sem espaços.
func NormalizarContato(canal, s string) (string, error) {
	s = strings.TrimSpace(s)
	switch canal {
	case CanalWhatsApp:
		d := br.Digits(s)
		if len(d) == 10 || len(d) == 11 {
			d = "55" + d
		}
		if len(d) < 12 || len(d) > 15 {
			return "", fmt.Errorf("telefone inválido: informe DDD e número")
		}
		return d, nil
	case CanalTelegram:
		s = strings.ReplaceAll(s, " ", "")
		if s == "" || len(s) > 64 {
			return "", fmt.Errorf("contato do Telegram inválido")
		}
		return s, nil
	}
	return "", fmt.Errorf("canal %q desconhecido", canal)
}

func canalValido(c string) bool { return c == CanalWhatsApp || c == CanalTelegram }
