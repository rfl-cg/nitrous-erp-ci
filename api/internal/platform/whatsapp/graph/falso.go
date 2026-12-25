package graph

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"nitrous/api/internal/platform/falsos"
)

// FalsoGraph é a Graph API da Meta de mentira, em memória, para os testes Go e o E2E: fala o mesmo HTTP do real (mensagens, mídia, número e
// modelos) e aplica as regras que importam ao Nitrous: token do cabeçalho Authorization, janela de 24 h (mensagem livre fora dela é
// recusada com o código 131047) e modelo aprovado com o número certo de variáveis. Nunca é montado em produção (a configuração recusa
// NITROUS_WHATSAPP_GRAPH_FALSO lá) e nada aqui fala com a rede.
type FalsoGraph struct {
	falsos.Falhas
	mu sync.Mutex

	Token         string // padrão e2e-meta-token
	PhoneNumberID string // padrão 100200300100
	WABAID        string // padrão 900800700600
	Numero        Numero
	ModelosLista  []ModeloMeta
	// ExigirJanela: mensagem livre só para quem escreveu nas últimas 24 h (AbrirJanela); padrão ligado, como a Meta.
	ExigirJanela bool
	// extras: outros números (e WABAs) da mesma conta, para testar empresa com mais de um número (AdicionarNumero).
	extras map[string]string

	enviadas  []FalsoEnviada
	janelas   map[string]bool
	midias    map[string]int
	recebidas map[string][]byte // arquivos que o «cliente» mandou, por id de mídia (ReceberMidia)
	chamadas  map[string]int
	seq       int
}

// FalsoEnviada é uma mensagem aceita pelo falso.
type FalsoEnviada struct {
	ID        string
	Para      string
	Tipo      string // text, document, image, template
	Texto     string
	Modelo    string
	Idioma    string
	Variaveis []string
	MidiaID   string
	De        string // phone_number_id que enviou
	Token     string // só para os testes provarem que a credencial da empresa certa foi usada
}

func NovoFalso() *FalsoGraph {
	f := &FalsoGraph{Token: "e2e-meta-token", PhoneNumberID: "100200300100", WABAID: "900800700600", ExigirJanela: true}
	f.Numero = Numero{ID: f.PhoneNumberID, NumeroExibicao: "+55 75 99999-0000", NomeVerificado: "Loja Exemplo", Qualidade: "GREEN"}
	f.Reiniciar()
	return f
}

// Reiniciar limpa o estado (token, ids e modelos voltam ao padrão).
func (f *FalsoGraph) Reiniciar() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.extras = map[string]string{}
	f.enviadas, f.janelas, f.midias, f.chamadas, f.seq = nil, map[string]bool{}, map[string]int{}, map[string]int{}, 0
	f.recebidas = map[string][]byte{}
	f.ModelosLista = []ModeloMeta{
		{Nome: "pedido_enviado", Idioma: "pt_BR", Situacao: "APPROVED", Categoria: "UTILITY", Componente: []ComponenteM{{Tipo: "BODY", Texto: "Olá {{1}}, o seu pedido {{2}} foi enviado."}}},
		{Nome: "pedido_pdf", Idioma: "pt_BR", Situacao: "APPROVED", Categoria: "UTILITY", Componente: []ComponenteM{{Tipo: "HEADER", Formato: "DOCUMENT"}, {Tipo: "BODY", Texto: "Olá {{1}}, segue o seu pedido."}}},
		{Nome: "oferta_natal", Idioma: "pt_BR", Situacao: "APPROVED", Categoria: "MARKETING", Componente: []ComponenteM{{Tipo: "BODY", Texto: "Olá {{1}}! Ofertas de Natal na loja."}}},
		{Nome: "em_analise", Idioma: "pt_BR", Situacao: "PENDING", Categoria: "UTILITY", Componente: []ComponenteM{{Tipo: "BODY", Texto: "Texto em análise."}}},
	}
	f.Falhas.FalharProximas(0, 0)
}

// ReceberMidia guarda um arquivo que o cliente «mandou»: GET /{versao}/{id} devolve o endereço e o endereço devolve os bytes.
func (f *FalsoGraph) ReceberMidia(id string, dados []byte) {
	f.mu.Lock()
	f.recebidas[id] = dados
	f.mu.Unlock()
}

func (f *FalsoGraph) recebida(id string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.recebidas[id]
	return b, ok
}

// AdicionarNumero faz o falso aceitar mais um número e o seu WABA (mesmo token), como uma conta Meta com dois números.
func (f *FalsoGraph) AdicionarNumero(phoneNumberID, waba string) {
	f.mu.Lock()
	f.extras[phoneNumberID] = waba
	f.mu.Unlock()
}

// numeroConhecido e wabaConhecido: o do padrão ou um dos acrescentados. Chamar sem f.mu.
func (f *FalsoGraph) numeroConhecido(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, extra := f.extras[id]
	return id == f.PhoneNumberID || extra
}

