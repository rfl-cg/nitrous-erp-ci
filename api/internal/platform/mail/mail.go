// Package mail envia e-mails por SMTP (Mailpit no ambiente de desenvolvimento).
package mail

import (
	"cmp"
	"context"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"html"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	htmlparse "golang.org/x/net/html"
	"nitrous/api/internal/platform/texto"
)

// Anexo é um arquivo enviado junto com a mensagem (por exemplo, o XML de uma nota fiscal).
type Anexo struct {
	ContentID string // imagem incorporada ao HTML; vazio para anexos comuns.
	Nome      string
	Tipo      string // tipo MIME; vazio = application/octet-stream
	Dados     []byte
}

type Msg struct {
	LojaID  uuid.UUID // loja do documento; quando vazia, usa a loja ativa.
	HTML    string    // opcional: apresentação com marca da empresa; Corpo continua disponível ao chamador.
	Para    string
	Assunto string
	Corpo   string // texto puro
	ReplyTo string
	Anexos  []Anexo
	Aviso   bool // opta pelo descadastro de avisos no SMTP da plataforma.
	// Os campos abaixo são do e-mail da empresa (CD-35) e só o SMTP da plataforma os usa; vazios, o envio é o de sempre.
	De             string   // outro remetente do mesmo domínio («Nome <endereco>»); quem chama só aceita da lista de endereços
	Cc             []string // cópias, um endereço por item
	MessageID      string   // sem «<>»; vazio = gerado
	InReplyTo      string   // sem «<>»
	Referencias    []string // sem «<>»
	comAlternativa bool
}

type Sender interface {
	Enviar(ctx context.Context, m Msg) error
	Ativo() bool
}

// SMTP envia sem autenticação quando usuário está vazio (Mailpit).
type SMTP struct {
	Addr, De, Usuario, Senha string
	ReplyTo, DominioMensagem string
	STARTTLS                 bool
	Raizes                   *x509.CertPool
	Descadastro              func(string) string
	RegistrarEntrega         func(context.Context)
	consultarSupressao       func(context.Context, string, bool) error
}

func (s SMTP) Ativo() bool { return s.Addr != "" }

// Invalido diz se o destinatário está num domínio «.invalid» (RFC 2606): o e-mail técnico dos usuários-membros do grupo econômico
// (EMP-02), que nunca recebe mensagem. Nenhum remetente envia para ele.
func Invalido(para string) bool {
	p := strings.ToLower(strings.TrimRight(strings.TrimSpace(extrair(para)), ". >"))
	return strings.HasSuffix(p, ".invalid")
}

func (s SMTP) Enviar(ctx context.Context, m Msg) error {
	if Invalido(m.Para) {
		slog.DebugContext(ctx, "e-mail para domínio .invalid não enviado")
		return nil
	}
	if !s.Ativo() {
		return fmt.Errorf("envio de e-mail não configurado")
	}
	host, portaStr, err := net.SplitHostPort(s.Addr)
	porta, portaErr := strconv.Atoi(portaStr)
	if err != nil || portaErr != nil || host == "" || porta < 1 || porta > 65535 {
		return fmt.Errorf("endereço do servidor de e-mail da plataforma inválido")
	}
	remetente := cmp.Or(m.De, s.De)
	de, err := netmail.ParseAddress(remetente)
	if err != nil || strings.ContainsAny(remetente, "\r\n") {
		return fmt.Errorf("remetente do e-mail da plataforma inválido")
	}
	replyTo := m.ReplyTo
	if replyTo == "" {
		replyTo = s.ReplyTo
	}
	h, para, err := cabecalho(*de, m.Para, replyTo, m.Assunto, s.DominioMensagem)
	if err != nil {
		return err
	}
	h, copias, err := complementar(h, m)
	if err != nil {
		return err
	}
	m.Cc = copias
	if m.Aviso && s.Descadastro != nil {
		if link := s.Descadastro(para.Address); link != "" {
			h = append(h, "List-Unsubscribe: <"+link+">", "List-Unsubscribe-Post: List-Unsubscribe=One-Click")
			if m.HTML != "" {
				if strings.TrimSpace(m.Corpo) == "" {
					m.Corpo = textoHTML(m.HTML)
				}
				m.HTML += `<p><a href="` + html.EscapeString(link) + `">Cancelar recebimento de avisos</a></p>`
			}
			m.Corpo += "\n\nCancelar recebimento de avisos: " + link
		}
	}
	seguranca := segOportunista
	if s.STARTTLS || s.Usuario != "" || strings.EqualFold(host, "smtp-relay.brevo.com") {
		seguranca = SegSTARTTLS
	}
	if (s.Usuario == "") != (s.Senha == "") || (strings.EqualFold(host, "smtp-relay.brevo.com") && s.Usuario == "") {
		return fmt.Errorf("informe o usuário e a senha do SMTP da plataforma")
	}
	if s.consultarSupressao != nil {
		for _, destino := range append([]string{para.Address}, copias...) {
			if err := s.consultarSupressao(ctx, destino, m.Aviso); err != nil {
				return err
			}
		}
	}
	m.Para = para.Address
	m.comAlternativa = true
	err = enviarSMTP(ctx, Config{Host: host, Porta: porta, Seguranca: seguranca, Usuario: s.Usuario, Senha: s.Senha, De: de.Address, Raizes: s.Raizes}, m, h, " da plataforma")
	if err == nil && s.RegistrarEntrega != nil {
		s.RegistrarEntrega(ctx)
	}
	return err
}

