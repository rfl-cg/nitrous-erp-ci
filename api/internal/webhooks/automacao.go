package webhooks

// Automação aberta (CON-06): gatilhos prontos para Zapier, Make e n8n em cima dos webhooks de saída. Não há motor de entrega
// novo: assinar é criar um webhook (origem zapier, make ou n8n) e o envio, a assinatura HMAC, a repetição e o histórico são os
// de entrega.go. Este arquivo tem o catálogo de gatilhos com exemplos, a assinatura/cancelamento no formato «REST hook» e o
// «enviar exemplo».

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/perms"
)

// maxAssinaturasAutomacao deixa o resto dos 50 webhooks da empresa para os cadastrados à mão.
const maxAssinaturasAutomacao = 30

// Plataformas de automação aceitas (a coluna webhooks.origem, fora «manual»).
var plataformasAutomacao = []string{"zapier", "make", "n8n", "outro"}

// AutomacaoGatilho é um evento do catálogo apresentado como gatilho: o que a pessoa escolhe no Zapier, no Make ou no n8n.
type AutomacaoGatilho struct {
	Tipo      string                `json:"tipo" doc:"Identificador do evento (venda.criada); é o valor de «evento» ao assinar"`
	Titulo    string                `json:"titulo" doc:"Nome para mostrar na plataforma"`
	Descricao string                `json:"descricao"`
	Grupo     string                `json:"grupo" doc:"Primeira parte do tipo (venda, nota, estoque…), para agrupar"`
	Destaque  bool                  `json:"destaque" doc:"Um dos gatilhos mais usados"`
	Campos    []string              `json:"campos" doc:"Campos da carga"`
	Amostra   eventos.EventoSistema `json:"amostra" doc:"Exemplo do envelope, com valores fictícios"`
}

// gatilhosEmDestaque: os eventos mais pedidos para automação, na ordem em que aparecem primeiro.
var gatilhosEmDestaque = []string{
	eventos.VendaCriada, eventos.VendaSituacaoAlterada, eventos.OrcamentoCriado, eventos.OrcamentoSituacaoAlterada, eventos.ClienteCriado,
	eventos.EstoqueAbaixoDoMinimo, eventos.LancamentoVencido, eventos.LancamentoVencendo, eventos.NotaAutorizada, eventos.PagamentoBaixado,
}

func gatilhoDe(t eventos.TipoEvento) AutomacaoGatilho {
	a, _ := eventos.Amostra(t.Tipo)
	campos := []string{}
	var carga map[string]any
	if json.Unmarshal(a.Carga, &carga) == nil {
		for k := range carga {
			campos = append(campos, k)
		}
		slices.Sort(campos)
	}
	return AutomacaoGatilho{Tipo: t.Tipo, Titulo: strings.TrimSuffix(strings.TrimSpace(t.Descricao), "."), Descricao: t.Descricao,
		Grupo: strings.SplitN(t.Tipo, ".", 2)[0], Destaque: slices.Contains(gatilhosEmDestaque, t.Tipo), Campos: campos, Amostra: a}
}

// Gatilhos devolve o catálogo de gatilhos (o catálogo de eventos sem os internos), os mais usados primeiro. Como Tipos, é leitura:
// aceita config.webhooks ou config.webhooks.ver (o escopo mcp:read, MCP-37).
func (s *Service) Gatilhos(ctx context.Context) ([]AutomacaoGatilho, error) {
	if err := perms.Require(ctx, permissao+"|"+permissaoVer); err != nil {
		return nil, err
	}
	out := []AutomacaoGatilho{}
	for _, t := range selecionaveis() {
		out = append(out, gatilhoDe(t))
	}
	slices.SortStableFunc(out, func(a, b AutomacaoGatilho) int {
		ia, ib := slices.Index(gatilhosEmDestaque, a.Tipo), slices.Index(gatilhosEmDestaque, b.Tipo)
		switch {
		case ia >= 0 && ib >= 0:
			return ia - ib
		case ia >= 0:
			return -1
		case ib >= 0:
			return 1
		}
		return 0
	})
	return out, nil
}

