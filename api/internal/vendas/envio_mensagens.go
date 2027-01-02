package vendas

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mensageria"
)

// ComMensageria liga a fila de WhatsApp ao módulo: o envio manual do PDF (CH) usa sempre; a automação das situações (V-04) só com
// automatico=true (chave NITROUS_MENSAGERIA_SITUACAO, desligada por padrão). Sem ela, avisarSituacao só manda o e-mail, como sempre.
func (s *Service) ComMensageria(m *mensageria.Service, automatico bool) {
	s.mensagens, s.autoSituacao = m, automatico
}

// enfileirarSituacao: quando a situação tem «Enviar mensagem» marcado, a chave está ligada e a empresa tem o canal de
// WhatsApp ligado, enfileira o texto padrão do WhatsApp para o telefone do cliente. A fila confere o consentimento do
// contato (sem ele a mensagem fica «bloqueada», visível em Configurações > Canais de mensagem) e garante uma mensagem por
// pedido e situação (chave de idempotência). Roda depois do commit; uma falha só vai para o log e nunca desfaz o documento
// nem impede o e-mail.
func (s *Service) enfileirarSituacao(ctx context.Context, pedidoID, situacaoID uuid.UUID) {
	if s.mensagens == nil || !s.autoSituacao {
		return
	}
	ativo, err := s.mensagens.CanalAtivo(ctx, mensageria.CanalWhatsApp)
	if err != nil || !ativo {
		return
	}
	var e *mensageria.Entrada
	var vars map[string]string
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		sit, err := obterSituacao(ctx, tx, situacaoID)
		if err != nil || !sit.EnviarMensagem {
			return err
		}
		p, err := obterPedido(ctx, tx, pedidoID, false)
		if err != nil {
			return err
		}
		destino := destinoWhatsAppCliente(ctx, tx, p.ClienteID)
		if destino == "" {
			return nil
		}
		v, err := s.vars(ctx, tx, p, false)
		if err != nil {
			return err
		}
		e = &mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoTexto,
			Destino: destino, Texto: preencher(textoWhatsApp, v), Origem: "situacao", OrigemID: &pedidoID, Nome: p.ClienteNome, PessoaID: p.ClienteID,
			Chave: fmt.Sprintf("situacao:%s:%s:whatsapp", pedidoID, situacaoID)}
		vars = v
		return nil
	})
	if e == nil {
		return
	}
	// CH: a empresa pode ter um modelo próprio de «situação» (Configurações › Canais de mensagem); sem ele vale o texto antigo.
	if modelo, salvo, err := s.mensagens.TextoSalvo(ctx, "situacao"); err == nil && salvo {
		e.Texto = mensageria.Renderizar(modelo, map[string]string{"cliente": vars["nome_cliente"], "empresa": vars["nome_empresa"], "numero": vars["codigo"],
			"situacao": vars["situacao"], "data": vars["data"], "link": vars["link"]})
	}
	if _, err := s.mensagens.Enfileirar(ctx, *e); err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
		slog.WarnContext(ctx, "mensageria: não enfileirou o aviso da situação", "pedido", pedidoID, "err", err)
	}
}

// destinoWhatsAppCliente: o WhatsApp vai para o celular do cliente; o telefone fixo só vale na falta dele (ENT-07b, mesmo
// critério do portal, da cobrança e do aviso de entrega). Fica só no caminho de envio: a ficha da venda continua
// mostrando o telefone de sempre (ClienteTelefone). Serve ao aviso automático e ao envio manual («Enviar», ENT-07c).
func destinoWhatsAppCliente(ctx context.Context, tx pgx.Tx, clienteID *uuid.UUID) string {
	if clienteID == nil {
		return ""
	}
	var d string
	if err := tx.QueryRow(ctx, `SELECT `+br.SQLCelularOuTelefone("celular", "telefone")+` FROM pessoas WHERE id = $1`, *clienteID).Scan(&d); err != nil {
		return ""
	}
	return d
}
