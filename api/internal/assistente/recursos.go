package assistente

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

// IARecursos são os recursos novos do Assistente (IA-V2) ligados na empresa. Lista vazia: o Assistente se comporta como antes.
type IARecursos struct {
	Ligados     []string `json:"ligados" doc:"Recursos ligados, na ordem do catálogo"`
	Disponiveis []string `json:"disponiveis" doc:"Todos os recursos que existem (nomes estáveis)"`
}

// IARecursosInput troca a lista inteira de recursos ligados.
type IARecursosInput struct {
	Ligados []string `json:"ligados" maxItems:"16" doc:"Recursos a ligar; os que ficarem de fora são desligados"`
}

// recursos devolve os recursos ligados da empresa como conjunto de consulta rápida.
func (s *Service) recursos(ctx context.Context) recursosLigados {
	l, err := s.ledger.LerRecursos(ctx)
	if err != nil {
		return nil // na dúvida, o comportamento de sempre
	}
	return recursosLigados(l)
}

type recursosLigados []string

func (r recursosLigados) tem(nome string) bool { return slices.Contains(r, nome) }

func (s *Service) LerRecursos(ctx context.Context) (IARecursos, error) {
	if err := perms.Require(ctx, "ia.usar|ia.ver|config.ia"); err != nil {
		return IARecursos{}, err
	}
	l, err := s.ledger.LerRecursos(ctx)
	return IARecursos{Ligados: l, Disponiveis: slices.Clone(iagasto.RecursosV2)}, err
}

func (s *Service) SalvarRecursos(ctx context.Context, in IARecursosInput) (IARecursos, error) {
	if err := perms.RequireHumano(ctx, "config.ia", "Só uma pessoa logada pode ligar os recursos do Assistente."); err != nil {
		return IARecursos{}, err
	}
	for _, r := range in.Ligados {
		if !iagasto.RecursoValido(r) {
			return IARecursos{}, apperr.Invalid(map[string]string{"ligados": "Recurso desconhecido: " + limpar(r, 40)})
		}
	}
	l, err := s.ledger.SalvarRecursos(ctx, in.Ligados)
	if err != nil {
		return IARecursos{}, err
	}
	return IARecursos{Ligados: l, Disponiveis: slices.Clone(iagasto.RecursosV2)}, nil
}

// ---------- Resposta em tempo real (IA-V2-05) ----------

// IAEventoInicio abre o fluxo com a conversa (nova ou a que continua), para a tela guardar o id mesmo se a resposta for interrompida.
type IAEventoInicio struct {
	ConversaID string `json:"conversa_id"`
}

// IAEventoTexto é um pedaço da resposta.
type IAEventoTexto struct {
	Delta string `json:"delta"`
}

// IAEventoFerramenta avisa que uma ferramenta vai rodar («consultando estoque…»).
type IAEventoFerramenta struct {
	Nome   string `json:"nome"`
	Rotulo string `json:"rotulo"`
}

// IAEventoErro fecha o fluxo com um erro que só apareceu depois que ele começou.
type IAEventoErro struct {
	Mensagem string `json:"mensagem"`
}

// Nomes dos eventos do fluxo de /ia/conversar/stream. «fim» leva um ConversarOutput, o mesmo corpo de /ia/conversar.
const (
	EventoInicio     = "inicio"
	EventoTexto      = "texto"
	EventoFerramenta = "ferramenta"
	EventoLimpar     = "limpar"
	EventoFim        = "fim"
	EventoErro       = "erro"
)

var rotulosFerramenta = map[string]string{
	"buscar_produtos": "consultando estoque e preços…", "buscar_clientes": "buscando clientes…",
	"listar_contas_a_receber": "consultando contas a receber…", "listar_contas_a_pagar": "consultando contas a pagar…",
	"resumo_financeiro": "consultando o financeiro…", "listar_vendas": "consultando vendas…",
	NomeBuscaFerramentas: "procurando a consulta certa…",
}