var dominioMensagem = regexp.MustCompile(`^[A-Za-z0-9]+(-*[A-Za-z0-9]+)*(\.[A-Za-z0-9]+(-*[A-Za-z0-9]+)*)*$`)

func extrair(de string) string {
	if i, j := strings.Index(de, "<"), strings.Index(de, ">"); i >= 0 && j > i {
		return de[i+1 : j]
	}
	return de
}

// Memoria guarda as mensagens (testes).
type Memoria struct {
	mu   sync.Mutex
	Msgs []Msg
	// Erro, quando preenchido, faz o envio falhar sem guardar a mensagem (testes do caminho de falha).
	Erro error
	// AoEnviar, quando preenchido, é chamado a cada envio, antes de guardar a mensagem (testes que precisam agir no meio do envio,
	// como cancelar o contexto do chamador: ROB-76).
	AoEnviar func(context.Context, Msg)
}

func (m *Memoria) Ativo() bool { return true }
func (m *Memoria) Enviar(ctx context.Context, msg Msg) error {
	if Invalido(msg.Para) {
		return nil
	}
	if m.AoEnviar != nil {
		m.AoEnviar(ctx, msg)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Erro != nil {
		return m.Erro
	}
	m.Msgs = append(m.Msgs, msg)
	return nil
}
func (m *Memoria) Todas() []Msg {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Msg(nil), m.Msgs...)
}

// montar agrupa HTML e imagens inline, adiciona a alternativa de texto quando pedida
// e envolve o corpo e os anexos comuns em multipart/mixed.
func montar(cab []string, m Msg) string {
	corpo := strings.ReplaceAll(m.Corpo, "\n", "\r\n")
	tipoCorpo := "text/plain"
	if m.HTML != "" {
		corpo = m.HTML
		tipoCorpo = "text/html"
	}
	var inline, comuns []Anexo
	for _, a := range m.Anexos {
		if a.ContentID != "" {
			inline = append(inline, a)
		} else {
			comuns = append(comuns, a)
		}
	}
	parteCorpo := parteDeTexto(tipoCorpo, corpo)
	cabecalhos := dobrar(strings.Join(cab, "\r\n")) + "\r\n"
	semente := uuid.NewString()
	if len(inline) > 0 {
		limite := "nitrous-" + semente + "-r"
		parteCorpo = `Content-Type: multipart/related; type="` + tipoCorpo + `"; boundary="` + limite + `"` + "\r\n\r\n" +
			"--" + limite + "\r\n" + parteCorpo + "\r\n" + partesAnexos(limite, inline) + "--" + limite + "--\r\n"
	}
	if m.HTML != "" && (m.comAlternativa || (m.Corpo != "" && len(inline) == 0 && len(comuns) == 0)) {
		texto := m.Corpo
		if strings.TrimSpace(texto) == "" {
			texto = textoHTML(m.HTML)
		}
		texto = strings.ReplaceAll(strings.ReplaceAll(texto, "\r\n", "\n"), "\n", "\r\n")
		limite := "nitrous-" + semente + "-a"
		parteCorpo = `Content-Type: multipart/alternative; boundary="` + limite + `"` + "\r\n\r\n" +
			"--" + limite + "\r\n" + parteDeTexto("text/plain", texto) + "\r\n--" + limite + "\r\n" + parteCorpo + "\r\n--" + limite + "--\r\n"
	}
	if len(comuns) == 0 {
		return cabecalhos + parteCorpo
	}
	mixed := "nitrous-" + semente + "-m"
	var b strings.Builder
	b.WriteString(cabecalhos + `Content-Type: multipart/mixed; boundary="` + mixed + `"` + "\r\n\r\n")
	b.WriteString("--" + mixed + "\r\n" + parteCorpo + "\r\n")
	b.WriteString(partesAnexos(mixed, comuns))
	b.WriteString("--" + mixed + "--\r\n")
	return b.String()
}

