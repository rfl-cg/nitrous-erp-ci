package mail

import (
	"encoding/base64"
	"errors"
	"mime"
	netmail "net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// agora e novoID ficam em variáveis só para o teste do cabeçalho fixar a data e o Message-ID.
var (
	agora  = time.Now
	novoID = uuid.NewString
)

// dominioDe é o trecho depois do último «@» do endereço (sem «@», o próprio texto).
func dominioDe(endereco string) string {
	return endereco[strings.LastIndexByte(endereco, '@')+1:]
}

// cabecalho monta os campos comuns do cabeçalho (From, To, Subject, Date, Message-ID, MIME-Version e, quando houver,
// Reply-To) para o SMTP da plataforma e o SMTP próprio da empresa. Confere o destinatário e o Reply-To com
// netmail.ParseAddress (sem quebra de linha) e o domínio do Message-ID; dominio vazio usa o domínio do remetente.
// Devolve também o destinatário já conferido.
func cabecalho(de netmail.Address, para, replyTo, assunto, dominio string) ([]string, *netmail.Address, error) {
	destino, err := netmail.ParseAddress(para)
	if err != nil || strings.ContainsAny(para, "\r\n") {
		return nil, nil, errors.New("destinatário do e-mail inválido")
	}
	if dominio == "" {
		dominio = dominioDe(de.Address)
	}
	if !dominioMensagem.MatchString(dominio) {
		return nil, nil, errors.New("domínio do Message-ID inválido")
	}
	h := []string{
		"From: " + de.String(),
		"To: " + destino.String(),
		"Subject: " + assuntoCodificado(assunto),
		"Date: " + agora().Format(time.RFC1123Z),
		"Message-ID: <" + novoID() + "@" + dominio + ">",
		"MIME-Version: 1.0",
	}
	if replyTo != "" {
		resposta, err := netmail.ParseAddress(replyTo)
		if err != nil || strings.ContainsAny(replyTo, "\r\n") {
			return nil, nil, errors.New("Reply-To do e-mail inválido")
		}
		replyTo = resposta.Address
		if resposta.Name != "" {
			replyTo = resposta.String()
		}
		h = append(h, "Reply-To: "+replyTo)
	}
	return h, destino, nil
}

// assuntoCodificado é o assunto em palavras codificadas quando há acento. Um trecho sem espaço maior que a linha (não há onde
// dobrar) vai inteiro em palavras codificadas curtas.
func assuntoCodificado(assunto string) string {
	v := mime.QEncoding.Encode("utf-8", assunto)
	for _, trecho := range strings.Split(v, " ") {
		if len(trecho) < maxLinha-10 {
			continue
		}
		var palavras []string // aqui só há ASCII (com acento, as palavras já saem curtas): cortar por byte é seguro
		for ; len(assunto) > 45; assunto = assunto[45:] {
			palavras = append(palavras, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(assunto[:45]))+"?=")
		}
		return strings.Join(append(palavras, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(assunto))+"?="), " ")
	}
	return v
}

var idDeMensagem = regexp.MustCompile(`^[^\s<>@]{1,400}@[^\s<>@]{1,255}$`)

// IDDeMensagemValido diz se o identificador (sem «<>») pode ir num cabeçalho.
func IDDeMensagemValido(id string) bool { return idDeMensagem.MatchString(id) }

// Remetente monta «Nome <endereco>» para Msg.De, com o nome citado quando preciso.
func Remetente(nome, endereco string) string {
	return (&netmail.Address{Name: semQuebra(nome), Address: semQuebra(endereco)}).String()
}

// complementar aplica ao cabeçalho os campos do e-mail da empresa (cópias, Message-ID escolhido, In-Reply-To e References), todos
// conferidos: um valor com quebra de linha ou fora do formato reprova o envio. Devolve os endereços em cópia, já conferidos.
func complementar(h []string, m Msg) ([]string, []string, error) {
	ids := func(v []string) (string, error) {
		out := make([]string, len(v))
		for i, id := range v {
			if !idDeMensagem.MatchString(id) {
				return "", errors.New("identificador de mensagem inválido")
			}
			out[i] = "<" + id + ">"
		}
		return strings.Join(out, " "), nil
	}
	var copias, visiveis []string
	for _, c := range m.Cc {
		e, err := netmail.ParseAddress(c)
		if err != nil || strings.ContainsAny(c, "\r\n") {
			return nil, nil, errors.New("endereço em cópia inválido")
		}
		copias, visiveis = append(copias, e.Address), append(visiveis, e.String())
	}
	if len(visiveis) > 0 {
		h = append(h, "Cc: "+strings.Join(visiveis, ", "))
	}
	if m.MessageID != "" {
		v, err := ids([]string{m.MessageID})
		if err != nil {
			return nil, nil, err
		}
		for i := range h {
			if strings.HasPrefix(h[i], "Message-ID: ") {
				h[i] = "Message-ID: " + v
			}
		}
	}
	if m.InReplyTo != "" {
		v, err := ids([]string{m.InReplyTo})
		if err != nil {
			return nil, nil, err
		}
		h = append(h, "In-Reply-To: "+v)
	}
	if len(m.Referencias) > 0 {
		v, err := ids(m.Referencias)
		if err != nil {
			return nil, nil, err
		}
		h = append(h, "References: "+strings.ReplaceAll(v, " ", "\r\n "))
	}
	return h, copias, nil
}

// CabecalhoConta confere o remetente (a conta conectada do Gmail ou do Outlook, CON-09), o destinatário e o Reply-To e monta o
// cabeçalho comum (o mesmo do SMTP da plataforma e do da empresa: mesmas regras de endereço e de quebra de linha). Devolve também o
// destinatário e o Reply-To (nil sem ele) já conferidos, para a API que os recebe em campos próprios (Graph).
func CabecalhoConta(de, nome string, m Msg) (cab []string, para, responder *netmail.Address, err error) {
	if strings.ContainsAny(de+nome, "\r\n") {
		return nil, nil, nil, errors.New("endereço inválido na mensagem")
	}
	d, err := netmail.ParseAddress(de)
	if err != nil {
		return nil, nil, nil, errors.New("a conta conectada não tem um e-mail válido; conecte novamente")
	}
	c := Config{De: d.Address, Nome: nome}
	if cab, para, err = cabecalho(c.remetente(), m.Para, m.ReplyTo, m.Assunto, c.dominioMensagem()); err != nil {
		return nil, nil, nil, err
	}
	if m.ReplyTo != "" {
		responder, err = netmail.ParseAddress(m.ReplyTo)
	}
	return cab, para, responder, err
}

// MontarConta monta a mensagem completa (RFC 5322) sobre o cabeçalho de CabecalhoConta, com a mesma estrutura do SMTP da empresa:
// texto e HTML, imagens embutidas e anexos.
func MontarConta(cab []string, m Msg) []byte {
	m.comAlternativa = true
	return []byte(montar(cab, m))
}
