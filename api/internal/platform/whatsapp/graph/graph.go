// Package graph é o cliente da WhatsApp Business Cloud API, a API OFICIAL da Meta (Graph API). É o segundo transporte do WhatsApp
// ao lado do QR/Evolution (platform/whatsapp): o motor de mensagens (platform/mensageria) é um só e este pacote só fala HTTP.
//
// Contrato conferido na documentação da Meta (developers.facebook.com/docs/whatsapp/cloud-api): enviar mensagem
// (POST /{phone-number-id}/messages), subir mídia (POST /{phone-number-id}/media), modelos (GET /{waba-id}/message_templates),
// número (GET /{phone-number-id}) e o formato do webhook. Nada é copiado da Meta; só o contrato. Conferir na primeira conexão real.
//
// Segurança: o endereço vem da configuração (NITROUS_WHATSAPP_GRAPH_URL; em produção o padrão é https://graph.facebook.com, fora
// dela nunca) e nos testes aponta sempre para o falso (falso.go). O token de acesso vai só no cabeçalho Authorization e nunca para
// log, erro ou resposta: Erro não carrega URL, token, número nem o corpo da Meta.
package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/whatsapp"
)

// Provedor é o id da integração na Central (integracoes_conexoes.provedor) e o nome do transporte oficial.
const Provedor = "whatsapp_oficial"

// URLProducao é o endereço da Graph API; só a configuração de produção o usa como padrão.
const URLProducao = "https://graph.facebook.com"

// VersaoPadrao é a versão da Graph API usada nos caminhos.
const VersaoPadrao = "v23.0"

// Categorias de cobrança da Meta (conversa de serviço é a resposta livre dentro da janela de 24 h; as outras três são modelos).
const (
	CategoriaServico        = "service"
	CategoriaUtilidade      = "utility"
	CategoriaMarketing      = "marketing"
	CategoriaAutenticacao   = "authentication"
	maxCorpoResposta        = 4 << 20
	maxMidia                = 100 << 20
	paginasModelosMaximas   = 5
	tamanhoPaginaModelos    = 100
	prazoPadrao             = 20 * time.Second
	codigoForaDaJanela      = 131047
	codigoModeloNaoExiste   = 132001
	codigoParametrosModelo  = 132000
	codigoTokenInvalido     = 190
	codigoLimiteTaxa        = 80007
	codigoNumeroSemWhatsApp = 131026
)

// Cred é o que identifica a conta da empresa na Meta. O token nunca é impresso (String o esconde).
type Cred struct {
	Token         string
	PhoneNumberID string
	WABAID        string
}

func (Cred) String() string   { return "[credenciais da Meta]" }
func (Cred) GoString() string { return "[credenciais da Meta]" }

// Cliente fala com a Graph API.
type Cliente struct {
	URL    string       // sem barra final; vazio = indisponível
	Versao string       // padrão VersaoPadrao
	HTTP   *http.Client // opcional (os testes e o falso em memória trocam o transporte)
	// PermitirLocal deixa o endereço ser a própria máquina ou a rede privada: só com o falso (NITROUS_WHATSAPP_GRAPH_FALSO), nunca em produção.
	PermitirLocal bool

	uma    sync.Once
	padrao *http.Client // um só cliente HTTP por Cliente (reaproveita as conexões)
}

// Erro é a falha da Meta. Não carrega o corpo da resposta, a URL, o token nem o número.
type Erro struct {
	Status int    // HTTP (0 = falha de rede)
	Codigo int    // error.code da Meta, quando veio
	Op     string // o que se tentava, em português
}

func (e *Erro) Error() string {
	switch {
	case e.Status == 0:
		return fmt.Sprintf("whatsapp oficial: falha de rede em %s", e.Op)
	case e.Codigo != 0:
		return fmt.Sprintf("whatsapp oficial: a Meta recusou %s (HTTP %d, código %d)", e.Op, e.Status, e.Codigo)
	}
	return fmt.Sprintf("whatsapp oficial: a Meta recusou %s (HTTP %d)", e.Op, e.Status)
}

// ForaDaJanela: a Meta recusou a mensagem livre porque a conversa passou de 24 h (só modelo aprovado vale).
func (e *Erro) ForaDaJanela() bool { return e.Codigo == codigoForaDaJanela }

