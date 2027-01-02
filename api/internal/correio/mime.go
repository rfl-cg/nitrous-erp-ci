package correio

// Leitura do e-mail recebido, com limites. Tudo que sai daqui é texto puro: o HTML do remetente é convertido, o tipo de cada
// anexo é reconhecido pelo conteúdo e o nome é limpo. Mensagem que não se consegue ler não se perde: o conteúdo bruto fica.

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html/charset"

	"nitrous/api/internal/platform/arquivo"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

const (
	maxPartes       = 50
	maxProfundidade = 8
	maxCabecalhos   = 64 << 10
	maxTexto        = 512 << 10
	maxAnexos       = 20
	maxReferencias  = 50

	// servidorQueConfere é quem assina o Authentication-Results que vale: o da própria Cloudflare.
	servidorQueConfere = "mx.cloudflare.net"
)

type anexoLido struct {
	nome, tipo, aviso string
	dados             []byte
}

type lida struct {
	messageID, inReplyTo string
	referencias          []string
	de, deNome           string
	para, cc, replyTo    string
	assunto, texto       string
	leitura              string
	dmarc, spf, dkim     string
	anexos               []anexoLido
}

var decodificador = &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}

// cabecalhoLimpo decodifica um cabeçalho (RFC 2047), numa linha só, sem controles nem marcas de direção.
func cabecalhoLimpo(v string) string {
	if d, err := decodificador.DecodeHeader(v); err == nil {
		v = d
	}
	return texto.UmaLinha(semDirecao(strings.ToValidUTF8(v, "�")))
}

// semDirecao tira os controles de direção (U+202E e afins), que fariam um texto parecer outro na tela.
func semDirecao(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
}

