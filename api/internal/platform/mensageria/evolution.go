package mensageria

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"nitrous/api/internal/platform/whatsapp"
)

// ControleInstancia é o que o provedor oferece para a tela «Conectar o WhatsApp» da empresa: estado, QR code e desconexão da
// instância dela. Quem implementa (Evolution e o provedor falso) é descoberto por RegistrarProvedor.
type ControleInstancia interface {
	EstadoInstancia(ctx context.Context, instancia string) (whatsapp.Estado, error)
	ConectarInstancia(ctx context.Context, instancia string) (whatsapp.QR, error)
	DesconectarInstancia(ctx context.Context, instancia string) error
	// RemoverInstancia apaga a instância no provedor (instância parada: libera o lugar no teto da plataforma).
	RemoverInstancia(ctx context.Context, instancia string) error
}

// maxDocumento é o maior arquivo enviado por WhatsApp (o PDF de um pedido tem poucas centenas de KB).
const maxDocumento = 10 << 20

// Evolution (CH) entrega o WhatsApp de cada empresa pela Evolution API própria da plataforma, com uma instância (um número) por
// empresa; o nome da instância vem de Conta.Instancia (gerado pelo servidor, nunca digitado). A chave global e a URL ficam no
// ambiente e nunca vão para o log. O cliente HTTP é o de platform/whatsapp (erros sem URL, chave nem número).
//
// Aviso: o WhatsApp não autoriza clientes não oficiais; o número da empresa pode ser banido. Por isso o envio real só liga com
// NITROUS_MENSAGERIA_ENVIO_REAL=1 (desligado por padrão) e há limites por minuto, por dia, por contato e horário de silêncio.
type Evolution struct {
	URL, Chave string
	// WebhookURL e Segredo: para onde a Evolution entrega as mensagens recebidas e o segredo que ela envia em cada chamada.
	WebhookURL, Segredo string
	// Arquivos devolve os bytes de uma chave do armazenamento (documentos).
	Arquivos func(ctx context.Context, ref string) ([]byte, error)

	mu     sync.Mutex
	vistas map[string]string // chave de idempotência -> id no WhatsApp
	ordem  []string
}

func (*Evolution) Nome() string     { return ProvedorEvolution }
func (*Evolution) Tipos() []string  { return []string{CanalWhatsApp} }
func (*Evolution) Disponivel() bool { return true }

func (e *Evolution) cliente(instancia string) *whatsapp.Evolution {
	return &whatsapp.Evolution{URL: e.URL, Chave: e.Chave, Instancia: instancia,
		WebhookURL: e.WebhookURL, WebhookSegredo: e.Segredo, WebhookEventos: []string{"MESSAGES_UPSERT", "MESSAGES_UPDATE"},
		WebhookCabecalhos: map[string]string{whatsapp.CabecalhoAssinatura: whatsapp.AssinaturaInstancia(e.Segredo, instancia)}}
}

func (e *Evolution) lembrar(chave, id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.vistas == nil {
		e.vistas = map[string]string{}
	}
	if _, ok := e.vistas[chave]; !ok {
		e.ordem = append(e.ordem, chave)
		if len(e.ordem) > 5000 {
			delete(e.vistas, e.ordem[0])
			e.ordem = e.ordem[1:]
		}
	}
	e.vistas[chave] = id
}

func (e *Evolution) Enviar(ctx context.Context, c Conta, m Mensagem) (Resultado, error) {
	e.mu.Lock()
	id, ja := e.vistas[m.Chave]
	e.mu.Unlock()
	if ja { // deduplicação por Chave (obrigatória): a mesma mensagem não sai duas vezes
		return Resultado{IDExterno: id}, nil
	}
	if c.Instancia == "" {
		return Resultado{}, Permanente(Falha("sem_instancia", "o canal não tem número conectado", errors.New("canal sem instância")))
	}
	cli := e.cliente(c.Instancia)
	para := "+" + m.Destino
	var err error
	switch m.Tipo {
	case TipoTexto:
		id, err = cli.Enviar(ctx, whatsapp.Mensagem{Para: para, Texto: m.Texto})
	case TipoDocumento, TipoImagem:
		if e.Arquivos == nil {
			return Resultado{}, Permanente(Falha("sem_armazenamento", "o arquivo não está disponível", errors.New("sem armazenamento")))
		}
		var dados []byte
		if dados, err = e.Arquivos(ctx, m.ArquivoRef); err != nil {
			return Resultado{}, Falha("arquivo_ilegivel", "não consegui ler o arquivo para enviar", err)
		}
		if len(dados) == 0 || len(dados) > maxDocumento {
			return Resultado{}, Permanente(Falha("arquivo_invalido", "o arquivo está vazio ou grande demais", fmt.Errorf("%d bytes", len(dados))))
		}
		id, err = cli.EnviarDocumento(ctx, para, m.ArquivoNome, m.ArquivoTipo, m.Texto, dados)
	default:
		return Resultado{}, Permanente(fmt.Errorf("tipo de mensagem %q não suportado", m.Tipo))
	}
	if err != nil {
		if whatsapp.Recusado(err) {
			return Resultado{}, Falha("recusado_pelo_whatsapp", "o WhatsApp recusou o envio (número sem WhatsApp ou aparelho desconectado)", err)
		}
		return Resultado{}, Falha("provedor_fora_do_ar", "o servidor de WhatsApp não respondeu", err)
	}
	e.lembrar(m.Chave, id)
	return Resultado{IDExterno: id}, nil
}

func (e *Evolution) EstadoInstancia(ctx context.Context, instancia string) (whatsapp.Estado, error) {
	return e.cliente(instancia).Estado(ctx)
}
func (e *Evolution) ConectarInstancia(ctx context.Context, instancia string) (whatsapp.QR, error) {
	return e.cliente(instancia).Conectar(ctx)
}
func (e *Evolution) DesconectarInstancia(ctx context.Context, instancia string) error {
	return e.cliente(instancia).Desconectar(ctx)
}
func (e *Evolution) RemoverInstancia(ctx context.Context, instancia string) error {
	return e.cliente(instancia).Remover(ctx)
}