// TokenInvalido: o token de acesso venceu, foi revogado ou não tem permissão.
func (e *Erro) TokenInvalido() bool {
	return e.Codigo == codigoTokenInvalido || e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

// Definitivo diz se repetir o mesmo pedido não adianta (recusa do cliente, exceto limite de taxa).
func (e *Erro) Definitivo() bool {
	if e.Status == 0 || e.Status == http.StatusTooManyRequests || e.Codigo == codigoLimiteTaxa {
		return false
	}
	return e.Status >= 400 && e.Status < 500
}

// Mensagem é uma frase em português, segura para a tela, que explica a recusa.
func (e *Erro) Mensagem() string {
	switch {
	case e.ForaDaJanela():
		return "a conversa excedeu 24 h:  só um modelo aprovado pode ser enviado"
	case e.TokenInvalido():
		return "o token de acesso da Meta venceu ou não tem permissão: gere um novo e atualize na Central de integrações"
	case e.Codigo == codigoNumeroSemWhatsApp:
		return "o número não tem WhatsApp ou não pode receber a mensagem"
	case e.Codigo == codigoModeloNaoExiste || e.Codigo == codigoParametrosModelo:
		return "o modelo não existe, não foi aprovado ou as variáveis não conferem"
	case e.Status == 0:
		return "o servidor da Meta não respondeu"
	case e.Status == http.StatusTooManyRequests || e.Codigo == codigoLimiteTaxa:
		return "a Meta solicitou uma pausa nos envios (limite de envios)"
	}
	return "a Meta recusou o pedido"
}

func (c *Cliente) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	c.uma.Do(func() { c.padrao = rede.Politica{PermitirLocal: c.PermitirLocal}.Cliente(prazoPadrao) })
	return c.padrao
}

func (c *Cliente) caminho(p string) string {
	v := c.Versao
	if v == "" {
		v = VersaoPadrao
	}
	return strings.TrimRight(c.URL, "/") + "/" + v + "/" + p
}

// Disponivel diz se há endereço configurado.
func (c *Cliente) Disponivel() bool { return c != nil && strings.TrimSpace(c.URL) != "" }

func (c *Cliente) fazer(req *http.Request, cr Cred, op string, saida any) error {
	if !c.Disponivel() {
		return &Erro{Op: op}
	}
	req.Header.Set("Authorization", "Bearer "+cr.Token)
	resp, err := c.http().Do(req)
	if err != nil { // o erro do net/http carrega a URL: não o propagamos
		return &Erro{Op: op}
	}
	defer resp.Body.Close()
	corpo, err := rede.LerResposta(resp, maxCorpoResposta)
	if err != nil {
		return &Erro{Status: resp.StatusCode, Op: op + " (resposta grande demais)"}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Error struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(corpo, &e) //json:ok corpo de erro da Meta: se vier torto, o status HTTP decide
		return &Erro{Status: resp.StatusCode, Codigo: e.Error.Code, Op: op}
	}
	if saida != nil && len(bytes.TrimSpace(corpo)) > 0 {
		if err := json.Unmarshal(corpo, saida); err != nil {
			return &Erro{Status: resp.StatusCode, Op: op + " (resposta ilegível)"}
		}
	}
	return nil
}

func (c *Cliente) json(ctx context.Context, metodo, caminho string, cr Cred, op string, corpo, saida any) error {
	var rd io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return &Erro{Op: op}
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, caminho, rd)
	if err != nil {
		return &Erro{Op: op}
	}
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.fazer(req, cr, op, saida)
}

type respostaEnvio struct {
	Messages []struct {
		ID string `json:"id"`
	} `json:"messages"`
}

func (r respostaEnvio) id() (string, error) {
	if len(r.Messages) == 0 || r.Messages[0].ID == "" {
		return "", &Erro{Status: http.StatusBadGateway, Op: "o envio (sem id da mensagem)"}
	}
	return r.Messages[0].ID, nil
}

