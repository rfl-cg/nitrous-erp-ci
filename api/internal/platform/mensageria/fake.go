package mensageria

import (
	"context"
	"fmt"
	"sync"

	"nitrous/api/internal/platform/whatsapp"
)

// Enviada é uma mensagem registrada pelo provedor falso.
type Enviada struct {
	Conta     Conta
	Mensagem  Mensagem
	IDExterno string
}

// Fake é o provedor de desenvolvimento e de testes: não fala com ninguém, só guarda o que recebeu (como o Memoria do
// e-mail e o Mailpit). Nunca é registrado em produção.
type Fake struct {
	mu       sync.Mutex
	enviadas []Enviada
	falhas   int   // próximas chamadas que falham de forma passageira
	definit  error // quando não nulo, as próximas chamadas falham com este erro até Reiniciar
	seq      int
	// PareamentoManual deixa a instância «conectando» depois de Conectar, até Parear (padrão: conecta na hora).
	PareamentoManual bool
	instancias       map[string]string
	removidas        []string
	midias           map[string][]byte // arquivos que o «cliente» mandou (ReceberMidia)
	// Gancho roda dentro de Enviar, antes de responder (os testes simulam a reserva sendo tomada durante o envio).
	Gancho func()
}

func (f *Fake) Nome() string     { return ProvedorFake }
func (f *Fake) Tipos() []string  { return []string{CanalWhatsApp, CanalTelegram} }
func (f *Fake) Disponivel() bool { return true }

func (f *Fake) Enviar(_ context.Context, c Conta, m Mensagem) (Resultado, error) {
	if f.Gancho != nil {
		f.Gancho()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.definit != nil {
		return Resultado{}, f.definit
	}
	if f.falhas > 0 {
		f.falhas--
		return Resultado{}, fmt.Errorf("falha passageira simulada")
	}
	f.seq++
	id := fmt.Sprintf("fake-%d", f.seq)
	f.enviadas = append(f.enviadas, Enviada{Conta: c, Mensagem: m, IDExterno: id})
	return Resultado{IDExterno: id}, nil
}

// ReceberMidia guarda um arquivo que o cliente «mandou», para o BaixarMidia devolver. Reiniciar não apaga: os ids não se repetem.
func (f *Fake) ReceberMidia(ref string, dados []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.midias == nil {
		f.midias = map[string][]byte{}
	}
	f.midias[ref] = dados
}

// BaixarMidia do provedor falso: o que ReceberMidia guardou, com o mesmo teto dos reais.
func (f *Fake) BaixarMidia(_ context.Context, _ Conta, ref string, max int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.midias[ref]
	if !ok {
		return nil, fmt.Errorf("mídia desconhecida no falso")
	}
	if len(b) > max {
		return nil, whatsapp.ErrMidiaGrande
	}
	return b, nil
}

// FalharProximas faz as n próximas chamadas falharem com erro passageiro.
func (f *Fake) FalharProximas(n int) { f.mu.Lock(); f.falhas = n; f.mu.Unlock() }

// FalharSempre faz todas as chamadas falharem com err (use Permanente(...) para erro definitivo); nil desfaz.
func (f *Fake) FalharSempre(err error) { f.mu.Lock(); f.definit = err; f.mu.Unlock() }

// Enviadas devolve uma cópia do que foi registrado.
func (f *Fake) Enviadas() []Enviada {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Enviada(nil), f.enviadas...)
}

// Reiniciar zera o registro e as falhas simuladas.
func (f *Fake) Reiniciar() {
	f.mu.Lock()
	f.enviadas, f.falhas, f.definit = nil, 0, nil
	f.instancias, f.PareamentoManual, f.removidas = nil, false, nil
	f.mu.Unlock()
}

// ---------- Conexão simulada (CH): a instância da empresa ----------

// Conexao do provedor falso: Conectar devolve um QR de mentira e já deixa a instância conectada (PareamentoManual = true
// mantém «conectando» até Parear). Desconectar derruba.
func (f *Fake) estadoDe(inst string) string {
	if f.instancias == nil {
		return "desconectado"
	}
	if s, ok := f.instancias[inst]; ok {
		return s
	}
	return "desconectado"
}

func (f *Fake) EstadoInstancia(_ context.Context, inst string) (whatsapp.Estado, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.estadoDe(inst)
	return whatsapp.Estado{Conectado: s == "conectado", Situacao: s}, nil
}

func (f *Fake) ConectarInstancia(_ context.Context, inst string) (whatsapp.QR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.instancias == nil {
		f.instancias = map[string]string{}
	}
	if f.instancias[inst] == "conectado" {
		return whatsapp.QR{}, nil
	}
	f.instancias[inst] = "conectando"
	if !f.PareamentoManual {
		f.instancias[inst] = "conectado"
	}
	return whatsapp.QR{Imagem: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", Codigo: "SIMULADO"}, nil
}

func (f *Fake) DesconectarInstancia(_ context.Context, inst string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.instancias == nil {
		f.instancias = map[string]string{}
	}
	f.instancias[inst] = "desconectado"
	return nil
}

func (f *Fake) RemoverInstancia(_ context.Context, inst string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.instancias, inst)
	f.removidas = append(f.removidas, inst)
	return nil
}

// Removidas lista as instâncias apagadas pelo ciclo de vida (testes).
func (f *Fake) Removidas() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removidas...)
}

// Parear conclui o pareamento de uma instância em «conectando» (testes com PareamentoManual).
func (f *Fake) Parear(inst string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.instancias == nil {
		f.instancias = map[string]string{}
	}
	f.instancias[inst] = "conectado"
}
