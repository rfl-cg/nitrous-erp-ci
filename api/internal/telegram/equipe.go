package telegram

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/atendente"
	"nitrous/api/internal/conversa"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mensageria"
	pt "nitrous/api/internal/platform/texto"
)

const maxTextoEntrada = 2000

// acessoDaPessoa monta o acesso da pessoa AGORA (permissões do grupo, loja, acesso ativo): conferido a cada mensagem e a cada clique.
func (s *Service) acessoDaPessoa(ctx context.Context, v vinculo) (context.Context, error) {
	if v.User == nil {
		return ctx, apperr.Forbidden("Sem acesso.")
	}
	pr, err := s.iam.AcessoDoAtendente(ctx, v.Tenant, *v.User)
	if err != nil {
		return ctx, err
	}
	pr.Canal = "ia"
	return authctx.With(ctx, pr), nil
}

// equipe trata uma mensagem (texto, comando ou voz) de uma pessoa da equipe já conectada.
func (s *Service) equipe(ctx context.Context, o origem, token string, chat int64, v vinculo, m *MensagemRecebida, texto, cmd, chaveUpdate string) {
	if _, ligado := s.canalLigado(ctx, v.Tenant); !ligado {
		s.dizer(ctx, token, chat, msgDesligado, nil)
		return
	}
	if _, ok := s.limEmpresa.Permitir(v.Tenant.String()); !ok {
		slog.WarnContext(ctx, "telegram: empresa acima do limite", "chat", mascarar(chat))
		return
	}
	pctx, err := s.acessoDaPessoa(ctx, v)
	if err != nil {
		s.dizer(ctx, token, chat, "Não foi possível confirmar o seu acesso ao Nitrous. Se houve alguma alteração, conecte o Telegram novamente em Minha conta.", nil)
		return
	}
	_ = s.db.TxRegistrando(pctx, "telegram.vinculo.ultimo_uso", func(tx pgx.Tx) error {
		_, err := tx.Exec(pctx, `UPDATE telegram_vinculos SET ultimo_uso_em = now() WHERE id = $1`, v.ID)
		return err
	})

	switch cmd {
	case "/ajuda", "/help":
		s.dizer(ctx, token, chat, msgAjudaEquipe, nil)
		return
	case "/vender":
		s.mudarModo(pctx, token, chat, v, "vender", "Modo vender ativado. Informe o pedido do cliente, por exemplo: «duas caixas de parafuso». Para concluir, envie «confirmo». Para voltar ao Assistente: /assistente.")
		return
	case "/assistente":
		s.mudarModo(pctx, token, chat, v, "assistente", "Modo Assistente ativado. Pergunte sobre estoque, preços, pedidos e contas.")
		return
	case "/aprovacoes":
		s.listarAprovacoes(pctx, token, chat)
		return
	}
	if cmd != "" {
		s.dizer(ctx, token, chat, "Comando não reconhecido.\n"+msgAjudaEquipe, nil)
		return
	}
	if m.Voice != nil {
		t, ok := s.transcrever(pctx, token, chat, m)
		if !ok {
			return
		}
		texto = t
		s.dizer(ctx, token, chat, "Ouvi: «"+pt.UmaLinha(t)+"»", nil)
	}
	if texto == "" {
		s.dizer(ctx, token, chat, "No momento, são aceitos texto e áudio de voz.", nil)
		return
	}
	if r := []rune(texto); len(r) > maxTextoEntrada {
		texto = string(r[:maxTextoEntrada])
	}
	var modo string
	_ = s.db.TxRegistrando(pctx, "telegram.vinculo.modo", func(tx pgx.Tx) error {
		_, err := db.Opcional(tx.QueryRow(pctx, `SELECT modo FROM telegram_vinculos WHERE id = $1`, v.ID), &modo)
		return err
	})
	if modo == "vender" {
		s.vender(pctx, token, chat, texto)
		return
	}
	s.assistente(pctx, token, chat, v, texto, chaveUpdate)
}

