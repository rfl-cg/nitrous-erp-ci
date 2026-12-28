package ml

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/canais/conector"
)

// Perguntas e mensagens pós-venda do Mercado Livre (CV-09). Caminhos (docs/modulos/canais-venda.md §2.1, «confirmar» com a conta):
//   - GET /questions/{id}, GET /questions/search?seller_id=…&status=UNANSWERED, POST /answers {question_id, text};
//   - GET /messages/{id}?tag=post_sale (a mensagem avisada e o pacote dela), GET e POST /messages/packs/{pack}/sellers/{seller}?tag=post_sale.
//
// Regras assumidas (conferir no portal): resposta a pergunta até 2000 caracteres, mensagem pós-venda até 350, sem telefone, e-mail
// nem endereço de internet em nenhuma das duas (o canal as bloqueia).

const (
	maxRespostaML      = 2000
	maxMensagemML      = 350
	porPaginaPerguntas = 50
)

var _ conector.ConectorPerguntas = (*Conector)(nil)

func (c *Conector) Regras() conector.RegrasTexto {
	return conector.RegrasTexto{
		MaxResposta: maxRespostaML, MaxMensagem: maxMensagemML, SemContatos: true,
		MensagemNota: "O Mercado Livre só aceita mensagens sobre o pedido, dentro do prazo da compra.",
	}
}

type perguntaML struct {
	ID      idFlex `json:"id"`
	ItemID  string `json:"item_id"`
	Criada  string `json:"date_created"`
	Status  string `json:"status"`
	Texto   string `json:"text"`
	Comprad struct {
		ID idFlex `json:"id"`
	} `json:"from"`
	Resposta *struct {
		Texto  string `json:"text"`
		Criada string `json:"date_created"`
	} `json:"answer"`
}

func tempoML(s string) time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05.000-07:00", time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func (p perguntaML) paraNeutro() conector.Pergunta {
	estado := conector.PerguntaEncerrada
	switch strings.ToUpper(p.Status) {
	case "UNANSWERED":
		estado = conector.PerguntaSemResposta
	case "ANSWERED":
		estado = conector.PerguntaRespondida
	}
	out := conector.Pergunta{ExtID: string(p.ID), AnuncioExtID: p.ItemID, CompradorExtID: string(p.Comprad.ID), Texto: strings.TrimSpace(p.Texto), Estado: estado, CriadaEm: tempoML(p.Criada)}
	if p.Resposta != nil {
		out.Resposta, out.RespondidaEm = strings.TrimSpace(p.Resposta.Texto), tempoML(p.Resposta.Criada)
	}
	return out
}