// rotuloFerramenta é o texto de status de uma ferramenta, sem o nome técnico quando não há um rótulo.
func rotuloFerramenta(nome string) string {
	if strings.HasPrefix(nome, "propor_") {
		return "preparando uma proposta…"
	}
	if r, ok := rotulosFerramenta[nome]; ok {
		return r
	}
	return "consultando " + strings.ReplaceAll(strings.TrimPrefix(strings.TrimPrefix(nome, "listar_"), "buscar_"), "_", " ") + "…"
}

// ConversarEmTempoReal confere tudo o que pode recusar a conversa e devolve o que Transmitir precisa. Só vale com o recurso «stream» ligado.
func (s *Service) ConversarEmTempoReal(ctx context.Context, in ConversarInput) (*Transmissao, error) {
	if err := perms.Require(ctx, "ia.usar"); err != nil {
		return nil, err
	}
	// com esforço que faz o modelo pensar, a tela usa o fluxo mesmo sem o recurso: a chamada inteira estouraria o prazo do proxy (IA-ESFORCO-62)
	if !s.recursos(ctx).tem(iagasto.RecursoStream) && !s.pensaNoChat(ctx) {
		return nil, apperr.ConflictCode("ia_stream_desligado", "A resposta em tempo real não está ligada nesta empresa.")
	}
	c, err := s.iniciar(ctx, in)
	if err != nil {
		return nil, err
	}
	return &Transmissao{s: s, c: c}, nil
}

// Transmissao é uma conversa pronta para sair em tempo real.
type Transmissao struct {
	s *Service
	c *conversaIniciada
}

// IntervaloPulso mantém o fluxo vivo nos proxies enquanto o modelo pensa sem mandar texto (o mais curto corta em 90 s).
// É variável só para o teste não esperar 15 s.
var IntervaloPulso = 15 * time.Second

// pulsar chama pulso de tempos em tempos até a função devolvida ser chamada, que só retorna depois de o pulso parar de escrever.
func pulsar(ctx context.Context, pulso func() error) (parar func()) {
	fim := make(chan struct{})
	var espera sync.WaitGroup
	espera.Add(1)
	go func() {
		defer espera.Done()
		t := time.NewTicker(IntervaloPulso)
		defer t.Stop()
		for {
			select {
			case <-fim:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				_ = pulso()
			}
		}
	}()
	return func() { close(fim); espera.Wait() }
}

// Transmitir roda a conversa e envia os eventos. Se a pessoa parar (contexto cancelado), nada mais é enviado. «pulso» mantém o fluxo
// aberto durante um raciocínio longo.
func (t *Transmissao) Transmitir(enviar func(evento string, dados any) error, pulso func() error) {
	_ = enviar(EventoInicio, IAEventoInicio{ConversaID: t.c.conversa.String()})
	if t.c.esforco.nivel.Pensa() {
		defer pulsar(t.c.ctx, pulso)()
	}
	var marcas filtroMarcas // esconde as marcas de fonte enquanto o texto sai
	obs := &ai.Observador{
		Texto: func(d string) {
			if t.c.fontes != nil || t.c.sugere() || t.c.rec.tem(iagasto.RecursoMemoria) {
				if d = marcas.Empurrar(d); d == "" {
					return
				}
			}
			_ = enviar(EventoTexto, IAEventoTexto{Delta: d})
		},
		Ferramenta: func(n string) { _ = enviar(EventoFerramenta, IAEventoFerramenta{Nome: n, Rotulo: rotuloFerramenta(n)}) },
		Limpar:     func() { marcas = filtroMarcas{}; _ = enviar(EventoLimpar, struct{}{}) },
	}
	out, err := t.s.responder(t.c, obs)
	if err != nil {
		if t.c.ctx.Err() != nil {
			return
		}
		msg := err.Error()
		if ae, ok := apperr.As(err); ok {
			msg = ae.Error()
		}
		_ = enviar(EventoErro, IAEventoErro{Mensagem: msg})
		return
	}
	_ = enviar(EventoFim, out)
}