// idDe tira os «<>» de um Message-ID; vazio quando não há.
func idDe(v string) string {
	ids := idsDe(v)
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

var reID = regexp.MustCompile(`<([^<>\s]{1,996})>`)

func idsDe(v string) []string {
	var out []string
	for _, m := range reID.FindAllStringSubmatch(strings.ToValidUTF8(v, ""), maxReferencias) {
		out = append(out, idCurto(strings.ReplaceAll(m[1], "\x00", "")))
	}
	if out == nil {
		if s := strings.TrimSpace(v); s != "" && !strings.ContainsAny(s, " \t\r\n<>\x00") {
			out = []string{idCurto(strings.ToValidUTF8(s, ""))}
		}
	}
	return out
}

// enderecos devolve os endereços de um cabeçalho e o nome do primeiro. Cabeçalho que não se entende volta vazio.
func enderecos(v string) (lista []string, nome string) {
	for i, a := range mail.LerEnderecos(v, decodificador) {
		if i == 0 {
			nome = texto.Limitar(cabecalhoLimpo(a.Nome), 200)
		}
		lista = append(lista, texto.LimitarBytes(texto.Limitar(strings.ToLower(semDirecao(strings.ToValidUTF8(a.Endereco, ""))), 320), maxIndexado))
	}
	return lista, nome
}

// listaDe mostra os destinatários como texto; cabeçalho ilegível vai como veio, limpo.
func listaDe(v string) string {
	l, _ := enderecos(v)
	if l == nil {
		return texto.Limitar(cabecalhoLimpo(v), 2000)
	}
	return texto.Limitar(strings.Join(l, ", "), 2000)
}

// blocoDeCabecalhos devolve o que vem antes da primeira linha em branco; ok=false quando passa do limite.
func blocoDeCabecalhos(bruto []byte) (bloco []byte, ok bool) {
	fim := len(bruto)
	if i := bytes.Index(bruto, []byte("\r\n\r\n")); i >= 0 {
		fim = i
	}
	if i := bytes.Index(bruto, []byte("\n\n")); i >= 0 && i < fim {
		fim = i
	}
	if fim > maxCabecalhos {
		return bruto[:maxCabecalhos], false
	}
	return bruto[:fim], true
}

var reResultado = regexp.MustCompile(`^\s*(dmarc|spf|dkim)\s*=\s*([a-z]+)`)

// semComentarios tira os comentários (aninhados ou não) e o que está entre aspas, numa passada só.
func semComentarios(s string) string {
	var out strings.Builder
	nivel, aspas := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && (aspas || nivel > 0):
			i++
		case aspas:
			aspas = c != '"'
		case c == '(':
			nivel++
		case c == ')' && nivel > 0:
			if nivel--; nivel == 0 {
				out.WriteByte(' ')
			}
		case nivel > 0:
		case c == '"':
			aspas = true
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

// autenticacao lê SÓ o primeiro campo Authentication-Results do conteúdo bruto, e só se for o da Cloudflare: os campos
// seguintes podem ter sido escritos por quem mandou.
func autenticacao(bloco []byte) (dmarc, spf, dkim string) {
	var campo strings.Builder
	dentro := false
	for _, l := range strings.Split(strings.ReplaceAll(string(bloco), "\r\n", "\n"), "\n") {
		if dentro {
			if l == "" || (l[0] != ' ' && l[0] != '\t') {
				break
			}
			campo.WriteString(" " + strings.TrimSpace(l))
			continue
		}
		if nome, valor, ok := strings.Cut(l, ":"); ok && strings.EqualFold(nome, "Authentication-Results") {
			dentro = true
			campo.WriteString(valor)
		}
	}
	v := strings.ToLower(semComentarios(campo.String()))
	partes := strings.Split(v, ";")
	if id := strings.Fields(partes[0]); len(id) == 0 || id[0] != servidorQueConfere {
		return "", "", ""
	}
	achados := map[string]string{}
	for _, p := range partes[1:] {
		m := reResultado.FindStringSubmatch(p)
		if m == nil {
			continue
		}
		// várias assinaturas DKIM: vale «pass» se alguma passar; dmarc e spf, o primeiro
		if atual, ja := achados[m[1]]; !ja || (m[1] == "dkim" && atual != "pass" && m[2] == "pass") {
			achados[m[1]] = texto.Limitar(m[2], 20)
		}
	}
	return achados["dmarc"], achados["spf"], achados["dkim"]
}

// leitor acumula o que a caminhada pelas partes encontra.
type leitor struct {
	partes     int
	planos     []string
	htmls      []string
	bytesTexto int
	anexos     []anexoLido
	incompleto bool // passou de um limite
	quebrado   bool // o MIME não fecha
}

// ler interpreta a mensagem bruta. Nunca falha: o que não se entende vira leitura «ilegivel» ou «parcial».
func ler(bruto []byte) lida {
	out := lida{leitura: LeituraCompleta}
	bloco, cabe := blocoDeCabecalhos(bruto)
	out.dmarc, out.spf, out.dkim = autenticacao(bloco)
	if !cabe {
		out.leitura = LeituraIlegivel
		return out
	}
	h, conteudo, err := mail.LerMensagem(bruto)
	if err != nil {
		out.leitura = LeituraIlegivel
		return out
	}
	de, nome := enderecos(h.Get("From"))
	if len(de) > 0 {
		out.de, out.deNome = de[0], nome
	}
	// Mais de um remetente declarado: o DMARC não diz qual deles foi conferido.
	if len(de) != 1 || len(h["From"]) != 1 {
		out.dmarc = ""
	}
	out.para, out.cc = listaDe(h.Get("To")), listaDe(h.Get("Cc"))
	if r, _ := enderecos(h.Get("Reply-To")); len(r) > 0 {
		out.replyTo = texto.Limitar(strings.Join(r, ", "), 2000)
	}
	out.assunto = texto.Limitar(cabecalhoLimpo(h.Get("Subject")), 998)
	out.messageID, out.inReplyTo = idDe(h.Get("Message-Id")), idDe(h.Get("In-Reply-To"))
	out.referencias = idsDe(h.Get("References"))

	var l leitor
	l.parte(h, conteudo, 0)
	out.anexos = l.anexos
	corpo := strings.Join(l.planos, "\n\n")
	if strings.TrimSpace(corpo) == "" && len(l.htmls) > 0 {
		corpo = mail.TextoDeHTML(strings.Join(l.htmls, "\n"))
	}
	var cortado bool
	out.texto, cortado = textoPuro(corpo)
	switch {
	case l.quebrado && out.texto == "" && len(out.anexos) == 0:
		out.leitura = LeituraIlegivel
	case l.quebrado || l.incompleto || cortado:
		out.leitura = LeituraParcial
	}
	return out
}

// textoPuro deixa o corpo pronto para o banco: UTF-8, sem controles além da quebra de linha e da tabulação, dentro do teto.
func textoPuro(s string) (string, bool) {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\r' {
			return '\n'
		}
		if (unicode.IsControl(r) && r != '\n' && r != '\t') || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if len(s) > maxTexto {
		return texto.LimitarBytes(s, maxTexto), true
	}
	return s, false
}

func (l *leitor) parte(h textproto.MIMEHeader, corpo io.Reader, nivel int) {
	tipo, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		tipo, params = "text/plain", map[string]string{}
	}
	if strings.HasPrefix(tipo, "multipart/") {
		if nivel >= maxProfundidade || params["boundary"] == "" {
			l.incompleto = true
			return
		}
		mr := multipart.NewReader(corpo, params["boundary"])
		for {
			p, err := mr.NextRawPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				l.quebrado = true
				return
			}
			if l.partes++; l.partes > maxPartes {
				l.incompleto = true
				return
			}
			l.parte(p.Header, p, nivel+1)
		}
	}
	disposicao, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	nome := dparams["filename"]
	if nome == "" {
		nome = params["name"]
	}
	if d, err := decodificador.DecodeHeader(nome); err == nil {
		nome = d
	}
	dados := l.decodificar(h.Get("Content-Transfer-Encoding"), corpo)
	if (tipo == "text/plain" || tipo == "text/html") && disposicao != "attachment" && nome == "" {
		l.texto(tipo, params["charset"], dados)
		return
	}
	if len(dados) == 0 {
		return
	}
	if len(l.anexos) >= maxAnexos {
		l.incompleto = true
		return
	}
	nome = texto.NomeArquivo(strings.ToValidUTF8(nome, "_"), "anexo", texto.NomeArquivoMax)
	l.anexos = append(l.anexos, anexoLido{nome: nome, tipo: arquivo.TipoDe(dados, nome), aviso: arquivo.Aviso(nome, dados), dados: dados})
}