func (c *Cliente) enviar(ctx context.Context, cr Cred, op string, corpo map[string]any) (string, error) {
	corpo["messaging_product"] = "whatsapp"
	corpo["recipient_type"] = "individual"
	var out respostaEnvio
	if err := c.json(ctx, http.MethodPost, c.caminho(url.PathEscape(cr.PhoneNumberID)+"/messages"), cr, op, corpo, &out); err != nil {
		return "", err
	}
	return out.id()
}

// EnviarTexto manda texto livre (só vale dentro da janela de 24 h). para é o número só com dígitos, com o 55.
func (c *Cliente) EnviarTexto(ctx context.Context, cr Cred, para, texto string) (string, error) {
	return c.enviar(ctx, cr, "o envio do texto", map[string]any{"to": para, "type": "text", "text": map[string]any{"preview_url": false, "body": texto}})
}

// Documento é uma mídia já subida (SubirMidia) para mandar como documento (ou no cabeçalho de um modelo).
type Documento struct {
	MidiaID string
	Nome    string
	Legenda string
}

// EnviarDocumento manda um PDF ou outro arquivo já subido, com legenda.
func (c *Cliente) EnviarDocumento(ctx context.Context, cr Cred, para string, d Documento) (string, error) {
	doc := map[string]any{"id": d.MidiaID}
	if d.Nome != "" {
		doc["filename"] = d.Nome
	}
	if d.Legenda != "" {
		doc["caption"] = d.Legenda
	}
	return c.enviar(ctx, cr, "o envio do documento", map[string]any{"to": para, "type": "document", "document": doc})
}

// EnviarImagem manda uma imagem já subida, com legenda.
func (c *Cliente) EnviarImagem(ctx context.Context, cr Cred, para, midiaID, legenda string) (string, error) {
	img := map[string]any{"id": midiaID}
	if legenda != "" {
		img["caption"] = legenda
	}
	return c.enviar(ctx, cr, "o envio da imagem", map[string]any{"to": para, "type": "image", "image": img})
}

// ModeloAEnviar é um modelo aprovado a enviar, com as variáveis do corpo na ordem ({{1}}, {{2}}…). Documento, quando há, vai no
// cabeçalho (modelo com cabeçalho de documento: pedido e boleto em PDF fora da janela).
type ModeloAEnviar struct {
	Nome      string
	Idioma    string
	Variaveis []string
	Documento *Documento
}

// EnviarModelo manda um modelo aprovado: vale dentro e fora da janela de 24 h.
func (c *Cliente) EnviarModelo(ctx context.Context, cr Cred, para string, m ModeloAEnviar) (string, error) {
	var comps []map[string]any
	if m.Documento != nil {
		doc := map[string]any{"id": m.Documento.MidiaID}
		if m.Documento.Nome != "" {
			doc["filename"] = m.Documento.Nome
		}
		comps = append(comps, map[string]any{"type": "header", "parameters": []map[string]any{{"type": "document", "document": doc}}})
	}
	if len(m.Variaveis) > 0 {
		ps := make([]map[string]any, 0, len(m.Variaveis))
		for _, v := range m.Variaveis {
			ps = append(ps, map[string]any{"type": "text", "text": v})
		}
		comps = append(comps, map[string]any{"type": "body", "parameters": ps})
	}
	t := map[string]any{"name": m.Nome, "language": map[string]any{"code": m.Idioma}}
	if len(comps) > 0 {
		t["components"] = comps
	}
	return c.enviar(ctx, cr, "o envio do modelo", map[string]any{"to": para, "type": "template", "template": t})
}

// SubirMidia envia o arquivo à Meta (multipart) e devolve o id da mídia, que vale por 30 dias. O arquivo fica só na memória.
func (c *Cliente) SubirMidia(ctx context.Context, cr Cred, nome, mime string, dados []byte) (string, error) {
	const op = "o envio do arquivo"
	if len(dados) == 0 || len(dados) > maxMidia {
		return "", &Erro{Status: http.StatusBadRequest, Op: op + " (arquivo vazio ou grande demais)"}
	}
	var corpo bytes.Buffer
	mw := multipart.NewWriter(&corpo)
	_ = mw.WriteField("messaging_product", "whatsapp")
	_ = mw.WriteField("type", mime)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(nome)))
	h.Set("Content-Type", mime)
	pt, err := mw.CreatePart(h)
	if err != nil {
		return "", &Erro{Op: op}
	}
	if _, err := pt.Write(dados); err != nil {
		return "", &Erro{Op: op}
	}
	if err := mw.Close(); err != nil {
		return "", &Erro{Op: op}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.caminho(url.PathEscape(cr.PhoneNumberID)+"/media"), &corpo)
	if err != nil {
		return "", &Erro{Op: op}
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var out struct {
		ID string `json:"id"`
	}
	if err := c.fazer(req, cr, op, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", &Erro{Status: http.StatusBadGateway, Op: op + " (sem id da mídia)"}
	}
	return out.ID, nil
}