func (s *Service) mudarModo(ctx context.Context, token string, chat int64, v vinculo, modo, resposta string) {
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE telegram_vinculos SET modo = $2 WHERE id = $1`, v.ID, modo)
		return err
	}); err != nil {
		s.dizer(ctx, token, chat, mensagemDeErro(err), nil)
		return
	}
	s.dizer(ctx, token, chat, resposta, nil)
}

// transcrever baixa o áudio de voz e o transcreve pelo MESMO provedor e pelo mesmo registro de gasto da conversa que vende.
func (s *Service) transcrever(ctx context.Context, token string, chat int64, m *MensagemRecebida) (string, bool) {
	if s.conv == nil {
		s.dizer(ctx, token, chat, "A transcrição de voz não está ativada. Envie o pedido por texto.", nil)
		return "", false
	}
	if m.Voice.FileSize > maxArquivo {
		s.dizer(ctx, token, chat, "O áudio excede o limite. Envie um áudio de até 60 segundos.", nil)
		return "", false
	}
	audio, err := s.api.Baixar(ctx, token, m.Voice.FileID)
	if err != nil {
		slog.WarnContext(ctx, "telegram: não consegui baixar o áudio", "chat", mascarar(chat), "erro", Mascarar(err.Error()))
		s.dizer(ctx, token, chat, "Não foi possível baixar o áudio. Tente novamente ou envie por texto.", nil)
		return "", false
	}
	out, err := s.conv.Transcrever(ctx, audio, "", m.Voice.Duration*1000)
	if err != nil {
		s.dizer(ctx, token, chat, mensagemDeErro(err), nil)
		return "", false
	}
	if strings.TrimSpace(out.Texto) == "" {
		s.dizer(ctx, token, chat, "Não foi possível compreender o áudio. Tente novamente ou envie por texto.", nil)
		return "", false
	}
	return out.Texto, true
}

// assistente conversa com o Assistente do ERP: o mesmo service do atendente do WhatsApp.
func (s *Service) assistente(ctx context.Context, token string, chat int64, v vinculo, texto, chaveUpdate string) {
	if s.atend == nil {
		return
	}
	r, ok := s.atend.Turno(ctx, assistente.CanalTelegram, *v.User, "tg:"+chaveUpdate, texto, mascarar(chat))
	if !ok {
		return
	}
	partes := atendente.TextoSimples(r.Texto, s.cfg.AppURL)
	if len(partes) == 0 {
		return
	}
	var botoes [][]BotaoInline
	for i, id := range r.Propostas {
		rotulo := ""
		if len(r.Propostas) > 1 {
			rotulo = " " + strconv.Itoa(i+1)
		}
		botoes = append(botoes, []BotaoInline{
			{Text: "Confirmar" + rotulo, CallbackData: s.assin.Dados(BotaoProposta, OpAprovar, id, chat)},
			{Text: "Cancelar" + rotulo, CallbackData: s.assin.Dados(BotaoProposta, OpRejeitar, id, chat)},
		})
	}
	for i, p := range partes {
		if i == len(partes)-1 {
			s.dizer(ctx, token, chat, p, botoes)
		} else {
			s.dizer(ctx, token, chat, p, nil)
		}
	}
}

// vender usa a conversa que opera o ERP (CO-01): o mesmo interpretador, os mesmos cartões, com listas numeradas e «confirmo».
func (s *Service) vender(ctx context.Context, token string, chat int64, texto string) {
	if s.conv == nil {
		s.dizer(ctx, token, chat, "A conversa que vende não está disponível.", nil)
		return
	}
	out, err := s.conv.Executar(ctx, conversa.ComandoInput{Texto: texto, UsarIA: true})
	if err != nil {
		s.dizer(ctx, token, chat, mensagemDeErro(err), nil)
		return
	}
	s.enviarConversa(ctx, token, chat, out)
}

func (s *Service) enviarConversa(ctx context.Context, token string, chat int64, out conversa.ComandoOutput) {
	texto := TextoDaConversa(out, s.cfg.AppURL)
	var botoes [][]BotaoInline
	for _, c := range out.Cartoes {
		if c.Tipo == conversa.TipoConfirmacao {
			id := impressaoDoPedido(out.Pedido)
			botoes = [][]BotaoInline{{
				{Text: "Gerar orçamento", CallbackData: s.assin.Dados(BotaoVenda, OpAprovar, id, chat)},
				{Text: "Cancelar", CallbackData: s.assin.Dados(BotaoVenda, OpRejeitar, id, chat)},
			}}
		}
	}
	partes := partirTexto(texto)
	for i, p := range partes {
		if i == len(partes)-1 {
			s.dizer(ctx, token, chat, p, botoes)
		} else {
			s.dizer(ctx, token, chat, p, nil)
		}
	}
}

// impressaoDoPedido resume a versão do rascunho (pedido, cliente, condição, desconto, total e linhas) num id: o botão «Gerar orçamento» só
// vale enquanto o rascunho for exatamente o que a pessoa viu.
func impressaoDoPedido(p conversa.PedidoVivo) uuid.UUID {
	h := sha256.New()
	ptr := func(u *uuid.UUID) string {
		if u == nil {
			return "-"
		}
		return u.String()
	}
	fmt.Fprint(h, ptr(p.PedidoID), "|", ptr(p.ClienteID), "|", p.Condicao, "|", p.Desconto, "|", p.Total)
	for _, l := range p.Itens {
		fmt.Fprint(h, "|", l.ItemID.String(), ":", l.Quantidade, ":", l.ValorUnit)
	}
	var id uuid.UUID
	copy(id[:], h.Sum(nil)[:16])
	return id
}

// BotaoVenda é o botão da conversa que vende (confirmar ou cancelar o orçamento).
const BotaoVenda = 'v'

// listarAprovacoes manda um cartão com botões para cada pedido que a pessoa pode decidir agora.
func (s *Service) listarAprovacoes(ctx context.Context, token string, chat int64) {
	n := 0
	if s.aprov != nil {
		if pg, err := s.aprov.Listar(ctx, aprovacao.AprovacaoFiltro{Estado: "pendente", Page: 1, PerPage: 5}); err == nil {
			for _, a := range pg.Items {
				if !a.PodeDecidir {
					continue
				}
				n++
				pede := "R$ " + pt.UmaLinha(a.Valor)
				if a.ValorOculto {
					pede = "aprovação"
				}
				texto := fmt.Sprintf("Aprovação pedida: %s\n%s pede %s (%s).", pt.UmaLinha(a.AlvoDescricao), pt.UmaLinha(a.Solicitante), pede, pt.UmaLinha(a.LojaNome))
				if a.Teto != "" {
					texto += "\nAprovar libera o limite: " + a.Teto + "."
				}
				if a.TetoResumo != "" {
					texto += "\n" + pt.UmaLinha(a.TetoResumo)
				}
				if a.MotivoPedido != "" {
					texto += "\nMotivo: " + pt.UmaLinha(a.MotivoPedido)
				}
				s.dizer(ctx, token, chat, texto, s.botoesDecisao(BotaoAlcada, a.ID, chat))
			}
		}
	}
	if s.apmcp != nil {
		if pg, err := s.apmcp.Listar(ctx, aprovacaomcp.McpPedidoFiltro{Estado: "pendente", Page: 1, PerPage: 5}); err == nil {
			for _, a := range pg.Items {
				if !a.PodeDecidir {
					continue
				}
				n++
				texto := fmt.Sprintf("Solicitação de um agente de IA: %s\n%s (risco %s). %s", pt.UmaLinha(a.Titulo), pt.UmaLinha(a.Agente), pt.UmaLinha(a.Risco), pt.UmaLinha(a.Resumo))
				s.dizer(ctx, token, chat, texto, s.botoesDecisao(BotaoMCP, a.ID, chat))
			}
		}
	}
	if n == 0 {
		s.dizer(ctx, token, chat, "Nenhuma solicitação aguardando a sua decisão.", nil)
	}
}

func (s *Service) botoesDecisao(tipo byte, id uuid.UUID, chat int64) [][]BotaoInline {
	return [][]BotaoInline{{
		{Text: "Aprovar", CallbackData: s.assin.Dados(tipo, OpAprovar, id, chat)},
		{Text: "Rejeitar", CallbackData: s.assin.Dados(tipo, OpRejeitar, id, chat)},
	}}
}

// BotoesDeAprovacao devolve os botões assinados de um pedido, para quem enfileira a mensagem (o espelho do sino).
func (s *Service) BotoesDeAprovacao(tipo byte, id uuid.UUID, chat int64) [][]mensageria.Botao {
	var out [][]mensageria.Botao
	for _, linha := range s.botoesDecisao(tipo, id, chat) {
		var l []mensageria.Botao
		for _, b := range linha {
			l = append(l, mensageria.Botao{Texto: b.Text, Dados: b.CallbackData})
		}
		out = append(out, l)
	}
	return out
}

// clicar trata o toque num botão. Os dados são conferidos (assinatura amarrada ao chat) e, em seguida, as permissões da pessoa são
// conferidas DE NOVO pelo service que decide: o botão nunca vale mais do que a pessoa pode fazer agora.
func (s *Service) clicar(ctx context.Context, o origem, token string, chat int64, cb *Callback, equipe *vinculo) {
	responder := func(t string) { _ = s.api.ResponderCallback(ctx, token, cb.ID, t) }
	tipo, op, id, ok := s.assin.Conferir(cb.Data, chat)
	if !ok {
		slog.WarnContext(ctx, "telegram: botão com dados inválidos", "chat", mascarar(chat))
		responder("Botão inválido ou vencido.")
		return
	}
	if tipo == BotaoConsent {
		responder("")
		s.consentir(ctx, o, token, chat, cb, id, op)
		return
	}
	if equipe == nil {
		responder("Conecte o Telegram ao Nitrous primeiro.")
		return
	}
	pctx, err := s.acessoDaPessoa(ctx, *equipe)
	if err != nil {
		responder("Seu acesso não permite esta ação no momento.")
		return
	}
	if _, ligado := s.canalLigado(ctx, equipe.Tenant); !ligado {
		responder("O Telegram está desativado pela sua empresa.")
		return
	}
	aprova := op == OpAprovar
	var resposta string
	switch tipo {
	case BotaoAlcada:
		if s.cfg.ExigeSegundoFator != nil && s.cfg.ExigeSegundoFator(pctx, "alcada", id) {
			responder("Esta aprovação exige confirmação em duas etapas. Decida no Nitrous.")
			return
		}
		if aprova {
			a, err := s.aprov.Aprovar(pctx, id, aprovacao.DecisaoInput{})
			resposta = resultado(err, aprovacaomcp.DesfechoDoVoto(pt.UmaLinha(a.AlvoDescricao), a.Estado))
		} else {
			a, err := s.aprov.Rejeitar(pctx, id, aprovacao.DecisaoInput{Motivo: "Rejeitado pelo Telegram"})
			resposta = resultado(err, "Rejeitado: "+pt.UmaLinha(a.AlvoDescricao)+".")
		}
	case BotaoMCP:
		if s.cfg.ExigeSegundoFator != nil && s.cfg.ExigeSegundoFator(pctx, "mcp", id) {
			responder("Esta aprovação exige confirmação em duas etapas. Decida no Nitrous.")
			return
		}
		if aprova {
			a, err := s.apmcp.Aprovar(pctx, id)
			cabeca, motivo := aprovacaomcp.Desfecho(pt.UmaLinha(a.Titulo), a.Estado == "falhou", pt.UmaLinha(a.ErroExecucao))
			resposta = resultado(err, strings.TrimSpace(cabeca+". "+motivo))
		} else {
			a, err := s.apmcp.Rejeitar(pctx, id, aprovacaomcp.McpDecisaoInput{Motivo: "Rejeitado pelo Telegram"})
			resposta = resultado(err, "Rejeitado: "+pt.UmaLinha(a.Titulo)+".")
		}
	case BotaoProposta:
		resposta = s.atend.DecidirProposta(pctx, assistente.CanalTelegram, *equipe.User, id, aprova)
	case BotaoVenda:
		// o botão vale só para o rascunho que a pessoa viu: se o pedido mudou (item, cliente, condição, desconto) ou já foi encerrado, recusa
		est, err := s.conv.Estado(pctx)
		if err != nil || est.Pedido.Estado != "aberto" || impressaoDoPedido(est.Pedido) != id {
			responder("")
			s.tirarBotoes(ctx, token, chat, cb)
			s.dizer(ctx, token, chat, "O orçamento foi alterado (ou encerrado) após o envio deste botão. Confira o resumo atual e confirme novamente.", nil)
			return
		}
		tq := &conversa.Toque{Tipo: "confirmar"}
		if !aprova {
			tq.Tipo = "cancelar"
		}
		out, err := s.conv.Executar(pctx, conversa.ComandoInput{Toque: tq})
		if err != nil {
			resposta = mensagemDeErro(err)
		} else {
			responder("")
			s.tirarBotoes(ctx, token, chat, cb)
			s.enviarConversa(pctx, token, chat, out)
			s.auditarClique(pctx, equipe, tipo, op, id)
			return
		}
	default:
		responder("Botão desconhecido.")
		return
	}
	responder("")
	s.tirarBotoes(ctx, token, chat, cb)
	s.dizer(ctx, token, chat, resposta, nil)
	s.auditarClique(pctx, equipe, tipo, op, id)
}

func (s *Service) tirarBotoes(ctx context.Context, token string, chat int64, cb *Callback) {
	if cb.Message != nil {
		_ = s.api.TirarBotoes(ctx, token, chatEmTexto(chat), cb.Message.MessageID)
	}
}

func (s *Service) auditarClique(ctx context.Context, v *vinculo, tipo, op byte, id uuid.UUID) {
	_ = s.db.TxRegistrando(ctx, "telegram.auditoria.botao", func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "telegram", v.ID, "botao", map[string]any{"tipo": string(tipo), "decisao": string(op), "alvo": id})
	})
}

func resultado(err error, ok string) string {
	if err != nil {
		return "Não foi possível: " + mensagemDeErro(err)
	}
	return ok
}
