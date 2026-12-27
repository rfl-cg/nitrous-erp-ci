package mail

import (
	"errors"
	"mime"
	netmail "net/mail"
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
		"Subject: " + mime.QEncoding.Encode("utf-8", assunto),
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
