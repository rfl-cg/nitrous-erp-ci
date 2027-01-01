package atendente

import (
	"context"
	"log/slog"
	"time"

	"nitrous/api/internal/platform/whatsapp"
)

// Recebida é uma mensagem de um contato individual, já filtrada (sem grupo, status, mensagem nossa nem repetida do WhatsApp).
type Recebida struct {
	Numero string // E.164
	ID     string // id da mensagem no WhatsApp
	Texto  string // vazio quando não é texto
	// Audio: nota de voz (CO-03/CO-04). AudioSeg é a duração informada pelo WhatsApp.
	Audio    bool
	AudioSeg int
}

// Extrair lê o corpo do webhook e devolve as mensagens que interessam ao Assistente. Grupos, status, listas de transmissão,
// mensagens enviadas por nós (fromMe), eventos de outro tipo ou de outra instância e mensagens com mais de 5 minutos (messageTimestamp:
// reenvio atrasado, que não deve gerar resposta nem confirmar nada) são ignorados. Sem nome de instância nada passa. A leitura do
// formato é a de platform/whatsapp, a mesma dos canais das empresas; a rota única também (platform/whatsapp/receptor).
func Extrair(corpo []byte, instancia string, agora time.Time) []Recebida {
	ev, ok := whatsapp.LerEvento(corpo)
	if !ok || instancia == "" || ev.Instancia != instancia {
		return nil
	}
	var out []Recebida
	for _, m := range ev.Mensagens() {
		if t, ok := m.Instante(); ok && agora.Sub(t) > maxIdadeMensagem {
			// leitura pura do corpo do webhook, antes de saber a empresa (fica no teto do check-registro)
			slog.Debug("atendente whatsapp: mensagem antiga descartada", "idade", agora.Sub(t).Round(time.Second).String())
			continue
		}
		numero, ok := m.Key.Numero()
		if !ok {
			continue
		}
		r := Recebida{Numero: numero, ID: m.Key.ID, Texto: m.Texto()}
		if m.Message.AudioMessage != nil && r.Texto == "" {
			r.Audio, r.AudioSeg = true, m.AudioSegundos()
		}
		out = append(out, r)
	}
	return out
}

// Webhook trata o evento da instância da plataforma que chegou à rota única (platform/whatsapp/receptor).
func (s *Service) Webhook(ctx context.Context, corpo []byte) {
	for _, m := range Extrair(corpo, s.cfg.Instancia, s.Agora()) {
		s.Receber(ctx, m)
	}
}
