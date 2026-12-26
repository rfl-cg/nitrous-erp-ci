package google

import (
	"context"
	"time"
)

// Provedores de calendário da pessoa (a coluna google_vinculos.provedor). Uma pessoa liga UM por vez: o Google (calendar.app.created) OU o
// Outlook (Microsoft Graph). O motor de sincronia (sincronizar.go) é um só; o que muda de um para o outro é o Calendario abaixo.
const (
	ProvGoogle    = "google"
	ProvMicrosoft = "microsoft"
)

// Calendario é o que o motor de sincronia precisa de um provedor: criar o calendário «Nitrous», enviar eventos com um id escolhido pelo
// Nitrous (nunca duplica ao repetir), apagar, e ler só o livre/ocupado do calendário principal. Falhas voltam como *ErroAPI (o motor
// decide pelo status: não autorizado, já existe, sumiu, temporário). Quem implementa nunca guarda estado nem token.
type Calendario interface {
	CriarCalendario(ctx context.Context, acesso, nome string) (string, error)
	ExisteCalendario(ctx context.Context, acesso, id string) (bool, error)
	ApagarCalendario(ctx context.Context, acesso, id string) error
	// InserirEvento cria o evento. ev.ID é a chave escolhida pelo Nitrous: no Google ela É o id do evento; na Microsoft vira o
	// transactionId (a chamada repetida devolve o mesmo evento). Devolve o id que o provedor guardou, que é o que vale daí em diante.
	InserirEvento(ctx context.Context, acesso, calendario string, ev Evento) (string, error)
	AtualizarEvento(ctx context.Context, acesso, calendario, id string, ev Evento) error
	ApagarEvento(ctx context.Context, acesso, calendario, id string) error
	// Ocupado devolve só os intervalos ocupados do calendário principal: nenhum título, convidado, local ou descrição passa daqui.
	Ocupado(ctx context.Context, acesso string, de, ate time.Time) ([]Faixa, error)
}

var (
	_ Calendario = (*Cliente)(nil)
	_ Calendario = (*ClienteGraph)(nil)
)

// nomeProvedor é como a tela e as mensagens chamam cada provedor.
func nomeProvedor(prov string) string {
	if prov == ProvMicrosoft {
		return "Outlook"
	}
	return "Google"
}

// provedorDaConexao diz de que provedor é um id de conector da Central.
func provedorDaConexao(conector string) string {
	if conector == ProvedorMicrosoft {
		return ProvMicrosoft
	}
	return ProvGoogle
}