// Numero é o que a Meta diz do número de telefone da empresa.
type Numero struct {
	ID             string `json:"id"`
	NumeroExibicao string `json:"display_phone_number"`
	NomeVerificado string `json:"verified_name"`
	Qualidade      string `json:"quality_rating"`
}

// Numero confere o token e o id do número (GET /{phone-number-id}): é a base do «Testar conexão».
func (c *Cliente) Numero(ctx context.Context, cr Cred) (Numero, error) {
	var n Numero
	q := url.Values{"fields": {"display_phone_number,verified_name,quality_rating"}}
	err := c.json(ctx, http.MethodGet, c.caminho(url.PathEscape(cr.PhoneNumberID))+"?"+q.Encode(), cr, "a consulta do número", nil, &n)
	if err == nil && n.ID == "" {
		n.ID = cr.PhoneNumberID
	}
	return n, err
}

// ModeloMeta é um modelo de mensagem da conta da empresa (aprovado ou não).
type ModeloMeta struct {
	Nome       string        `json:"name"`
	Idioma     string        `json:"language"`
	Situacao   string        `json:"status"`
	Categoria  string        `json:"category"`
	Componente []ComponenteM `json:"components"`
}

// ComponenteM é uma parte do modelo (HEADER, BODY, FOOTER, BUTTONS).
type ComponenteM struct {
	Tipo    string `json:"type"`
	Formato string `json:"format,omitempty"`
	Texto   string `json:"text,omitempty"`
}

// Aprovado diz se a Meta aprovou o modelo (só ele pode ser enviado).
func (m ModeloMeta) Aprovado() bool { return strings.EqualFold(m.Situacao, "APPROVED") }

// CategoriaNossa devolve a categoria no formato do Nitrous (utility, marketing, authentication).
func (m ModeloMeta) CategoriaNossa() string { return strings.ToLower(m.Categoria) }

// Corpo é o texto do corpo do modelo, com {{1}}, {{2}}…
func (m ModeloMeta) Corpo() string {
	for _, c := range m.Componente {
		if strings.EqualFold(c.Tipo, "BODY") {
			return c.Texto
		}
	}
	return ""
}

// ExigeDocumento diz se o cabeçalho do modelo é um documento (PDF).
func (m ModeloMeta) ExigeDocumento() bool {
	for _, c := range m.Componente {
		if strings.EqualFold(c.Tipo, "HEADER") && strings.EqualFold(c.Formato, "DOCUMENT") {
			return true
		}
	}
	return false
}

// NumVariaveis conta as variáveis {{n}} do corpo (o maior n).
func (m ModeloMeta) NumVariaveis() int {
	maior := 0
	t := m.Corpo()
	for {
		i := strings.Index(t, "{{")
		if i < 0 {
			return maior
		}
		t = t[i+2:]
		j := strings.Index(t, "}}")
		if j < 0 {
			return maior
		}
		n := 0
		if num := strings.TrimSpace(t[:j]); br.SoDigitos(num) {
			n, _ = strconv.Atoi(num)
		}
		maior = max(maior, n)
		t = t[j+2:]
	}
}

// Renderizar troca {{n}} do corpo pelas variáveis (para mostrar na conversa o que o cliente recebeu).
func (m ModeloMeta) Renderizar(vars []string) string {
	t := m.Corpo()
	for i, v := range vars {
		t = strings.ReplaceAll(t, fmt.Sprintf("{{%d}}", i+1), v)
	}
	return t
}

