package melhoria

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/arquivo"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// LeitorIssues lê issues do GitHub (só leitura). O cliente real é ClienteGitHub; os testes usam um falso.
type LeitorIssues interface {
	ListarIssues(ctx context.Context) ([]IssueGH, error)
	LerIssue(ctx context.Context, numero int) (IssueGH, error)
	ComentariosIssue(ctx context.Context, numero int) ([]ComentarioGH, error)
}

// ClienteConsole é o que a tela do console precisa do GitHub: criar e ler.
type ClienteConsole interface {
	GitHub
	LeitorIssues
}

const (
	validadeCache  = 60 * time.Second
	maxAnexo       = 3 << 20
	CodigoSemToken = "configuracao-pendente"
	MsgPendente    = "Configuração pendente: o token do GitHub para as melhorias ainda não foi configurado no servidor."
)

// Console é a tela «Melhorias» do console do dono: lista as issues do repositório (caixa única de melhorias), mostra o detalhe e
// registra ideias e bugs novos. O token fica só aqui no servidor; o navegador nunca o vê.
type Console struct {
	gh        ClienteConsole // nil = token ausente
	repo      string
	st        storage.Storage
	linkBase  string                      // endereço do console, para o link da imagem dentro da issue
	autorizar func(context.Context) error // só dono do produto; quem não é recebe 404
	Agora     func() time.Time
	lim       *limite.Limitador

	mu      sync.Mutex
	lista   []IssueGH
	listaEm time.Time
	cortada bool // a lista parou no teto de leitura
	velha   bool // houve escrita: ler de novo, sem perder a data da última leitura
	det     map[int]cacheDetalhe
}

type cacheDetalhe struct {
	em    time.Time
	issue IssueGH
	coms  []ComentarioGH
}

// NewConsole: gh nil (sem token) mantém a tela ligada, mas mostra «Configuração pendente». linkBase é o endereço público do console
// (https://console…); autorizar confere o dono do produto (o mesmo do restante do console).
func NewConsole(gh ClienteConsole, st storage.Storage, repo, linkBase string, autorizar func(context.Context) error) *Console {
	return &Console{gh: gh, st: st, repo: repo, linkBase: strings.TrimRight(linkBase, "/"), autorizar: autorizar, Agora: time.Now,
		lim: limite.NovoLimitador(limitePorHora, time.Hour), det: map[int]cacheDetalhe{}}
}

// ---------- status e tipo ----------

const (
	StatusNova         = "nova"
	StatusEmConstrucao = "em_construcao"
	StatusEmProducao   = "em_producao"
	StatusFechada      = "fechada"
)

// TemEtiqueta compara o nome da etiqueta sem diferenciar maiúsculas.
func TemEtiqueta(et []string, nome string) bool {
	for _, e := range et {
		if strings.EqualFold(e, nome) {
			return true
		}
	}
	return false
}

// StatusDe traduz estado + etiquetas para o status humano. «em-producao» vale mesmo com a issue ainda aberta; fechada sem essa etiqueta
// é «Fechada» (descartada ou resolvida sem deploy).
func StatusDe(estado string, et []string) string {
	switch {
	case TemEtiqueta(et, "em-producao"):
		return StatusEmProducao
	case estado == "closed":
		return StatusFechada
	case TemEtiqueta(et, "em-construcao"):
		return StatusEmConstrucao
	default:
		return StatusNova
	}
}

// TipoDe: sentry, bug ou ideia (nessa ordem de prioridade); sem nenhuma das três etiquetas vira «outro».
func TipoDe(et []string) string {
	for _, t := range []string{"sentry", "bug", "ideia"} {
		if TemEtiqueta(et, t) {
			return t
		}
	}
	return "outro"
}

// ---------- listar ----------

type MelhoriaItem struct {
	Numero       int       `json:"numero"`
	Titulo       string    `json:"titulo"`
	Tipo         string    `json:"tipo" enum:"ideia,bug,sentry,outro"`
	Status       string    `json:"status" enum:"nova,em_construcao,em_producao,fechada"`
	Etiquetas    []string  `json:"etiquetas"`
	Autor        string    `json:"autor"`
	Comentarios  int       `json:"comentarios"`
	CriadaEm     time.Time `json:"criada_em"`
	AtualizadaEm time.Time `json:"atualizada_em"`
	URL          string    `json:"url" doc:"Endereço da issue no GitHub"`
}

type MelhoriaContagem struct {
	Nova         int `json:"nova"`
	EmConstrucao int `json:"em_construcao"`
	EmProducao   int `json:"em_producao"`
	Fechada      int `json:"fechada"`
}