func (l *leitor) texto(tipo, conjunto string, dados []byte) {
	if conjunto != "" {
		if r, err := charset.NewReaderLabel(conjunto, bytes.NewReader(dados)); err == nil {
			if convertido, err := io.ReadAll(r); err == nil {
				dados = convertido
			}
		}
	}
	// o HTML ganha folga para a marcação; o teto do texto é conferido depois da conversão
	teto := maxTexto * 4
	if resto := teto - l.bytesTexto; len(dados) > resto {
		dados, l.incompleto = dados[:max(resto, 0)], true
	}
	l.bytesTexto += len(dados)
	if tipo == "text/html" {
		l.htmls = append(l.htmls, string(dados))
	} else {
		l.planos = append(l.planos, string(dados))
	}
}

// decodificar desfaz o Content-Transfer-Encoding. O que vem truncado ou inválido entra até onde deu.
func (l *leitor) decodificar(codificacao string, corpo io.Reader) []byte {
	bruto, err := io.ReadAll(corpo) // o corpo inteiro já está limitado pela rota
	if err != nil {
		l.quebrado = true
	}
	switch strings.ToLower(strings.TrimSpace(codificacao)) {
	case "base64":
		limpo := bytes.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, bruto)
		limpo = bytes.TrimRight(limpo, "=")
		out := make([]byte, base64.RawStdEncoding.DecodedLen(len(limpo)))
		n, err := base64.RawStdEncoding.Decode(out, limpo)
		if err != nil {
			l.quebrado = true
		}
		return out[:n]
	case "quoted-printable":
		out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(bruto)))
		if err != nil {
			l.quebrado = true
		}
		return out
	}
	return bruto
}