// Amostras devolve o exemplo de um evento (lista de um item: é o formato que o Zapier espera para montar o mapeamento dos campos).
// Grupos (venda.*) devolvem um exemplo de cada tipo do grupo.
func (s *Service) Amostras(ctx context.Context, tipo string) ([]eventos.EventoSistema, error) {
	if err := perms.Require(ctx, permissao+"|"+permissaoVer); err != nil {
		return nil, err
	}
	tipo = strings.ToLower(strings.TrimSpace(tipo))
	out := []eventos.EventoSistema{}
	for _, t := range selecionaveis() {
		if casa(tipo, t.Tipo) {
			a, _ := eventos.Amostra(t.Tipo)
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return nil, apperr.NotFound("Evento")
	}
	return out, nil
}

// AutomacaoAssinaturaIn é o corpo de «assinar» no formato dos REST hooks: o endereço que a plataforma deu e o evento.
type AutomacaoAssinaturaIn struct {
	Plataforma string     `json:"plataforma" enum:"zapier,make,n8n,outro" default:"outro" doc:"Quem assina"`
	Evento     string     `json:"evento" minLength:"1" doc:"Tipo exato do evento (venda.criada), sem curinga; veja GET /automacao/gatilhos"`
	URL        string     `json:"url" minLength:"1" maxLength:"2000" doc:"Endereço HTTPS que a plataforma gerou para receber o evento (target_url)"`
	Nome       string     `json:"nome,omitempty" maxLength:"120" doc:"Nome para reconhecer na tela de Webhooks (padrão: plataforma e evento)"`
	LojaID     *uuid.UUID `json:"loja_id,omitempty" doc:"Apenas eventos desta loja (vazio: todas)"`
}

// AutomacaoAssinatura é o que a plataforma guarda para cancelar depois: o id. O segredo (para conferir a assinatura HMAC,
// opcional) só vem na criação.
type AutomacaoAssinatura struct {
	ID         uuid.UUID `json:"id" doc:"Armazene: é o identificador usado para cancelar a assinatura"`
	Plataforma string    `json:"plataforma"`
	Evento     string    `json:"evento"`
	Nome       string    `json:"nome"`
	URL        string    `json:"url"`
	Situacao   string    `json:"situacao" enum:"ativo,com_falhas,pausado,desligado"`
	Segredo    string    `json:"segredo,omitempty" doc:"Segredo de assinatura (HMAC-SHA256, cabeçalho Nitrous-Signature); exibido apenas ao assinar"`
}

func nomeDaPlataforma(p string) string {
	switch p {
	case "zapier":
		return "Zapier"
	case "make":
		return "Make"
	case "n8n":
		return "n8n"
	}
	return "Automação"
}

func deWebhook(w Webhook) AutomacaoAssinatura {
	ev := ""
	if len(w.Eventos) > 0 {
		ev = w.Eventos[0]
	}
	return AutomacaoAssinatura{ID: w.ID, Plataforma: w.Origem, Evento: ev, Nome: w.Nome, URL: w.URL, Situacao: w.Situacao}
}

// Assinar cria o webhook do gatilho. Exige config.webhooks (a chave de API precisa do escopo «automacao»).
func (s *Service) Assinar(ctx context.Context, in AutomacaoAssinaturaIn) (AutomacaoAssinatura, error) {
	// primeiro a permissão: antes de validar (403, não 422) e de contar no limite por empresa (quem só vê não gasta a cota)
	if err := perms.Require(ctx, permissao); err != nil {
		return AutomacaoAssinatura{}, err
	}
	plataforma := strings.ToLower(strings.TrimSpace(in.Plataforma))
	if plataforma == "" {
		plataforma = "outro"
	}
	if !slices.Contains(plataformasAutomacao, plataforma) {
		return AutomacaoAssinatura{}, apperr.Invalid(map[string]string{"plataforma": "Use zapier, make, n8n ou outro."})
	}
	evento := strings.ToLower(strings.TrimSpace(in.Evento))
	if t, ok := eventos.Definir(evento); !ok || interno(t.Tipo) {
		return AutomacaoAssinatura{}, apperr.Invalid(map[string]string{"evento": "Escolha um evento do catálogo (GET /automacao/gatilhos); curingas (* e grupo.*) não se aplicam à automação."})
	}
	pr, err := perms.Principal(ctx)
	if err != nil {
		return AutomacaoAssinatura{}, err
	}
	if retry, ok := s.auto.Permitir("assinar:" + pr.TenantID.String()); !ok {
		return AutomacaoAssinatura{}, apperr.TooManyRequests("Muitas assinaturas em sequência;  tente novamente em alguns minutos.", retry)
	}
	nome := strings.TrimSpace(in.Nome)
	if nome == "" {
		nome = fmt.Sprintf("%s: %s", nomeDaPlataforma(plataforma), evento)
	}
	c, err := s.criar(ctx, WebhookInput{Nome: nome, URL: in.URL, LojaID: in.LojaID, Eventos: []string{evento}}, plataforma)
	if err != nil {
		return AutomacaoAssinatura{}, err
	}
	a := deWebhook(c.Webhook)
	a.Segredo = c.Segredo
	return a, nil
}

// Assinaturas lista as assinaturas de automação (webhooks que não são manuais), da plataforma dada ou de todas.
func (s *Service) Assinaturas(ctx context.Context, plataforma string) ([]AutomacaoAssinatura, error) {
	todos, err := s.Listar(ctx)
	if err != nil {
		return nil, err
	}
	out := []AutomacaoAssinatura{}
	for _, w := range todos {
		if w.Origem != OrigemManual && (plataforma == "" || w.Origem == plataforma) {
			out = append(out, deWebhook(w))
		}
	}
	return out, nil
}

// assinatura confere que o webhook é de automação: os cadastrados à mão na tela de Webhooks não se mexem por aqui.
func (s *Service) assinatura(ctx context.Context, id uuid.UUID) (Webhook, error) {
	w, err := s.Obter(ctx, id)
	if err != nil {
		return w, err
	}
	if w.Origem == OrigemManual {
		return Webhook{}, apperr.NotFound("Assinatura")
	}
	return w, nil
}

// Cancelar apaga a assinatura (e o histórico dela). É o «unsubscribe» do REST hook.
func (s *Service) Cancelar(ctx context.Context, id uuid.UUID, plataforma string) error {
	w, err := s.assinatura(ctx, id)
	if err != nil {
		return err
	}
	if plataforma != "" && w.Origem != plataforma {
		return apperr.NotFound("Assinatura")
	}
	return s.Excluir(ctx, id)
}

// Exemplo envia agora o exemplo do evento assinado ao endereço da assinatura («enviar exemplo»): assinado, com uma tentativa, e
// marcado como teste no histórico (não conta para o desligamento automático). Em assinatura de grupo ou de todos os
// eventos, vai o exemplo do primeiro gatilho em destaque que ela cobre.
func (s *Service) Exemplo(ctx context.Context, id uuid.UUID) (ResultadoTeste, error) {
	if err := perms.Require(ctx, permissao); err != nil {
		return ResultadoTeste{}, err
	}
	w, err := s.assinatura(ctx, id)
	if err != nil {
		return ResultadoTeste{}, err
	}
	tipo := ""
	for _, ev := range slices.Concat(gatilhosEmDestaque, tiposSelecionaveis()) {
		for _, a := range w.Eventos {
			if tipo == "" && casa(a, ev) {
				tipo = ev
			}
		}
	}
	a, ok := eventos.Amostra(tipo)
	if !ok {
		return ResultadoTeste{}, apperr.Conflict("Esta assinatura não cobre nenhum evento com exemplo.")
	}
	pr, err := perms.Principal(ctx)
	if err != nil {
		return ResultadoTeste{}, err
	}
	if retry, ok := s.auto.Permitir("exemplo:" + pr.TenantID.String()); !ok {
		return ResultadoTeste{}, apperr.TooManyRequests("Muitos exemplos em sequência;  tente novamente em alguns minutos.", retry)
	}
	// o mesmo envelope de /amostras (agregado_id, canal, versao, ator), só com id e hora novos
	return s.testar(ctx, id, func(authctx.Principal) eventos.EventoSistema {
		a.ID, a.OcorridoEm = uuid.Must(uuid.NewV7()), s.Agora()
		return a
	})
}

func tiposSelecionaveis() []string {
	var out []string
	for _, t := range selecionaveis() {
		out = append(out, t.Tipo)
	}
	return out
}