func (c *Conector) ObterPergunta(ctx context.Context, cr conector.Credencial, id string) (conector.Pergunta, error) {
	if strings.TrimSpace(id) == "" {
		return conector.Pergunta{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pergunta sem identificação no Mercado Livre."}
	}
	var p perguntaML
	if err := c.get(ctx, cr, "/questions/"+url.PathEscape(id), &p); err != nil {
		return conector.Pergunta{}, err
	}
	return p.paraNeutro(), nil
}

func (c *Conector) ListarPerguntasSemResposta(ctx context.Context, cr conector.Credencial, cursor string) (conector.Pagina[conector.Pergunta], error) {
	vendedor, err := c.vendedor(ctx, cr)
	if err != nil {
		return conector.Pagina[conector.Pergunta]{}, err
	}
	offset := 0
	if cursor != "" {
		if offset, err = strconv.Atoi(cursor); err != nil || offset < 0 {
			return conector.Pagina[conector.Pergunta]{}, &conector.ErrRegra{Codigo: "cursor", Msg: "Cursor de perguntas inválido."}
		}
	}
	q := url.Values{"seller_id": {vendedor}, "status": {"UNANSWERED"}, "sort_fields": {"date_created"}, "sort_types": {"ASC"}, "limit": {strconv.Itoa(porPaginaPerguntas)}, "offset": {strconv.Itoa(offset)}, "api_version": {"4"}}
	var busca struct {
		Total     int          `json:"total"`
		Perguntas []perguntaML `json:"questions"`
	}
	if err := c.get(ctx, cr, "/questions/search?"+q.Encode(), &busca); err != nil {
		return conector.Pagina[conector.Pergunta]{}, err
	}
	out := conector.Pagina[conector.Pergunta]{}
	for _, p := range busca.Perguntas {
		out.Itens = append(out.Itens, p.paraNeutro())
	}
	if prox := offset + len(busca.Perguntas); len(busca.Perguntas) > 0 && prox < busca.Total {
		out.Proximo = strconv.Itoa(prox)
	}
	return out, nil
}

func (c *Conector) ResponderPergunta(ctx context.Context, cr conector.Credencial, perguntaExtID, texto string) error {
	return c.enviarJSON(ctx, cr, http.MethodPost, "/answers", map[string]any{"question_id": conector.IDJSON(perguntaExtID), "text": texto})
}

type mensagemML struct {
	ID string `json:"id"`
	De struct {
		UserID idFlex `json:"user_id"`
	} `json:"from"`
	Para struct {
		UserID idFlex `json:"user_id"`
	} `json:"to"`
	Texto struct {
		Plain string `json:"plain"`
	} `json:"text"`
	Data     messageDate `json:"message_date"`
	Recursos []struct {
		Nome string `json:"name"`
		ID   idFlex `json:"id"`
	} `json:"message_resources"`
}

func (m mensagemML) pacote() string {
	for _, r := range m.Recursos {
		if r.Nome == "packs" || r.Nome == "orders" {
			return string(r.ID)
		}
	}
	return ""
}

func (m mensagemML) paraNeutro(vendedor, pack string) conector.Mensagem {
	sentido, comprador := conector.MensagemRecebida, string(m.De.UserID)
	if string(m.De.UserID) == vendedor {
		sentido, comprador = conector.MensagemEnviada, string(m.Para.UserID)
	}
	em := tempoML(m.Data.criada())
	return conector.Mensagem{ExtID: m.ID, PackID: pack, Sentido: sentido, Texto: strings.TrimSpace(m.Texto.Plain), Em: em, CompradorExtID: comprador}
}

type messageDate struct {
	Criada   string `json:"created"`
	Recebida string `json:"received"`
}

// criada escolhe a data de criação (ou a de recebimento, quando é só ela que vem).
func (d messageDate) criada() string {
	if d.Criada != "" {
		return d.Criada
	}
	return d.Recebida
}

type conversaML struct {
	Mensagens []mensagemML `json:"messages"`
}

func (c *Conector) ObterMensagens(ctx context.Context, cr conector.Credencial, packID string) ([]conector.Mensagem, error) {
	vendedor, err := c.vendedor(ctx, cr)
	if err != nil {
		return nil, err
	}
	var conv conversaML
	caminho := "/messages/packs/" + url.PathEscape(packID) + "/sellers/" + url.PathEscape(vendedor) + "?tag=post_sale&mark_as_read=false"
	if err := c.get(ctx, cr, caminho, &conv); err != nil {
		return nil, err
	}
	out := make([]conector.Mensagem, 0, len(conv.Mensagens))
	for _, m := range conv.Mensagens {
		out = append(out, m.paraNeutro(vendedor, packID))
	}
	return out, nil
}

func (c *Conector) MensagensDoAviso(ctx context.Context, cr conector.Credencial, recurso string) (string, []conector.Mensagem, error) {
	var um conversaML
	if err := c.get(ctx, cr, "/messages/"+url.PathEscape(recurso)+"?tag=post_sale", &um); err != nil {
		return "", nil, err
	}
	pack := ""
	for _, m := range um.Mensagens {
		if pack = m.pacote(); pack != "" {
			break
		}
	}
	if pack == "" {
		return "", nil, &conector.ErrRegra{Codigo: "sem_pacote", Msg: "O Mercado Livre não informou a que pedido a mensagem pertence."}
	}
	msgs, err := c.ObterMensagens(ctx, cr, pack)
	return pack, msgs, err
}

func (c *Conector) EnviarMensagem(ctx context.Context, cr conector.Credencial, packID, compradorExtID, texto string) error {
	vendedor, err := c.vendedor(ctx, cr)
	if err != nil {
		return err
	}
	caminho := "/messages/packs/" + url.PathEscape(packID) + "/sellers/" + url.PathEscape(vendedor) + "?tag=post_sale"
	return c.enviarJSON(ctx, cr, http.MethodPost, caminho, map[string]any{
		"from": map[string]any{"user_id": conector.IDJSON(vendedor)}, "to": map[string]any{"user_id": conector.IDJSON(compradorExtID)}, "text": texto,
	})
}
