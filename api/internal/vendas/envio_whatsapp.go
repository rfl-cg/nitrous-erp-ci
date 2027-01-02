package vendas

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// CH: envio do PDF do orçamento ou do pedido ao cliente por WhatsApp, pela fila da mensageria (V-04). A fila confere o consentimento do
// contato (opt-in), o horário de silêncio, os limites e as tentativas. Com o provedor falso (dev, testes, CI) nada sai de verdade, e
// em produção o envio real só existe com NITROUS_MENSAGERIA_ENVIO_REAL ligado.

type EnviarWhatsAppInput struct {
	Para                    string   `json:"para,omitempty" required:"false" doc:"Telefone com DDD. Vazio: telefone do cliente do documento"`
	Texto                   string   `json:"texto,omitempty" required:"false" maxLength:"1500" doc:"Vazio: modelo da empresa (Configurações › Canais de mensagem). Aceita {cliente}, {numero}, {total}…"`
	ConsentimentoConfirmado bool     `json:"consentimento_confirmado,omitempty" required:"false" doc:"O cliente concordou em receber mensagens por WhatsApp: registra o consentimento (responsável e data) antes de enviar. Exige poder editar o documento"`
	Chave                   string   `json:"chave,omitempty" required:"false" maxLength:"80" doc:"Repetir a chamada com a mesma chave não duplica o envio"`
	ModeloOficial           string   `json:"modelo_oficial,omitempty" required:"false" maxLength:"512" doc:"WhatsApp oficial (Meta): nome do modelo aprovado com documento (PDF) no cabeçalho. Envia o PDF mesmo fora da janela de 24 h"`
	ModeloIdioma            string   `json:"modelo_idioma,omitempty" required:"false" maxLength:"16" doc:"Idioma do modelo oficial (padrão pt_BR)"`
	ModeloVariaveis         []string `json:"modelo_variaveis,omitempty" required:"false" maxItems:"20" doc:"Variáveis {{1}}, {{2}}… do modelo oficial, na ordem"`
}

type EnvioWhatsAppResultado struct {
	Mensagem  mensageria.MensagemFila `json:"mensagem"`
	Bloqueada bool                    `json:"bloqueada" doc:"Nada foi enviado nem enfileirado: o contato ainda não deu consentimento (confirme com consentimento_confirmado)"`
	Aviso     string                  `json:"aviso" doc:"Informação ao usuário (ex.: falta o consentimento)"`
}

