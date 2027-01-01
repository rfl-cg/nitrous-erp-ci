package google

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
)

// Calendário do Outlook / Microsoft 365 pelo Microsoft Graph (CRM-G14). É o segundo Calendario do motor de sincronia, não um segundo
// motor. O que o Graph exige e difere do Google:
//   - o escopo é Calendars.ReadWrite (delegado). O Graph não tem «só os calendários que o app criou»: o app PODE enxergar os calendários
//     da pessoa, mas só chama o dele («Nitrous») e, para o ocupado, só o calendário principal com $select=start,end,showAs,isCancelled.
//     Título, local, convidados e corpo nunca são pedidos nem guardados;
//   - o id do evento é do servidor: a chave do Nitrous vai como transactionId (a chamada repetida devolve o mesmo evento);
//   - a atualização é PATCH e o transactionId não muda depois de criado.
const (
	urlPadraoGraph   = "https://graph.microsoft.com"
	fusoGraphDiaTodo = "E. South America Standard Time" // fuso de Brasília no nome do Windows, o que o Graph entende para dia inteiro
	selectOcupado    = "start,end,showAs,isCancelled"
	paginaOcupado    = 250
	maxPaginas       = 10
	servicoGraph     = "Outlook"
)

// ClienteGraph fala com o Microsoft Graph com o acesso que a Central entrega já renovado. Não guarda estado.
type ClienteGraph struct {
	http *http.Client
	base string
}

// NovoClienteGraph só muda o endereço fora de produção (URLTeste: raiz do Outlook falso; as rotas /v1.0 ficam sob ela).
func NovoClienteGraph(cfg Config) *ClienteGraph {
	h := cfg.HTTP
	if h == nil {
		h = rede.ClienteHostFixo(20 * time.Second)
	}
	return &ClienteGraph{http: h, base: rede.URLDeAPI(cfg.Producao, cfg.URLTeste, urlPadraoGraph)}
}

func (c *ClienteGraph) chamar(ctx context.Context, acesso, metodo, endereco string, cab map[string]string, corpo, saida any) error {
	return chamarAPI(ctx, c.http, servicoGraph, acesso, metodo, endereco, cab, corpo, saida)
}

func (c *ClienteGraph) calendario(id string) string {
	return c.base + "/v1.0/me/calendars/" + url.PathEscape(id)
}

func (c *ClienteGraph) CriarCalendario(ctx context.Context, acesso, nome string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.chamar(ctx, acesso, http.MethodPost, c.base+"/v1.0/me/calendars", nil, map[string]string{"name": nome}, &out)
	if err == nil && out.ID == "" {
		return "", errors.New("o Outlook não devolveu o id do calendário")
	}
	return out.ID, err
}

func (c *ClienteGraph) ExisteCalendario(ctx context.Context, acesso, id string) (bool, error) {
	err := c.chamar(ctx, acesso, http.MethodGet, c.calendario(id)+"?$select=id", nil, nil, nil)
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() {
		return false, nil
	}
	return err == nil, err
}

func (c *ClienteGraph) ApagarCalendario(ctx context.Context, acesso, id string) error {
	err := c.chamar(ctx, acesso, http.MethodDelete, c.calendario(id), nil, nil, nil)
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() {
		return nil
	}
	return err
}

// transacao é o transactionId do Graph: um GUID estável derivado da chave do Nitrous (o Graph guarda e devolve o mesmo evento se a
// criação for repetida).
func transacao(chave string) string {
	if u, err := uuid.Parse(chave); err == nil {
		return u.String()
	}
	return chave
}

func corpoGraph(ev Evento, criar bool) map[string]any {
	m := map[string]any{
		"subject":      ev.Titulo,
		"body":         map[string]string{"contentType": "text", "content": ev.Descricao},
		"location":     map[string]string{"displayName": ev.Local},
		"isReminderOn": false, // o lembrete é o da Agenda do Nitrous: o Outlook não repete
	}
	if criar && ev.ID != "" {
		m["transactionId"] = transacao(ev.ID)
	}
	const layout = br.LayoutData + "T15:04:05"
	if ev.DiaTodo {
		fim := ev.Dia
		if d, okData := br.DataISO(ev.Dia); okData {
			fim = d.AddDate(0, 0, 1).Format(time.DateOnly) // o fim do dia inteiro é exclusivo
		}
		m["isAllDay"] = true
		m["start"] = map[string]string{"dateTime": ev.Dia + "T00:00:00", "timeZone": fusoGraphDiaTodo}
		m["end"] = map[string]string{"dateTime": fim + "T00:00:00", "timeZone": fusoGraphDiaTodo}
		return m
	}
	fim := ev.Fim
	if fim.IsZero() || !fim.After(ev.Inicio) {
		fim = ev.Inicio.Add(30 * time.Minute)
	}
	m["isAllDay"] = false
	m["start"] = map[string]string{"dateTime": ev.Inicio.UTC().Format(layout), "timeZone": "UTC"}
	m["end"] = map[string]string{"dateTime": fim.UTC().Format(layout), "timeZone": "UTC"}
	return m
}