type MelhoriaLista struct {
	Configurado  bool             `json:"configurado" doc:"Falso: falta o token do GitHub no servidor (a tela exibe «Configuração pendente»)"`
	Disponivel   bool             `json:"disponivel" doc:"Falso: o GitHub não respondeu (a tela exibe o último resultado, se houver)"`
	Repo         string           `json:"repo"`
	AtualizadoEm *time.Time       `json:"atualizado_em,omitempty" doc:"Quando a lista foi lida do GitHub (cache de 60 s)"`
	Itens        []MelhoriaItem   `json:"itens"`
	Total        int              `json:"total" doc:"Quantas issues passam nos filtros"`
	Pagina       int              `json:"pagina"`
	PorPagina    int              `json:"por_pagina"`
	Contagem     MelhoriaContagem `json:"contagem" doc:"Por status, dentro do tipo e da busca escolhidos"`
}

type Filtro struct {
	Q, Tipo, Status string
	Pagina, PorPag  int
}

func (c *Console) dono(ctx context.Context) error {
	if c == nil || c.autorizar == nil {
		return apperr.NotFound("Recurso")
	}
	return c.autorizar(ctx)
}

func paraItem(i IssueGH) MelhoriaItem {
	return MelhoriaItem{Numero: i.Numero, Titulo: i.Titulo, Tipo: TipoDe(i.Etiquetas), Status: StatusDe(i.Estado, i.Etiquetas), Etiquetas: i.Etiquetas, Autor: i.Autor,
		Comentarios: i.Comentarios, CriadaEm: i.CriadaEm, AtualizadaEm: i.AtualizadaEm, URL: i.URL}
}

// issues devolve a lista em cache (60 s). Se o GitHub falha e há cópia antiga, devolve a antiga com ok=false.
func (c *Console) issues(ctx context.Context) (lista []IssueGH, em time.Time, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lista != nil && !c.velha && c.Agora().Sub(c.listaEm) < validadeCache {
		return c.lista, c.listaEm, true
	}
	novas, cortada, err := c.listarTodas(ctx)
	if err != nil {
		slog.WarnContext(ctx, "console melhorias: GitHub indisponível", "erro", err.Error())
		return c.lista, c.listaEm, false
	}
	c.lista, c.listaEm, c.cortada, c.velha = novas, c.Agora(), cortada, false
	return c.lista, c.listaEm, true
}

func (c *Console) Listar(ctx context.Context, f Filtro) (MelhoriaLista, error) {
	if err := c.dono(ctx); err != nil {
		return MelhoriaLista{}, err
	}
	out := MelhoriaLista{Repo: c.repo, Itens: []MelhoriaItem{}, Pagina: f.Pagina, PorPagina: f.PorPag}
	if out.Pagina < 1 {
		out.Pagina = 1
	}
	if out.PorPagina < 1 {
		out.PorPagina = 25
	}
	if c.gh == nil {
		return out, nil
	}
	out.Configurado = true
	lista, em, ok := c.issues(ctx)
	out.Disponivel = ok
	if !em.IsZero() {
		out.AtualizadoEm = &em
	}
	q := strings.ToLower(strings.TrimSpace(f.Q))
	var passam []MelhoriaItem
	for _, i := range lista {
		it := paraItem(i)
		if f.Tipo != "" && it.Tipo != f.Tipo {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(i.Titulo+" "+i.Corpo), q) && q != "#"+strconv.Itoa(i.Numero) && q != strconv.Itoa(i.Numero) {
			continue
		}
		switch it.Status {
		case StatusNova:
			out.Contagem.Nova++
		case StatusEmConstrucao:
			out.Contagem.EmConstrucao++
		case StatusEmProducao:
			out.Contagem.EmProducao++
		case StatusFechada:
			out.Contagem.Fechada++
		}
		if f.Status != "" && it.Status != f.Status {
			continue
		}
		passam = append(passam, it)
	}
	sort.SliceStable(passam, func(a, b int) bool { return passam[a].CriadaEm.After(passam[b].CriadaEm) })
	out.Total = len(passam)
	ini := (out.Pagina - 1) * out.PorPagina //janela:ok a lista vem da API do GitHub (já em memória), não de uma consulta SQL
	if ini < len(passam) {
		fim := min(ini+out.PorPagina, len(passam))
		out.Itens = passam[ini:fim]
	}
	return out, nil
}

// ---------- detalhe ----------

type MelhoriaComentario struct {
	Autor    string    `json:"autor"`
	Corpo    string    `json:"corpo" doc:"Texto puro (Markdown do GitHub, sem renderizar)"`
	CriadoEm time.Time `json:"criado_em"`
}