// maxLinha é o limite de uma linha de e-mail, sem o CRLF (RFC 5322 §2.1.1 e RFC 5321).
const maxLinha = 998

// parteDeTexto monta uma parte de texto. Enquanto toda linha cabe no limite, sai como sempre (8bit); passando dele, vai em
// quoted-printable, que quebra as linhas sem alterar o conteúdo.
func parteDeTexto(tipo, conteudo string) string {
	codificacao := "8bit"
	for _, l := range strings.Split(conteudo, "\n") {
		if len(strings.TrimSuffix(l, "\r")) > maxLinha {
			var b strings.Builder
			w := quotedprintable.NewWriter(&b) // escrever num strings.Builder não falha
			_, _ = w.Write([]byte(conteudo))
			_ = w.Close()
			codificacao, conteudo = "quoted-printable", b.String()
			break
		}
	}
	return "Content-Type: " + tipo + "; charset=utf-8\r\nContent-Transfer-Encoding: " + codificacao + "\r\n\r\n" + conteudo
}

// dobrar quebra, num espaço, as linhas de cabeçalho que passam do limite; quem lê junta de volta (RFC 5322 §2.2.3).
func dobrar(cabecalho string) string {
	linhas := strings.Split(cabecalho, "\r\n")
	for i, l := range linhas {
		var b strings.Builder
		for len(l) > maxLinha {
			corte := strings.LastIndexByte(l[:maxLinha], ' ')
			if corte <= 0 {
				break
			}
			b.WriteString(l[:corte] + "\r\n")
			l = l[corte:]
		}
		linhas[i] = b.String() + l
	}
	return strings.Join(linhas, "\r\n")
}

func textoHTML(html string) string { return texto.Espacos(extrairTexto(html, false)) }

// TextoDeHTML converte o HTML de um e-mail recebido em texto puro para leitura (CD-35): uma linha por bloco, sem o conteúdo de
// <script>, <style> e <title>, sem marcação, imagem ou endereço escondido. Nada do HTML do remetente é exibido.
func TextoDeHTML(html string) string {
	var linhas []string
	vazia := false
	for _, l := range strings.Split(extrairTexto(html, true), "\n") {
		if l = texto.Espacos(l); l == "" {
			vazia = len(linhas) > 0
			continue
		}
		if vazia {
			linhas, vazia = append(linhas, ""), false
		}
		linhas = append(linhas, l)
	}
	return strings.Join(linhas, "\n")
}

var (
	blocosHTML = map[string]bool{"br": true, "p": true, "div": true, "tr": true, "li": true, "ul": true, "ol": true, "table": true, "blockquote": true, "pre": true, "hr": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true}
	// o <head> em si não esconde: sem fechamento e sem <body>, a mensagem inteira sumiria
	ocultosHTML = map[string]bool{"script": true, "style": true, "title": true}
)

// extrairTexto junta os trechos de texto do HTML. Sem emLinhas, todos separados por espaço; com emLinhas, quebrando nos blocos e
// pulando o que não é texto da mensagem.
func extrairTexto(html string, emLinhas bool) string {
	z := htmlparse.NewTokenizer(strings.NewReader(html))
	var txt strings.Builder
	oculto := 0
	for {
		switch t := z.Next(); t {
		case htmlparse.ErrorToken:
			return txt.String()
		case htmlparse.TextToken:
			if oculto > 0 {
				continue
			}
			txt.Write(z.Text())
			if !emLinhas {
				txt.WriteByte(' ')
			}
		case htmlparse.StartTagToken, htmlparse.EndTagToken, htmlparse.SelfClosingTagToken:
			if !emLinhas {
				continue
			}
			nome, _ := z.TagName()
			switch n := string(nome); {
			case ocultosHTML[n] && t == htmlparse.StartTagToken:
				oculto++
			case ocultosHTML[n] && t == htmlparse.EndTagToken && oculto > 0:
				oculto--
			case blocosHTML[n]:
				txt.WriteByte('\n')
			case n == "td" || n == "th":
				txt.WriteByte(' ')
			}
		}
	}
}