// EnviarWhatsApp gera o PDF do documento, guarda-o e enfileira o envio com o texto do modelo.
func (s *Service) EnviarWhatsApp(ctx context.Context, etapa string, id uuid.UUID, in EnviarWhatsAppInput) (EnvioWhatsAppResultado, error) {
	var out EnvioWhatsAppResultado
	// SEG-45: mandar documento ao cliente pede editar a etapa, como o envio por e-mail (também é o que autoriza confirmar o consentimento).
	if err := perms.Require(ctx, perm(etapa, "editar")); err != nil {
		return out, err
	}
	if s.mensagens == nil || s.arquivos == nil {
		return out, apperr.Conflict("O envio por WhatsApp não está disponível neste ambiente.")
	}
	ativo, err := s.mensagens.CanalAtivo(ctx, mensageria.CanalWhatsApp)
	if err != nil {
		return out, err
	}
	if !ativo {
		return out, apperr.Conflict("Ative o canal de WhatsApp em Configurações › Canais de mensagem para enviar por esta tela.")
	}
	var p Pedido
	var vars map[string]string
	var empresa string
	var casasValor int32 = 2 // UX-20: sem a configuração, as 2 casas de sempre
	destino := in.Para
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDoPedido(ctx, tx, id); err != nil {
			return err
		}
		var err error
		if p, err = obterPedido(ctx, tx, id, false); err != nil {
			return err
		}
		if vars, err = s.vars(ctx, tx, p, true); err != nil {
			return err
		}
		if destino == "" { // ENT-07c: celular do cliente; o fixo só na falta dele
			destino = destinoWhatsAppCliente(ctx, tx, p.ClienteID)
		}
		if prec, err := num.LerPrecisao(ctx, tx); err != nil {
			return err
		} else if prec.Valores != nil {
			casasValor = *prec.Valores
		}
		return tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&empresa)
	}); err != nil {
		return out, err
	}
	if p.Etapa != etapa {
		return out, apperr.NotFound("Documento")
	}
	if destino == "" {
		return out, apperr.InvalidMsg("O cliente não tem telefone cadastrado. Informe o número para enviar.")
	}
	if _, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, destino); err != nil {
		return out, apperr.InvalidMsg("Telefone inválido: informe DDD e número.")
	}
	var modOficial *mensageria.ModeloEnvio
	var catOficial, texto string
	if nomeModelo := strings.TrimSpace(in.ModeloOficial); nomeModelo != "" {
		if strings.TrimSpace(in.Texto) != "" {
			return out, apperr.InvalidMsg("Informe o texto ou o modelo oficial, nunca ambos.")
		}
		modOficial, catOficial, texto, err = s.mensagens.PrepararModeloDocumento(ctx, nomeModelo, in.ModeloIdioma, in.ModeloVariaveis)
		if err != nil {
			return out, err
		}
	}
	// Sem opt-in não enfileira nada: a pessoa é avisada na hora e confirma o consentimento do cliente (ou o cadastra em Canais de mensagem).
	if !in.ConsentimentoConfirmado {
		ok, err := s.mensagens.TemConsentimento(ctx, destino)
		if err != nil {
			return out, err
		}
		if !ok {
			out.Bloqueada = true
			out.Aviso = "O cliente ainda não autorizou receber mensagens por WhatsApp. Para enviar, confirme o consentimento do cliente."
			return out, nil
		}
	}
	if modOficial == nil {
		modelo := in.Texto
		if modelo == "" {
			tipo := "pedido"
			if p.Etapa == Orcamento {
				tipo = "orcamento"
			}
			if modelo, err = s.mensagens.TextoDoModelo(ctx, tipo); err != nil {
				return out, err
			}
		}
		texto = mensageria.Renderizar(modelo, map[string]string{"cliente": vars["nome_cliente"], "empresa": vars["nome_empresa"], "numero": vars["codigo"],
			"total": brl(p.Total), "data": vars["data"], "vendedor": vars["vendedor"], "link": vars["link"]})
	}
	pdf, err := pdfPedido(p, empresa, casasValor)
	if err != nil {
		return out, err
	}
	chave := in.Chave
	if chave == "" {
		chave = uuid.Must(uuid.NewV7()).String()
	}
	nomeArq := fmt.Sprintf("%s-%d.pdf", nomeEtapa(p.Etapa), p.Numero())
	ref := fmt.Sprintf("mensagens/%s/%s.pdf", authctx.Atual(ctx).TenantID, uuid.NewSHA1(uuid.NameSpaceOID, []byte(id.String()+":"+chave)))
	if err := s.arquivos.Put(ctx, ref, pdf); err != nil {
		return out, err
	}
	if in.ConsentimentoConfirmado {
		obs := fmt.Sprintf("Confirmado por %s ao enviar o %s nº %d", authctx.Atual(ctx).Nome, nomeEtapa(p.Etapa), p.Numero())
		if err := s.mensagens.ConcederConsentimento(ctx, destino, p.ClienteID, obs); err != nil {
			return out, err
		}
	}
	m, err := s.mensagens.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoDocumento,
		Destino: destino, Texto: texto, ArquivoRef: ref, ArquivoNome: nomeArq, ArquivoTipo: "application/pdf", Origem: "pedido", OrigemID: &id,
		Nome: p.ClienteNome, PessoaID: p.ClienteID, Chave: "pedido-pdf:" + id.String() + ":" + chave, Modelo: modOficial, Categoria: catOficial})
	if err != nil {
		if errors.Is(err, mensageria.ErroCanalInativo) {
			return out, apperr.Conflict("Ative o canal de WhatsApp em Configurações › Canais de mensagem para enviar por esta tela.")
		}
		return out, err
	}
	out.Mensagem = m
	if m.Estado == mensageria.EstadoBloqueada { // consentimento revogado entre a conferência e a fila, ou fora da janela de 24 h no WhatsApp oficial
		out.Bloqueada = true
		if m.Erro == mensageria.MotivoForaJanelaOficial {
			out.Aviso = "Fora da janela de 24 h do WhatsApp oficial: escolha um modelo aprovado com documento (PDF) para enviar."
		} else {
			out.Aviso = "O cliente solicitou não receber mensagens: a mensagem foi retida."
		}
	}
	if !m.Duplicada {
		_ = s.db.TxRegistrando(ctx, "vendas.registrar_envio_whatsapp", func(tx pgx.Tx) error {
			var retido error
			if out.Bloqueada {
				retido = envioRetido(out.Aviso)
			}
			if err := registrarEnvio(ctx, tx, id, "whatsapp", destino, nomeArq, retido, false, &m.ID); err != nil {
				return err
			}
			acao := "enviado_por_whatsapp"
			if retido != nil {
				acao = "envio_falhou"
			}
			return audit.Log(ctx, tx, "pedido_envio", uuid.Must(uuid.NewV7()), acao, map[string]any{"pedido_id": id, "canal": "whatsapp"})
		})
	}
	return out, nil
}