type MelhoriaDetalhe struct {
	MelhoriaItem
	Corpo            string               `json:"corpo" doc:"Texto puro (Markdown do GitHub, sem renderizar)"`
	ListaComentarios []MelhoriaComentario `json:"lista_comentarios"`
}

func (c *Console) Detalhe(ctx context.Context, numero int) (MelhoriaDetalhe, error) {
	if err := c.dono(ctx); err != nil {
		return MelhoriaDetalhe{}, err
	}
	if c.gh == nil {
		return MelhoriaDetalhe{}, apperr.Conflict(MsgPendente)
	}
	c.mu.Lock()
	if d, ok := c.det[numero]; ok && c.Agora().Sub(d.em) < validadeCache {
		c.mu.Unlock()
		return montarDetalhe(d), nil
	}
	c.mu.Unlock()
	i, err := c.gh.LerIssue(ctx, numero)
	if errors.Is(err, ErrIssueNaoEncontrada) {
		return MelhoriaDetalhe{}, apperr.NotFound("Melhoria")
	}
	if err != nil {
		return MelhoriaDetalhe{}, err
	}
	var coms []ComentarioGH
	if i.Comentarios > 0 {
		if coms, err = c.gh.ComentariosIssue(ctx, numero); err != nil {
			return MelhoriaDetalhe{}, err
		}
	}
	d := cacheDetalhe{em: c.Agora(), issue: i, coms: coms}
	c.mu.Lock()
	for k, v := range c.det {
		if c.Agora().Sub(v.em) >= validadeCache {
			delete(c.det, k)
		}
	}
	c.det[numero] = d
	c.mu.Unlock()
	return montarDetalhe(d), nil
}

func montarDetalhe(d cacheDetalhe) MelhoriaDetalhe {
	out := MelhoriaDetalhe{MelhoriaItem: paraItem(d.issue), Corpo: d.issue.Corpo, ListaComentarios: []MelhoriaComentario{}}
	for _, cm := range d.coms {
		out.ListaComentarios = append(out.ListaComentarios, MelhoriaComentario(cm))
	}
	return out
}

// ---------- nova ideia ----------

type MelhoriaNova struct {
	Tipo         string `json:"tipo" enum:"ideia,bug"`
	Titulo       string `json:"titulo" minLength:"3" maxLength:"120"`
	Descricao    string `json:"descricao" maxLength:"4000" required:"false"`
	ImagemBase64 string `json:"imagem_base64,omitempty" doc:"Print opcional (PNG, JPEG, WebP ou GIF, até 3 MB), em base64 sem prefixo data:" maxLength:"4400000"`
}

type MelhoriaCriada struct {
	Numero int    `json:"numero"`
	URL    string `json:"url"`
	Imagem string `json:"imagem,omitempty" doc:"Nome da captura de tela salva (abre apenas no console)"`
}

var tiposImagem = []struct {
	ext, mime string
	cabeca    []byte
}{
	{"png", "image/png", []byte("\x89PNG\r\n\x1a\n")},
	{"jpg", "image/jpeg", []byte("\xff\xd8\xff")},
	{"gif", "image/gif", []byte("GIF8")},
}

// tipoImagem confere os bytes (nunca o que o cliente diz): WebP é «RIFF....WEBP».
func tipoImagem(b []byte) (ext, mime string, ok bool) {
	for _, t := range tiposImagem {
		if bytes.HasPrefix(b, t.cabeca) {
			return t.ext, t.mime, true
		}
	}
	if len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "webp", "image/webp", true
	}
	return "", "", false
}

