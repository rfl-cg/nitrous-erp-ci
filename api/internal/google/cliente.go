// Package google é a ligação do Nitrous com o Google Agenda e o Google Planilhas (CON-08).
//
// A agenda da pessoa aparece num calendário «Nitrous» criado por nós na conta Google dela; o que ela marca no calendário principal volta
// só como «Ocupado» (horário, sem título, convidados nem descrição: a consulta de livre/ocupado do Google nem os devolve). Um relatório
// agendado pode, além do e-mail, atualizar uma planilha Google.
//
// Escopos mínimos e nenhum de leitura de conteúdo: calendar.app.created (só os calendários que o Nitrous criou), calendar.freebusy (só
// livre/ocupado) e drive.file (só as planilhas que o Nitrous criou). A autorização, os tokens cifrados e a renovação são os da Central
// de integrações (CON-09, integracoes/emailoauth); sem client id e secret do Google o recurso fica desligado e o cartão diz o que falta.
package google

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
)

const (
	urlPadraoAPI = "https://www.googleapis.com"
	urlPadraoSh  = "https://sheets.googleapis.com"
	fusoCalend   = "America/Sao_Paulo"
)

// ErroAPI é uma resposta de erro do provedor (Google ou Microsoft). A mensagem vai ao log e à tela, nunca com token.
type ErroAPI struct {
	Status  int
	Msg     string
	Servico string // «Google» ou «Outlook»; vazio vale Google
	Razao   string // «reason» do Google (rateLimitExceeded…); o limite de uso do Google Agenda vem como 403, não só 429
}

func (e *ErroAPI) Error() string {
	servico := e.Servico
	if servico == "" {
		servico = "Google"
	}
	return fmt.Sprintf("o %s respondeu HTTP %d: %s", servico, e.Status, e.Msg)
}

// NaoAutorizado: o acesso foi recusado (token vencido ou revogado). Quem chama renova uma vez e tenta de novo.
func (e *ErroAPI) NaoAutorizado() bool { return e.Status == http.StatusUnauthorized }

// JaExiste: o evento com este id já foi criado antes (a chamada anterior chegou ao Google, mas o Nitrous não soube).
func (e *ErroAPI) JaExiste() bool { return e.Status == http.StatusConflict }

// Sumiu: o calendário, o evento ou a planilha foi apagado do lado do Google.
func (e *ErroAPI) Sumiu() bool { return e.Status == http.StatusNotFound || e.Status == http.StatusGone }

// Temporario: vale tentar de novo na próxima rodada (limite de uso ou indisponibilidade do Google).
func (e *ErroAPI) Temporario() bool {
	if e.Status == http.StatusForbidden {
		switch e.Razao {
		case "rateLimitExceeded", "userRateLimitExceeded", "quotaExceeded", "dailyLimitExceeded":
			return true
		}
	}
	return e.Status == http.StatusTooManyRequests || e.Status >= 500
}

// Cliente fala com as APIs do Google com o acesso (access token) que a Central entrega já renovado. Não guarda estado.
type Cliente struct {
	http                   *http.Client
	baseAgenda, baseSheets string
}

// Config só muda os endereços fora de produção (o servidor falso dos testes).
type Config struct {
	Producao bool
	// URLTeste é a raiz do falso (as rotas /calendar/v3 e /v4 ficam sob ela); ignorada em produção.
	URLTeste string
	HTTP     *http.Client
}

func NovoCliente(cfg Config) *Cliente {
	h := cfg.HTTP
	if h == nil {
		h = rede.ClienteHostFixo(20 * time.Second)
	}
	return &Cliente{http: h, baseAgenda: rede.URLDeAPI(cfg.Producao, cfg.URLTeste, urlPadraoAPI), baseSheets: rede.URLDeAPI(cfg.Producao, cfg.URLTeste, urlPadraoSh)}
}

// Evento é o que vai para o calendário «Nitrous».
type Evento struct {
	ID                       string // id do evento no Google (a-v e 0-9): quem escolhe é o Nitrous, então repetir a chamada nunca duplica
	Titulo, Descricao, Local string
	Inicio, Fim              time.Time
	DiaTodo                  bool
	Dia                      string // AAAA-MM-DD, nos eventos de dia todo
}

// Faixa é um intervalo ocupado do calendário principal.
type Faixa struct{ Inicio, Fim time.Time }

