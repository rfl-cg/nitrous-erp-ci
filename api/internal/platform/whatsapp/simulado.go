package whatsapp

import (
	"context"
	"strconv"
	"sync"
)

// Simulado guarda as mensagens em memória e não sai para a rede. É o provedor de desenvolvimento, testes e CI; a produção o recusa.
// Começa conectado; DefinirConectado simula a queda e a volta do número, e Conectar simula o pedido do QR code (fica «conectando» até
// DefinirConectado(true), como o pareamento real).
type Simulado struct {
	mu          sync.Mutex
	enviadas    []Mensagem
	desconectou bool // desconectado ou esperando o QR code
	conectando  bool
	// Falhar, quando não nulo, faz os próximos envios falharem com este erro (testes).
	Falhar error
	// Audios devolve, por id de mensagem, o áudio que BaixarAudio entrega (testes do CO-03/CO-04).
	Audios map[string][]byte
}

// BaixarAudio devolve o áudio registrado em Audios para o id (testes).
func (s *Simulado) BaixarAudio(_ context.Context, id string, max int) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.Audios[id]
	if !ok || len(b) > max {
		return nil, &Erro{Status: 404, Op: "o download do áudio"}
	}
	return b, nil
}

func (*Simulado) Nome() string { return "simulado" }

func (s *Simulado) Enviar(_ context.Context, m Mensagem) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.desconectou {
		return "", &Erro{Status: 400, Op: "o envio (número desconectado)"}
	}
	if s.Falhar != nil {
		return "", s.Falhar
	}
	s.enviadas = append(s.enviadas, m)
	return "sim-" + strconv.Itoa(len(s.enviadas)), nil
}

func (s *Simulado) Estado(context.Context) (Estado, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conectando {
		return Estado{Situacao: "conectando"}, nil
	}
	if s.desconectou {
		return Estado{Situacao: "desconectado"}, nil
	}
	return Estado{Conectado: true, Situacao: "conectado"}, nil
}

// Conectar simula o pedido do QR code: devolve um QR de mentira e fica «conectando» até alguém chamar DefinirConectado(true).
func (s *Simulado) Conectar(context.Context) (QR, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.desconectou {
		return QR{}, nil // já conectado
	}
	s.conectando = true
	return QR{Imagem: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", Codigo: "SIMULADO"}, nil
}

func (s *Simulado) Desconectar(context.Context) error {
	s.DefinirConectado(false)
	return nil
}

// DefinirConectado liga ou derruba o número simulado (testes).
func (s *Simulado) DefinirConectado(c bool) {
	s.mu.Lock()
	s.desconectou = !c
	s.conectando = false
	s.mu.Unlock()
}

// Enviadas devolve uma cópia de tudo o que foi enviado.
func (s *Simulado) Enviadas() []Mensagem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mensagem(nil), s.enviadas...)
}

// Ultima devolve a última mensagem enviada ao número (E.164).
func (s *Simulado) Ultima(para string) (Mensagem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.enviadas) - 1; i >= 0; i-- {
		if s.enviadas[i].Para == para {
			return s.enviadas[i], true
		}
	}
	return Mensagem{}, false
}

// Limpar esquece o que foi enviado.
func (s *Simulado) Limpar() {
	s.mu.Lock()
	s.enviadas = nil
	s.mu.Unlock()
}
