package acessolog

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/rede"
)

// Eventos da trilha (permissoes-v2.md §20.2). O nome é o contrato com a tela e com o MCP: só se acrescenta.
const (
	EventoVer        = "ver"        // abrir um registro de domínio sensível (assíncrono; uma linha por registro e pessoa a cada 10 min)
	EventoListar     = "listar"     // lista grande de domínio sensível (assíncrono)
	EventoRevelar    = "revelar"    // «Mostrar» de campo a revelar (síncrono)
	EventoExportar   = "exportar"   // síncrono
	EventoImprimir   = "imprimir"   // síncrono
	EventoEnviar     = "enviar"     // síncrono
	EventoNegado     = "negado"     // recusa de permissão, escopo, contexto ou limite (assíncrono; uma por pessoa e motivo por minuto)
	EventoAprovado   = "aprovado"   // decisão de aprovação (síncrono)
	EventoRejeitado  = "rejeitado"  // decisão de aprovação (síncrono)
	EventoEmergencia = "emergencia" // início, fim e revisão de emergência e toda requisição feita nela (síncrono)
	EventoPolitica   = "politica"   // publicação, restauração e importação de política (síncrono)
)

// Eventos é a lista fechada; evento fora dela é recusado.
var Eventos = []string{EventoVer, EventoListar, EventoRevelar, EventoExportar, EventoImprimir, EventoEnviar, EventoNegado, EventoAprovado, EventoRejeitado, EventoEmergencia, EventoPolitica}

// EventoAcesso é o que o ponto de chamada informa. Quem fez, por onde e de qual rede vem do contexto (authctx), nunca do chamador.
type EventoAcesso struct {
	Tipo       string            // um de Eventos
	Dominio    string            // «clientes», «financeiro.receber»… (código, não texto)
	EntidadeID uuid.UUID         // o registro (só o id)
	Quantidade *int              // linhas da lista, do arquivo, do lote
	Classes    []string          // classes de campo envolvidas (códigos)
	Filtros    map[string]string // vira só o hash
	DecisaoID  uuid.UUID         // o id da decisão do motor de acesso (explicável pelo suporte)
	Motivo     string            // CÓDIGO («escopo.fora_da_carteira»); texto digitado pela pessoa nunca entra aqui
	Emergencia bool
	App        string // nome curto do aplicativo (código)
}

var (
	reCodigo = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:\-]{0,79}$`)
)

// Quantidade devolve o ponteiro de n, para preencher Evento.Quantidade.
func Quantidade(n int) *int { return &n }

// validar recusa o que não é código: a trilha não guarda texto livre, valor de campo nem dado pessoal.
func (e EventoAcesso) validar() error {
	ok := false
	for _, t := range Eventos {
		ok = ok || t == e.Tipo
	}
	if !ok {
		return fmt.Errorf("acessolog: evento %q desconhecido", e.Tipo)
	}
	for _, c := range []struct{ nome, v string }{{"dominio", e.Dominio}, {"motivo", e.Motivo}, {"app", e.App}} {
		if c.v != "" && !reCodigo.MatchString(c.v) {
			return fmt.Errorf("acessolog: %s precisa ser um código (minúsculas, números e . _ : -), recebi %q", c.nome, c.v)
		}
	}
	for _, c := range e.Classes {
		if !reCodigo.MatchString(c) {
			return fmt.Errorf("acessolog: classe precisa ser um código, recebi %q", c)
		}
	}
	if e.Quantidade != nil && *e.Quantidade < 0 {
		return fmt.Errorf("acessolog: quantidade negativa")
	}
	return nil
}

// linhaDe monta a linha (sem seq, instante, id e hashes) com o que o contexto sabe de quem agiu. Sem empresa no principal não há trilha.
func linhaDe(ctx context.Context, e EventoAcesso) (Linha, error) {
	if err := e.validar(); err != nil {
		return Linha{}, err
	}
	p, ok := authctx.From(ctx)
	if !ok || p.TenantID == uuid.Nil {
		return Linha{}, fmt.Errorf("acessolog: sem empresa no contexto")
	}
	canal := p.Canal
	if canal == "" {
		canal = "api"
	}
	l := Linha{TenantID: p.TenantID, AtorTipo: p.Tipo, AtorID: p.AtorDaTrilha(), UsuarioID: p.DonoID(), Canal: canal, App: e.App, AparelhoID: p.AparelhoID,
		IPMascarado: rede.MascararIP(authctx.IP(ctx)), Evento: e.Tipo, Dominio: e.Dominio, EntidadeID: e.EntidadeID, Quantidade: e.Quantidade,
		Classes: e.Classes, FiltrosHash: HashFiltros(e.Filtros), DecisaoID: e.DecisaoID, Motivo: motivoViaDelegacao(e.Motivo, p), Emergencia: e.Emergencia || p.EmergenciaID != uuid.Nil}
	if p.Suporte != nil {
		l.UsuarioID = uuid.Nil // CD-17: nada do suporte conta como ato de uma pessoa da empresa
	}
	if l.AtorTipo == "" {
		l.AtorTipo = "usuario"
	}
	return l, nil
}

// relogio é o relógio da trilha (testes o trocam). O instante vale em UTC e em microssegundos, a precisão da coluna.
var relogio = func() time.Time { return time.Now() }

func agora() time.Time { return relogio().UTC().Truncate(time.Microsecond) }

// ComRelogio troca o relógio da trilha (só testes) e devolve a função que o restaura.
func ComRelogio(f func() time.Time) func() {
	antes := relogio
	relogio = f
	return func() { relogio = antes }
}

// motivoViaDelegacao (PERM-25): quando a ação só foi possível por uma delegação, a linha da trilha diz qual («via_delegacao:<id>»), sem mudar
// o formato da cadeia de hash. O motivo que o evento já tinha segue na frente.
func motivoViaDelegacao(motivo string, p authctx.Principal) string {
	id := p.Delegacao.Usada()
	if id == uuid.Nil {
		return motivo
	}
	if motivo == "" {
		return "via_delegacao:" + id.String()
	}
	return motivo + " via_delegacao:" + id.String()
}