var reNomeAnexo = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.(png|jpg|gif|webp|mp3|m4a|ogg|wav|webm)$`)

func (c *Console) Criar(ctx context.Context, in MelhoriaNova) (MelhoriaCriada, error) {
	if err := c.dono(ctx); err != nil {
		return MelhoriaCriada{}, err
	}
	if c.gh == nil {
		return MelhoriaCriada{}, apperr.ConflictCode(CodigoSemToken, MsgPendente)
	}
	f := apperr.Fields{}
	if in.Tipo != "ideia" && in.Tipo != "bug" {
		f.Add("tipo", "Escolha ideia ou bug.")
	}
	titulo := strings.TrimSpace(Sanitizar(texto.Espacos(in.Titulo)))
	if len([]rune(titulo)) < 3 {
		f.Add("titulo", "Informe um título com pelo menos 3 caracteres.")
	}
	img, ext := LerImagem(f, "imagem_base64", in.ImagemBase64)
	if err := f.Err(); err != nil {
		return MelhoriaCriada{}, err
	}
	if _, ok := c.lim.Permitir("criar"); !ok {
		return MelhoriaCriada{}, apperr.TooManyRequests(MsgLimite, time.Hour)
	}
	var nome string
	if img != nil {
		if c.st == nil {
			return MelhoriaCriada{}, errors.New("armazenamento de arquivos não configurado")
		}
		nome = uuid.NewString() + "." + ext
		if err := c.st.Put(ctx, ChaveAnexo(nome), img); err != nil {
			return MelhoriaCriada{}, err
		}
	}
	corpo := recortar(Sanitizar(strings.TrimSpace(in.Descricao)), maxCorpo)
	if corpo == "" {
		corpo = "(sem descrição)"
	}
	if nome != "" {
		corpo += "\n\nPrint: " + c.linkBase + "/#melhorias?anexo=" + nome + " _(acesso exclusivo do dono, conectado ao console)_"
	}
	corpo += "\n\n---\n_Enviado pela tela Melhorias do console do dono (MEL-02). Tipo: " + in.Tipo + "._"
	n, err := c.gh.CriarIssue(ctx, recortar(titulo, maxTitulo), corpo, []string{in.Tipo})
	if err != nil {
		slog.WarnContext(ctx, "console melhorias: o GitHub recusou a issue", "erro", err.Error())
		if nome != "" {
			storage.Remover(ctx, c.st, ChaveAnexo(nome), "melhorias.print_sem_issue")
		}
		return MelhoriaCriada{}, apperr.Conflict(MsgFalha)
	}
	c.esquecerLista()
	return MelhoriaCriada{Numero: n, URL: "https://github.com/" + c.repo + "/issues/" + strconv.Itoa(n), Imagem: nome}, nil
}

// ChaveAnexo é onde fica, no armazenamento, um print ou áudio guardado pelo console; Imagem só serve o que está aqui.
func ChaveAnexo(nome string) string { return "melhorias/" + nome }

// Imagem devolve um print (ou o áudio de uma ideia) guardado. O nome é conferido por padrão (sem «..» nem barras) e só o dono chega aqui.
func (c *Console) Imagem(ctx context.Context, nome string) (dados []byte, mime string, err error) {
	if err := c.dono(ctx); err != nil {
		return nil, "", err
	}
	if !reNomeAnexo.MatchString(nome) || c.st == nil {
		return nil, "", apperr.NotFound("Anexo")
	}
	b, err := c.st.Get(ctx, ChaveAnexo(nome))
	if err != nil {
		return nil, "", apperr.NotFound("Anexo")
	}
	if _, m, ok := tipoImagem(b); ok {
		return b, m, nil
	}
	if m, _, ok := tipoAudio(b); ok {
		return b, m, nil
	}
	return nil, "", apperr.NotFound("Anexo")
}

// LerImagem e LerAudio conferem um anexo recebido em base64 pelos bytes (nunca pelo nome) e pelo teto de 3 MB. Vazio = sem anexo;
// o que não serve vira erro no campo.
func LerImagem(f apperr.Fields, campo, b64 string) (dados []byte, ext string) {
	return lerAnexo(f, campo, b64, "A imagem", "Envie uma imagem PNG, JPEG, WebP ou GIF.", func(b []byte) (string, string, bool) {
		ext, mime, ok := tipoImagem(b)
		return mime, ext, ok
	})
}

// LerAudio aceita só os formatos que o navegador reproduz (WebM, Ogg, M4A, WAV e MP3).
func LerAudio(f apperr.Fields, campo, b64 string) (dados []byte, ext string) {
	return lerAnexo(f, campo, b64, "O áudio", "Envie um áudio MP3, M4A, OGG, WAV ou WebM.", tipoAudio)
}

func lerAnexo(f apperr.Fields, campo, b64, rotulo, recusa string, tipo func([]byte) (string, string, bool)) ([]byte, string) {
	if b64 == "" {
		return nil, ""
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	switch {
	case err != nil:
		f.Add(campo, rotulo+" não está em base64 válido.")
	case len(b) > maxAnexo:
		f.Add(campo, rotulo+" excede 3 MB.")
	default:
		if _, ext, ok := tipo(b); ok {
			return b, ext
		}
		f.Add(campo, recusa)
	}
	return nil, ""
}

// tipoAudio usa o reconhecimento único de arquivos recebidos, que já recusa vídeo e foto no mesmo invólucro do áudio.
func tipoAudio(b []byte) (mime, ext string, ok bool) {
	mime, ext, ok = arquivo.Recebido(b, "")
	switch mime {
	case "audio/webm", "audio/ogg", "audio/mp4", "audio/wav", "audio/mpeg":
		return mime, strings.TrimPrefix(ext, "."), ok
	}
	return "", "", false
}