// Modelos lista os modelos da conta (GET /{waba-id}/message_templates), até cinco páginas de cem.
func (c *Cliente) Modelos(ctx context.Context, cr Cred) ([]ModeloMeta, error) {
	var todos []ModeloMeta
	depois := ""
	for range paginasModelosMaximas {
		q := url.Values{"fields": {"name,language,status,category,components"}, "limit": {fmt.Sprint(tamanhoPaginaModelos)}}
		if depois != "" {
			q.Set("after", depois)
		}
		var out struct {
			Data   []ModeloMeta `json:"data"`
			Paging struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
				Next string `json:"next"`
			} `json:"paging"`
		}
		if err := c.json(ctx, http.MethodGet, c.caminho(url.PathEscape(cr.WABAID)+"/message_templates")+"?"+q.Encode(), cr, "a lista de modelos", nil, &out); err != nil {
			return nil, err
		}
		todos = append(todos, out.Data...)
		if out.Paging.Next == "" || out.Paging.Cursors.After == "" {
			break
		}
		depois = out.Paging.Cursors.After
	}
	return todos, nil
}

// ErrSemEndereco: nenhum endereço da Graph API foi configurado neste servidor.
var ErrSemEndereco = errors.New("o WhatsApp oficial não está ativado neste servidor")

// hostsDeMidia são os domínios de onde a Meta entrega o arquivo recebido (lookaside.fbsbx.com e afins).
var hostsDeMidia = []string{".fbsbx.com", ".facebook.com", ".fbcdn.net", ".whatsapp.net"}

// destinoDeMidia confere o endereço que a própria Meta devolveu antes de mandar o token para ele: https num domínio dela, ou o mesmo
// endereço configurado da Graph API (o falso dos testes).
func (c *Cliente) destinoDeMidia(bruto string) (*url.URL, bool) {
	u, motivo := rede.ValidarURL(bruto, rede.Regras{ExigeHost: true, SemUsuario: true})
	if motivo != rede.URLOk {
		return nil, false
	}
	if base, err := url.Parse(c.URL); err == nil && u.Scheme == base.Scheme && (u.Host == base.Host || c.PermitirLocal && u.Hostname() == base.Hostname()) {
		return u, true
	}
	if _, motivo := rede.ValidarURL(bruto, rede.Regras{SoHTTPS: true}); motivo != rede.URLOk {
		return nil, false
	}
	h := "." + strings.ToLower(u.Hostname())
	for _, d := range hostsDeMidia {
		if strings.HasSuffix(h, d) {
			return u, true
		}
	}
	return nil, false
}

// BaixarMidia baixa o arquivo de uma mensagem recebida: GET /{media-id} dá o endereço temporário e GET nele, com o mesmo token, os
// bytes. Acima de max: whatsapp.ErrMidiaGrande. Conferir na primeira conexão real.
func (c *Cliente) BaixarMidia(ctx context.Context, cr Cred, midiaID string, max int) ([]byte, error) {
	const op = "o download do arquivo"
	if midiaID == "" || url.PathEscape(midiaID) != midiaID || strings.Contains(midiaID, "..") {
		return nil, &Erro{Op: op}
	}
	var m struct {
		URL     string `json:"url"`
		Tamanho int64  `json:"file_size"`
	}
	if err := c.json(ctx, http.MethodGet, c.caminho(midiaID), cr, op, nil, &m); err != nil {
		return nil, err
	}
	if m.Tamanho > int64(max) {
		return nil, whatsapp.ErrMidiaGrande
	}
	u, ok := c.destinoDeMidia(m.URL)
	if !ok {
		return nil, &Erro{Op: op + " (endereço recusado)"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &Erro{Op: op}
	}
	req.Header.Set("Authorization", "Bearer "+cr.Token)
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, &Erro{Op: op}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Erro{Status: resp.StatusCode, Op: op}
	}
	b, err := rede.LerCorpo(resp.Body, int64(max))
	if errors.Is(err, rede.ErrCorpoGrande) {
		return nil, whatsapp.ErrMidiaGrande
	}
	if err != nil || len(b) == 0 {
		return nil, &Erro{Status: resp.StatusCode, Op: op + " (conteúdo ilegível)"}
	}
	return b, nil
}