func (c *ClienteGraph) InserirEvento(ctx context.Context, acesso, calendario string, ev Evento) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.chamar(ctx, acesso, http.MethodPost, c.calendario(calendario)+"/events", nil, corpoGraph(ev, true), &out)
	if err == nil && out.ID == "" {
		return "", errors.New("o Outlook não devolveu o id do evento")
	}
	return out.ID, err
}

func (c *ClienteGraph) AtualizarEvento(ctx context.Context, acesso, calendario, id string, ev Evento) error {
	return c.chamar(ctx, acesso, http.MethodPatch, c.calendario(calendario)+"/events/"+url.PathEscape(id), nil, corpoGraph(ev, false), nil)
}

func (c *ClienteGraph) ApagarEvento(ctx context.Context, acesso, calendario, id string) error {
	err := c.chamar(ctx, acesso, http.MethodDelete, c.calendario(calendario)+"/events/"+url.PathEscape(id), nil, nil, nil)
	var e *ErroAPI
	if errors.As(err, &e) && e.Sumiu() {
		return nil
	}
	return err
}

// horaGraph lê o dateTime do Graph (UTC, com ou sem fração de segundo e sem fuso no texto, pois pedimos outlook.timezone="UTC").
func horaGraph(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, l := range []string{"2006-01-02T15:04:05.9999999", "2006-01-02T15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// ocupadoShowAs: o que conta como horário ocupado. «free» e «workingElsewhere» não bloqueiam ninguém.
func ocupadoShowAs(s string) bool {
	switch strings.ToLower(s) {
	case "busy", "oof", "tentative":
		return true
	}
	return false
}

// Ocupado lê o calendarView do calendário principal pedindo SÓ start, end, showAs e isCancelled: o Graph não devolve o resto.
func (c *ClienteGraph) Ocupado(ctx context.Context, acesso string, de, ate time.Time) ([]Faixa, error) {
	endereco := c.base + "/v1.0/me/calendar/calendarView?startDateTime=" + url.QueryEscape(de.UTC().Format(time.RFC3339)) +
		"&endDateTime=" + url.QueryEscape(ate.UTC().Format(time.RFC3339)) + "&$select=" + selectOcupado + "&$top=" + strconv.Itoa(paginaOcupado)
	cab := map[string]string{"Prefer": `outlook.timezone="UTC"`}
	var faixas []Faixa
	for pagina := 0; endereco != "" && pagina < maxPaginas; pagina++ {
		var out struct {
			Value []struct {
				Start struct {
					DateTime string `json:"dateTime"`
				} `json:"start"`
				End struct {
					DateTime string `json:"dateTime"`
				} `json:"end"`
				ShowAs      string `json:"showAs"`
				IsCancelled bool   `json:"isCancelled"`
			} `json:"value"`
			Proxima string `json:"@odata.nextLink"`
		}
		if err := c.chamar(ctx, acesso, http.MethodGet, endereco, cab, nil, &out); err != nil {
			return nil, err
		}
		for _, v := range out.Value {
			ini, ok1 := horaGraph(v.Start.DateTime)
			fim, ok2 := horaGraph(v.End.DateTime)
			if !ok1 || !ok2 || !fim.After(ini) || v.IsCancelled || !ocupadoShowAs(v.ShowAs) {
				continue
			}
			faixas = append(faixas, Faixa{ini, fim})
		}
		endereco = ""
		if out.Proxima != "" {
			if !strings.HasPrefix(out.Proxima, c.base+"/") { // o link de continuação nunca leva o acesso a outro servidor
				return nil, errors.New("o Outlook devolveu um endereço de continuação inesperado")
			}
			endereco = out.Proxima
		}
	}
	return faixas, nil
}