func (c *Cliente) chamar(ctx context.Context, acesso, metodo, endereco string, corpo, saida any) error {
	return chamarAPI(ctx, c.http, "Google", acesso, metodo, endereco, nil, corpo, saida)
}

// chamarAPI é a chamada HTTP comum dos clientes de calendário (Google e Microsoft Graph): JSON, Bearer, corpo limitado e erro padronizado
// em *ErroAPI (o motor de sincronia decide pelo status, nunca pelo texto). servico é o nome que aparece nas mensagens.
func chamarAPI(ctx context.Context, h *http.Client, servico, acesso, metodo, endereco string, cabecalhos map[string]string, corpo, saida any) error {
	var rd *bytes.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, endereco, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+acesso)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range cabecalhos {
		req.Header.Set(k, v)
	}
	resp, err := h.Do(req)
	if err != nil {
		return errors.New("não foi possível falar com o " + servico)
	}
	defer resp.Body.Close()
	raw, _ := rede.LerResposta(resp, 4<<20) // corpo ilegível fica vazio: o status decide
	if resp.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
				Errors  []struct {
					Reason string `json:"reason"`
				} `json:"errors"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e) //json:ok resposta de erro do provedor: corpo torto deixa a mensagem vazia e o status decide
		ea := &ErroAPI{Status: resp.StatusCode, Msg: strings.TrimSpace(e.Error.Message), Servico: servico}
		if len(e.Error.Errors) > 0 {
			ea.Razao = e.Error.Errors[0].Reason
		}
		return ea
	}
	if saida != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, saida); err != nil {
			return errors.New("o " + servico + " devolveu uma resposta ilegível")
		}
	}
	return nil
}

// CriarCalendario cria o calendário «Nitrous» na conta (escopo calendar.app.created) e devolve o id.
func (c *Cliente) CriarCalendario(ctx context.Context, acesso, nome string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.chamar(ctx, acesso, http.MethodPost, c.baseAgenda+"/calendar/v3/calendars", map[string]string{"summary": nome, "timeZone": fusoCalend}, &out)
	if err == nil && out.ID == "" {
		return "", errors.New("o Google não devolveu o id do calendário")
	}
	return out.ID, err
}

// ExisteCalendario diz se o calendário ainda existe (a pessoa pode tê-lo apagado no Google).
func (c *Cliente) ExisteCalendario(ctx context.Context, acesso, id string) (bool, error) {
	err := c.chamar(ctx, acesso, http.MethodGet, c.baseAgenda+"/calendar/v3/calendars/"+url.PathEscape(id), nil, nil)
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() {
		return false, nil
	}
	return err == nil, err
}

func corpoEvento(ev Evento) map[string]any {
	m := map[string]any{"summary": ev.Titulo, "description": ev.Descricao, "location": ev.Local}
	if ev.ID != "" {
		m["id"] = ev.ID
	}
	if ev.DiaTodo {
		fim := ev.Dia
		if d, okData := br.DataISO(ev.Dia); okData {
			fim = d.AddDate(0, 0, 1).Format(time.DateOnly) // o fim do dia todo é exclusivo
		}
		m["start"], m["end"] = map[string]string{"date": ev.Dia}, map[string]string{"date": fim}
		return m
	}
	fim := ev.Fim
	if fim.IsZero() || !fim.After(ev.Inicio) {
		fim = ev.Inicio.Add(30 * time.Minute)
	}
	m["start"] = map[string]string{"dateTime": ev.Inicio.UTC().Format(time.RFC3339), "timeZone": fusoCalend}
	m["end"] = map[string]string{"dateTime": fim.UTC().Format(time.RFC3339), "timeZone": fusoCalend}
	return m
}

// ApagarCalendario remove o calendário «Nitrous» (e os eventos dele) da conta; o que já não existe conta como removido.
func (c *Cliente) ApagarCalendario(ctx context.Context, acesso, id string) error {
	err := c.chamar(ctx, acesso, http.MethodDelete, c.baseAgenda+"/calendar/v3/calendars/"+url.PathEscape(id), nil, nil)
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() {
		return nil
	}
	return err
}

// InserirEvento cria o evento e devolve o id dele no Google. Com ev.ID já usado, o Google responde 409 (Jaexiste).
func (c *Cliente) InserirEvento(ctx context.Context, acesso, calendario string, ev Evento) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.chamar(ctx, acesso, http.MethodPost, c.baseAgenda+"/calendar/v3/calendars/"+url.PathEscape(calendario)+"/events", corpoEvento(ev), &out)
	if err == nil && out.ID == "" {
		return "", errors.New("o Google não devolveu o id do evento")
	}
	return out.ID, err
}

// AtualizarEvento troca o conteúdo do evento (o mesmo id: não duplica).
func (c *Cliente) AtualizarEvento(ctx context.Context, acesso, calendario, id string, ev Evento) error {
	return c.chamar(ctx, acesso, http.MethodPut, c.baseAgenda+"/calendar/v3/calendars/"+url.PathEscape(calendario)+"/events/"+url.PathEscape(id), corpoEvento(ev), nil)
}

// ApagarEvento remove o evento; o que já não existe conta como removido.
func (c *Cliente) ApagarEvento(ctx context.Context, acesso, calendario, id string) error {
	err := c.chamar(ctx, acesso, http.MethodDelete, c.baseAgenda+"/calendar/v3/calendars/"+url.PathEscape(calendario)+"/events/"+url.PathEscape(id), nil, nil)
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() {
		return nil
	}
	return err
}

// Ocupado consulta só livre/ocupado do calendário principal da pessoa (escopo calendar.freebusy): o Google devolve os intervalos, sem
// título, convidados nem descrição. O calendário «Nitrous» não é o principal, então o que enviamos não volta como ocupado.
func (c *Cliente) Ocupado(ctx context.Context, acesso string, de, ate time.Time) ([]Faixa, error) {
	var out struct {
		Calendars map[string]struct {
			Busy []struct {
				Start time.Time `json:"start"`
				End   time.Time `json:"end"`
			} `json:"busy"`
		} `json:"calendars"`
	}
	in := map[string]any{"timeMin": de.UTC().Format(time.RFC3339), "timeMax": ate.UTC().Format(time.RFC3339), "timeZone": fusoCalend, "items": []map[string]string{{"id": "primary"}}}
	if err := c.chamar(ctx, acesso, http.MethodPost, c.baseAgenda+"/calendar/v3/freeBusy", in, &out); err != nil {
		return nil, err
	}
	var faixas []Faixa
	for _, b := range out.Calendars["primary"].Busy {
		if b.End.After(b.Start) {
			faixas = append(faixas, Faixa{b.Start, b.End})
		}
	}
	return faixas, nil
}

// CriarPlanilha cria uma planilha vazia (escopo drive.file: o Nitrous só enxerga as que criou) e devolve o id e o endereço.
func (c *Cliente) CriarPlanilha(ctx context.Context, acesso, titulo string) (id, endereco string, err error) {
	var out struct {
		ID  string `json:"spreadsheetId"`
		URL string `json:"spreadsheetUrl"`
	}
	err = c.chamar(ctx, acesso, http.MethodPost, c.baseSheets+"/v4/spreadsheets", map[string]any{"properties": map[string]string{"title": titulo, "locale": "pt_BR", "timeZone": fusoCalend}}, &out)
	if err == nil && out.ID == "" {
		return "", "", errors.New("o Google não devolveu o id da planilha")
	}
	return out.ID, out.URL, err
}

// linhasPorLote mantém cada chamada abaixo dos 2 MB que o Google recomenda.
const linhasPorLote = 1500

// EscreverPlanilha troca todo o conteúdo da primeira aba pelas linhas dadas (a primeira é o cabeçalho). Vai com valueInputOption RAW:
// texto que começa com «=» fica texto, nunca vira fórmula.
func (c *Cliente) EscreverPlanilha(ctx context.Context, acesso, id string, linhas [][]string) error {
	base := c.baseSheets + "/v4/spreadsheets/" + url.PathEscape(id) + "/values/"
	if err := c.chamar(ctx, acesso, http.MethodPost, base+"A:ZZ:clear", map[string]any{}, nil); err != nil {
		return err
	}
	for ini := 0; ini < len(linhas); ini += linhasPorLote {
		fim := min(ini+linhasPorLote, len(linhas))
		faixa := "A" + strconv.Itoa(ini+1)
		if err := c.chamar(ctx, acesso, http.MethodPut, base+faixa+"?valueInputOption=RAW", map[string]any{"range": faixa, "majorDimension": "ROWS", "values": linhas[ini:fim]}, nil); err != nil {
			return err
		}
	}
	return nil
}