func (f *FalsoGraph) wabaConhecido(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == f.WABAID {
		return true
	}
	for _, w := range f.extras {
		if w == id {
			return true
		}
	}
	return false
}

// AbrirJanela marca que o número (só dígitos) escreveu agora: mensagem livre para ele passa a valer.
func (f *FalsoGraph) AbrirJanela(numero string) {
	f.mu.Lock()
	f.janelas[numero] = true
	f.mu.Unlock()
}

// FecharJanela é o contrário (a conversa passou de 24 h).
func (f *FalsoGraph) FecharJanela(numero string) {
	f.mu.Lock()
	delete(f.janelas, numero)
	f.mu.Unlock()
}

// Enviadas devolve uma cópia do que o falso aceitou.
func (f *FalsoGraph) Enviadas() []FalsoEnviada {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]FalsoEnviada(nil), f.enviadas...)
}

// Contagem diz quantas vezes a operação foi chamada: mensagens, midia, numero, modelos.
func (f *FalsoGraph) Contagem(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.chamadas[op]
}

func (f *FalsoGraph) erro(w http.ResponseWriter, status, codigo int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "type": "OAuthException", "code": codigo, "fbtrace_id": "falso"}})
}

func (f *FalsoGraph) ok(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// ServeHTTP responde em /{versao}/{id}/messages, /{versao}/{id}/media, /{versao}/{id}/message_templates e /{versao}/{id}.
func (f *FalsoGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(partes) < 2 {
		f.erro(w, http.StatusNotFound, 100, "caminho desconhecido")
		return
	}
	f.mu.Lock()
	token := f.Token
	f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+token {
		f.erro(w, http.StatusUnauthorized, codigoTokenInvalido, "token inválido")
		return
	}
	if st, falhou := f.Falhas.Falhar(); falhou {
		f.erro(w, st, 1, "falha programada")
		return
	}
	id, resto := partes[1], partes[2:]
	switch {
	case len(resto) == 0 && r.Method == http.MethodGet:
		if b, ok := f.recebida(id); ok {
			// o endereço é absoluto, como o da Meta, e volta para o próprio falso (RequestURI guarda o prefixo em que ele está montado)
			f.ok(w, map[string]any{"id": id, "file_size": len(b), "url": "http://" + r.Host + strings.TrimSuffix(r.RequestURI, "/") + "/conteudo"})
			return
		}
		f.numero(w, id)
	case len(resto) == 1 && resto[0] == "conteudo" && r.Method == http.MethodGet:
		b, ok := f.recebida(id)
		if !ok {
			f.erro(w, http.StatusNotFound, 100, "mídia desconhecida")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(b)
	case len(resto) == 1 && resto[0] == "messages" && r.Method == http.MethodPost:
		f.mensagem(w, r, id, token)
	case len(resto) == 1 && resto[0] == "media" && r.Method == http.MethodPost:
		f.midia(w, r, id)
	case len(resto) == 1 && resto[0] == "message_templates" && r.Method == http.MethodGet:
		f.modelos(w, r, id)
	default:
		f.erro(w, http.StatusNotFound, 100, "operação desconhecida")
	}
}

func (f *FalsoGraph) numero(w http.ResponseWriter, id string) {
	f.mu.Lock()
	f.chamadas["numero"]++
	n := f.Numero
	f.mu.Unlock()
	if !f.numeroConhecido(id) {
		f.erro(w, http.StatusBadRequest, 100, "número desconhecido")
		return
	}
	f.ok(w, n)
}

func (f *FalsoGraph) modelos(w http.ResponseWriter, r *http.Request, id string) {
	f.mu.Lock()
	f.chamadas["modelos"]++
	lista := append([]ModeloMeta(nil), f.ModelosLista...)
	f.mu.Unlock()
	if !f.wabaConhecido(id) {
		f.erro(w, http.StatusBadRequest, 100, "WABA desconhecido")
		return
	}
	limite, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limite <= 0 {
		limite = 25
	}
	ini, _ := strconv.Atoi(r.URL.Query().Get("after"))
	fim := min(ini+limite, len(lista))
	ini = min(ini, fim)
	saida := map[string]any{"data": lista[ini:fim]}
	if fim < len(lista) {
		saida["paging"] = map[string]any{"cursors": map[string]any{"after": strconv.Itoa(fim)}, "next": "proxima"}
	}
	f.ok(w, saida)
}

func (f *FalsoGraph) midia(w http.ResponseWriter, r *http.Request, id string) {
	if !f.numeroConhecido(id) {
		f.erro(w, http.StatusBadRequest, 100, "número desconhecido")
		return
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil || r.FormValue("messaging_product") != "whatsapp" {
		f.erro(w, http.StatusBadRequest, 100, "multipart inválido")
		return
	}
	arq, _, err := r.FormFile("file")
	if err != nil {
		f.erro(w, http.StatusBadRequest, 100, "sem arquivo")
		return
	}
	defer arq.Close()
	n, _ := io.Copy(io.Discard, arq)
	f.mu.Lock()
	f.chamadas["midia"]++
	f.seq++
	mid := fmt.Sprintf("media-%d", f.seq)
	f.midias[mid] = int(n)
	f.mu.Unlock()
	f.ok(w, map[string]any{"id": mid})
}

func (f *FalsoGraph) mensagem(w http.ResponseWriter, r *http.Request, id, token string) {
	f.mu.Lock()
	f.chamadas["mensagens"]++
	f.mu.Unlock()
	if !f.numeroConhecido(id) {
		f.erro(w, http.StatusBadRequest, 100, "número desconhecido")
		return
	}
	var c struct {
		Para     string                 `json:"to"`
		Tipo     string                 `json:"type"`
		Produto  string                 `json:"messaging_product"`
		Texto    *struct{ Body string } `json:"text"`
		Document *struct {
			ID      string `json:"id"`
			Caption string `json:"caption"`
		} `json:"document"`
		Image *struct {
			ID      string `json:"id"`
			Caption string `json:"caption"`
		} `json:"image"`
		Template *struct {
			Nome   string `json:"name"`
			Idioma struct {
				Code string `json:"code"`
			} `json:"language"`
			Componentes []struct {
				Tipo   string `json:"type"`
				Params []struct {
					Texto    string `json:"text"`
					Document *struct {
						ID string `json:"id"`
					} `json:"document"`
				} `json:"parameters"`
			} `json:"components"`
		} `json:"template"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&c); err != nil || c.Produto != "whatsapp" || c.Para == "" {
		f.erro(w, http.StatusBadRequest, 100, "corpo inválido")
		return
	}
	reg := FalsoEnviada{De: id, Para: c.Para, Tipo: c.Tipo, Token: token}
	f.mu.Lock()
	janela := f.janelas[c.Para]
	exigir := f.ExigirJanela
	modelos := append([]ModeloMeta(nil), f.ModelosLista...)
	f.mu.Unlock()
	switch c.Tipo {
	case "text":
		if c.Texto == nil || c.Texto.Body == "" {
			f.erro(w, http.StatusBadRequest, 100, "texto vazio")
			return
		}
		reg.Texto = c.Texto.Body
	case "document":
		if c.Document == nil || c.Document.ID == "" {
			f.erro(w, http.StatusBadRequest, 100, "documento sem mídia")
			return
		}
		reg.MidiaID, reg.Texto = c.Document.ID, c.Document.Caption
	case "image":
		if c.Image == nil || c.Image.ID == "" {
			f.erro(w, http.StatusBadRequest, 100, "imagem sem mídia")
			return
		}
		reg.MidiaID, reg.Texto = c.Image.ID, c.Image.Caption
	case "template":
		if c.Template == nil {
			f.erro(w, http.StatusBadRequest, 100, "modelo ausente")
			return
		}
		var achado *ModeloMeta
		for i := range modelos {
			if modelos[i].Nome == c.Template.Nome && modelos[i].Idioma == c.Template.Idioma.Code && modelos[i].Aprovado() {
				achado = &modelos[i]
			}
		}
		if achado == nil {
			f.erro(w, http.StatusNotFound, codigoModeloNaoExiste, "modelo não encontrado ou não aprovado")
			return
		}
		reg.Modelo, reg.Idioma = c.Template.Nome, c.Template.Idioma.Code
		for _, comp := range c.Template.Componentes {
			for _, p := range comp.Params {
				switch {
				case comp.Tipo == "body":
					reg.Variaveis = append(reg.Variaveis, p.Texto)
				case comp.Tipo == "header" && p.Document != nil:
					reg.MidiaID = p.Document.ID
				}
			}
		}
		if len(reg.Variaveis) != achado.NumVariaveis() || (achado.ExigeDocumento() && reg.MidiaID == "") {
			f.erro(w, http.StatusBadRequest, codigoParametrosModelo, "parâmetros do modelo não conferem")
			return
		}
	default:
		f.erro(w, http.StatusBadRequest, 100, "tipo não suportado")
		return
	}
	if c.Tipo != "template" && exigir && !janela {
		f.erro(w, http.StatusBadRequest, codigoForaDaJanela, "fora da janela de 24 horas")
		return
	}
	f.mu.Lock()
	f.seq++
	reg.ID = fmt.Sprintf("wamid.falso-%d", f.seq)
	f.enviadas = append(f.enviadas, reg)
	f.mu.Unlock()
	f.ok(w, map[string]any{"messaging_product": "whatsapp", "contacts": []map[string]any{{"input": c.Para, "wa_id": c.Para}}, "messages": []map[string]any{{"id": reg.ID}}})
}