// parametroNome devolve o nome do anexo pronto para ir entre aspas num
// parâmetro de cabeçalho (name=, filename=). Codifica com mime.QEncoding, como
// sempre, e protege `"` e `\`, que fechariam a cadeia antes da hora:
//   - nome só ASCII (sai sem codificar): escapa de quoted-string, `\"` e `\\`;
//   - nome com acento ou controle (sai como palavra codificada =?utf-8?q?…?=):
//     a palavra não pode ter escape de quoted-string dentro (RFC 2047 §5), então
//     as aspas e a barra viram `=22` e `=5C`, que o Q-encoding já sabe ler.
//
// Nome sem `"` nem `\` sai byte a byte igual ao de antes.
func parametroNome(nome string) string {
	enc := mime.QEncoding.Encode("utf-8", nome)
	if enc != nome {
		return palavraEscapada.Replace(enc)
	}
	return nomeEscapado.Replace(enc)
}

var (
	nomeEscapado    = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	palavraEscapada = strings.NewReplacer(`\`, "=5C", `"`, "=22")
)

// semQuebra tira CR e LF de um valor que vai para um cabeçalho (evita injeção de cabeçalhos).
func semQuebra(v string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(v)
}

func partesAnexos(limite string, anexos []Anexo) string {
	var b strings.Builder
	for _, a := range anexos {
		tipo := semQuebra(a.Tipo)
		if tipo == "" {
			tipo = "application/octet-stream"
		}
		nome := parametroNome(a.Nome)
		disposition := "attachment"
		cid := ""
		if id := semQuebra(a.ContentID); id != "" {
			disposition = "inline"
			cid = "Content-ID: <" + id + ">\r\n"
		}
		b.WriteString("--" + limite + "\r\n" + dobrar("Content-Type: "+tipo+`; name="`+nome+`"`) + "\r\nContent-Transfer-Encoding: base64\r\n" +
			dobrar("Content-Disposition: "+disposition+`; filename="`+nome+`"`) + "\r\n" + cid + "\r\n")
		enc := base64.StdEncoding.EncodeToString(a.Dados)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	return b.String()
}

var reURL = regexp.MustCompile(`https?://[^\s<>]+`)

// linkificar torna clicáveis as URLs de um texto já escapado para HTML.
func linkificar(escapado string) string {
	return reURL.ReplaceAllStringFunc(escapado, func(u string) string {
		resto := ""
		for _, fim := range []string{"&#34;", "&#39;", "&lt;", "&gt;"} {
			if i := strings.Index(u, fim); i > 0 {
				u, resto = u[:i], u[i:]+resto
			}
		}
		for len(u) > 8 && strings.ContainsRune(".,;:!?)", rune(u[len(u)-1])) && !strings.HasSuffix(u, "&amp;") {
			resto = u[len(u)-1:] + resto
			u = u[:len(u)-1]
		}
		return `<a href="` + u + `">` + u + `</a>` + resto
	})
}

// ComLogomarca incorpora uma imagem validada sem depender de URLs externas nos leitores de e-mail.
func ComLogomarca(m Msg, logo string) Msg {
	if logo == "" {
		return m
	}
	partes := strings.SplitN(logo, ",", 2)
	if len(partes) != 2 {
		return m
	}
	tipo := strings.TrimSuffix(strings.TrimPrefix(partes[0], "data:"), ";base64")
	if tipo != "image/png" && tipo != "image/jpeg" {
		return m
	}
	b, err := base64.StdEncoding.DecodeString(partes[1])
	if err != nil {
		return m
	}
	m.HTML = `<img alt="Logomarca da empresa" style="max-width:180px;max-height:70px" src="cid:logomarca"><div style="white-space:pre-wrap">` + linkificar(html.EscapeString(m.Corpo)) + `</div>`
	m.Anexos = append(m.Anexos, Anexo{ContentID: "logomarca", Nome: "logomarca", Tipo: tipo, Dados: b})
	return m
}
