package financeiro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// BOL-01: «Enviar boleto». O e-mail leva o boleto em PDF anexo, com a linha digitável e o Pix copia e cola no corpo, pelo
// SMTP da empresa (modelo de e-mail «boleto»). É e-mail transacional (a cobrança que o cliente espera), não promoção:
// não passa pelo consentimento de marketing. A lista de endereços suprimidos (descadastro e retorno de erro) vale só para o SMTP
// da plataforma; o servidor próprio da empresa não consulta essa lista (ela não é exposta ao envio da empresa).
// O WhatsApp só vale com a chave NITROUS_MENSAGERIA_SITUACAO ligada e o canal da empresa ativo; a fila confere o consentimento.

const (
	EnvioBoletoEnviado   = "enviado"
	EnvioBoletoJaEnviado = "ja_enviado"
	EnvioBoletoErro      = "erro"

	// CodigoBoletoJaEnviado marca o 409 do boleto que já saiu por este canal: a tela oferece o reenvio (reenviar=true) em vez de mostrar erro.
	CodigoBoletoJaEnviado = "boleto_ja_enviado"

	maxBoletosPorLote = 10 // a tela manda em levas de 10 e mostra o andamento; evita requisição longa demais

	assuntoBoletoPadrao = "Boleto bancário nº [codigo] - vencimento [vencimento]"
	corpoBoletoPadrao   = "Olá, [cliente].\n\nSegue o boleto nº [codigo], no valor de R$ [valor], com vencimento em [vencimento].\n\n[link]\n\nAtenciosamente,\n[empresa]"
	textoBoletoWhats    = "Olá, [cliente]. Boleto nº [codigo], R$ [valor], vencimento [vencimento].\n\n[link]\n\n[empresa]"
)

// ComMensageria liga o WhatsApp do «Enviar boleto» (chave geral NITROUS_MENSAGERIA_SITUACAO). Sem ela, só e-mail.
func (s *Service) ComMensageria(m *mensageria.Service) *Service {
	s.msg = m
	return s
}

type EnvioBoletoInput struct {
	Para            string   `json:"para,omitempty" required:"false" maxLength:"200" doc:"Destinatário. Vazio: o do cliente. Apenas e-mail do cadastro do cliente ou dos contatos; outro endereço exige config.gerais. A alteração é registrada no histórico"`
	Canal           string   `json:"canal,omitempty" required:"false" enum:"email,whatsapp," doc:"Padrão: email. WhatsApp só com a chave geral ativada e o canal da empresa ativo"`
	Reenviar        bool     `json:"reenviar,omitempty" required:"false" doc:"Confirma o reenvio de um boleto que já foi enviado por este canal"`
	ModeloOficial   string   `json:"modelo_oficial,omitempty" required:"false" maxLength:"512" doc:"WhatsApp oficial (Meta): modelo aprovado com documento (PDF) no cabeçalho. Envia o PDF do boleto mesmo fora da janela de 24 h"`
	ModeloIdioma    string   `json:"modelo_idioma,omitempty" required:"false" maxLength:"16" doc:"Idioma do modelo oficial (padrão pt_BR)"`
	ModeloVariaveis []string `json:"modelo_variaveis,omitempty" required:"false" maxItems:"20" doc:"Variáveis {{1}}, {{2}}… do modelo oficial, na ordem. Aceita [cliente], [codigo], [valor], [vencimento] e [empresa]"`
}

type EnvioBoleto struct {
	LancamentoID     uuid.UUID  `json:"lancamento_id"`
	LancamentoNumero int64      `json:"lancamento_numero"`
	BoletoID         *uuid.UUID `json:"boleto_id"`
	Cliente          string     `json:"cliente"`
	Canal            string     `json:"canal" enum:"email,whatsapp"`
	Status           string     `json:"status" enum:"enviado,ja_enviado,erro" doc:"ja_enviado = já enviado anteriormente por este canal; envie novamente com reenviar=true depois de confirmar"`
	Para             string     `json:"para" sensivel:"contato"`
	Mensagem         string     `json:"mensagem" doc:"O que aconteceu, em português"`
	EnviadoAntesEm   *time.Time `json:"enviado_antes_em" doc:"Data e hora do envio anterior (em ja_enviado)"`
}

type EnvioBoletoLoteInput struct {
	LancamentoIDs   []uuid.UUID `json:"lancamento_ids" minItems:"1" maxItems:"10" doc:"Contas a receber que já têm boleto"`
	Canal           string      `json:"canal,omitempty" required:"false" enum:"email,whatsapp,"`
	Reenviar        bool        `json:"reenviar,omitempty" required:"false" doc:"Reenvia também os que já saíram por este canal"`
	ModeloOficial   string      `json:"modelo_oficial,omitempty" required:"false" maxLength:"512" doc:"WhatsApp oficial (Meta): modelo aprovado com documento (PDF) no cabeçalho"`
	ModeloIdioma    string      `json:"modelo_idioma,omitempty" required:"false" maxLength:"16" doc:"Idioma do modelo oficial (padrão pt_BR)"`
	ModeloVariaveis []string    `json:"modelo_variaveis,omitempty" required:"false" maxItems:"20" doc:"Variáveis {{1}}, {{2}}… do modelo oficial (aceita [cliente], [codigo], [valor], [vencimento] e [empresa])"`
}

type EnvioBoletoLote struct {
	Itens      []EnvioBoleto `json:"itens" doc:"Um por conta, na ordem pedida"`
	Enviados   int           `json:"enviados"`
	JaEnviados int           `json:"ja_enviados"`
	Erros      int           `json:"erros"`
}

// exigirEnvioBoleto: mandar boleto ao cliente é uma ação (editar boletos) e lê a conta a receber.
func exigirEnvioBoleto(ctx context.Context) error {
	if err := perms.Require(ctx, "financeiro.boletos.editar"); err != nil {
		return err
	}
	return perms.Require(ctx, "financeiro.receber.ver")
}

// EnviarBoleto manda o boleto da conta a receber ao cliente. Boleto já enviado por este canal exige reenviar=true.
func (s *Service) EnviarBoleto(ctx context.Context, lancamentoID uuid.UUID, in EnvioBoletoInput) (EnvioBoleto, error) {
	if err := exigirEnvioBoleto(ctx); err != nil {
		return EnvioBoleto{}, err
	}
	r, err := s.enviarBoleto(ctx, lancamentoID, in)
	if err != nil {
		return r, err
	}
	if r.Status == EnvioBoletoJaEnviado {
		return r, apperr.ConflictCode(CodigoBoletoJaEnviado, r.Mensagem)
	}
	return r, nil
}

// EnviarBoletosLote envia vários de uma vez e mostra o resultado de cada um: uma falha não impede os outros.
func (s *Service) EnviarBoletosLote(ctx context.Context, in EnvioBoletoLoteInput) (EnvioBoletoLote, error) {
	if err := exigirEnvioBoleto(ctx); err != nil {
		return EnvioBoletoLote{}, err
	}
	if len(in.LancamentoIDs) == 0 || len(in.LancamentoIDs) > maxBoletosPorLote {
		return EnvioBoletoLote{}, apperr.Invalid(map[string]string{"lancamento_ids": fmt.Sprintf("Envie de 1 a %d contas por vez.", maxBoletosPorLote)})
	}
	out := EnvioBoletoLote{Itens: make([]EnvioBoleto, 0, len(in.LancamentoIDs))}
	vistos := map[uuid.UUID]bool{}
	for _, id := range in.LancamentoIDs {
		if vistos[id] {
			continue
		}
		vistos[id] = true
		r, err := s.enviarBoleto(ctx, id, EnvioBoletoInput{Canal: in.Canal, Reenviar: in.Reenviar, ModeloOficial: in.ModeloOficial, ModeloIdioma: in.ModeloIdioma, ModeloVariaveis: in.ModeloVariaveis})
		if err != nil {
			r.LancamentoID, r.Status, r.Mensagem = id, EnvioBoletoErro, mensagemDoErro(ctx, err)
			if r.Canal == "" {
				r.Canal = canalBoleto(in.Canal)
			}
		}
		switch r.Status {
		case EnvioBoletoEnviado:
			out.Enviados++
		case EnvioBoletoJaEnviado:
			out.JaEnviados++
		default:
			out.Erros++
		}
		out.Itens = append(out.Itens, r)
	}
	return out, nil
}

func mensagemDoErro(ctx context.Context, err error) string {
	if ae, ok := apperr.As(err); ok {
		if ae.Msg != "" {
			return ae.Msg
		}
		for _, m := range ae.Fields {
			return m
		}
		if ae.Kind == apperr.KindForbidden {
			return "Sem permissão para esta conta."
		}
		if ae.Kind == apperr.KindNotFound {
			return "Conta não encontrada."
		}
	}
	slog.WarnContext(ctx, "enviar boleto: erro inesperado", "err", err)
	return "Não foi possível enviar. Tente novamente."
}

func canalBoleto(c string) string {
	if c == mensageria.CanalWhatsApp {
		return c
	}
	return "email"
}

const (
	envioAndamentoMin = 10 // um envio «enviando» há mais que isto é tratado como travado (o processo caiu) e não bloqueia
	cotaPadraoEnvio   = 300
)

// ComLimiteEnvioBoleto define a cota de boletos enviados por hora, por empresa (padrão 300).
func (s *Service) ComLimiteEnvioBoleto(n int) *Service {
	s.limiteEnvioBoleto = n
	return s
}

func (s *Service) cotaEnvio() int {
	if s.limiteEnvioBoleto > 0 {
		return s.limiteEnvioBoleto
	}
	return cotaPadraoEnvio
}

// enderecosDoCliente são os e-mails do cadastro do cliente (principal e contatos): os únicos destinos livres do envio.
func enderecoPermitido(para string, email string, contatos []string) bool {
	p := strings.ToLower(strings.TrimSpace(para))
	if p == "" {
		return false
	}
	if strings.ToLower(strings.TrimSpace(email)) == p {
		return true
	}
	for _, c := range contatos {
		if strings.ToLower(strings.TrimSpace(c)) == p {
			return true
		}
	}
	return false
}

func (s *Service) enviarBoleto(ctx context.Context, lancID uuid.UUID, in EnvioBoletoInput) (EnvioBoleto, error) {
	out := EnvioBoleto{LancamentoID: lancID, Canal: canalBoleto(in.Canal)}
	whats := out.Canal == mensageria.CanalWhatsApp
	if !whats && strings.TrimSpace(in.ModeloOficial) != "" {
		return out, apperr.Invalid(map[string]string{"modelo_oficial": "Modelo oficial do WhatsApp só vale quando o canal é whatsapp."})
	}
	if whats && s.msg == nil {
		return out, apperr.Conflict("O envio por WhatsApp está desativado neste ambiente.")
	}
	if !whats && !mailer.AtivoPara(ctx, s.mail) {
		return out, apperr.Conflict("O envio de e-mail não está configurado. Configure o SMTP da empresa em Configurações.")
	}

	// 1) qual boleto, para onde vai e a reserva do envio (a linha «enviando» vale como trava e como cota)
	var boletoID, lojaID, envioID uuid.UUID
	var situacao, email, fone string
	var pessoa *uuid.UUID
	var contatos []string
	var antes *time.Time
	var tentativa int
	para := destinoDigitado(in.Para)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		x, err := carregar(ctx, tx, Receber, lancID, false)
		if err != nil {
			return err
		}
		out.LancamentoNumero, out.Cliente, pessoa, lojaID = x.Numero, x.PessoaNome, x.PessoaID, x.LojaID
		err = tx.QueryRow(ctx, `SELECT id, situacao FROM boletos WHERE lancamento_id = $1 AND situacao NOT IN ('cancelado','rejeitado')
			ORDER BY created_at DESC LIMIT 1`, lancID).Scan(&boletoID, &situacao)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("Esta conta não tem boleto. Gere o boleto antes de enviar.")
		}
		if err != nil {
			return err
		}
		if err := exigirLojaDoBoleto(ctx, tx, boletoID); err != nil {
			return err
		}
		if situacao == BoletoPago {
			return apperr.Conflict("O boleto desta conta já foi pago.")
		}
		out.BoletoID = &boletoID
		if pessoa != nil {
			if err := tx.QueryRow(ctx, `SELECT coalesce(email,''), coalesce(nullif(celular,''), telefone, '') FROM pessoas WHERE id = $1`, *pessoa).Scan(&email, &fone); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT valor FROM pessoa_contatos WHERE pessoa_id = $1`, *pessoa)
			if err != nil {
				return err
			}
			if contatos, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
		}
		padrao := email
		if whats {
			padrao = fone
		}
		// destinatário diferente do cadastro: só e-mail do próprio cliente (principal ou contatos); endereço livre exige config.gerais
		alterado, livre := para != "" && para != padrao, false
		if alterado && !whats {
			if !enderecoPermitido(para, email, contatos) {
				if !perms.Has(ctx, "config.gerais") {
					return apperr.Forbidden("Só é possível enviar para o e-mail do cliente ou dos contatos dele. Outro endereço exige a permissão de configurações gerais.")
				}
				livre = true
			}
		} else if alterado && whats && !perms.Has(ctx, "config.gerais") {
			return apperr.Forbidden("O WhatsApp só envia ao telefone do cliente. Outro número exige a permissão de configurações gerais.")
		} else if alterado {
			livre = true
		}
		// trava por boleto e canal: dois envios ao mesmo tempo esperam um pelo outro
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, boletoID.String()+":"+out.Canal); err != nil {
			return err
		}
		var emAndamento bool
		var jaEnviado bool
		if err := tx.QueryRow(ctx, `SELECT
				coalesce(bool_or(status = 'enviando' AND created_at > now() - make_interval(mins => $3)), false),
				coalesce(bool_or(status = 'enviado'), false),
				max(created_at) FILTER (WHERE status = 'enviado'),
				coalesce(max(tentativa), 0)
			FROM boleto_envios WHERE boleto_id = $1 AND canal = $2`, boletoID, out.Canal, envioAndamentoMin).Scan(&emAndamento, &jaEnviado, &antes, &tentativa); err != nil {
			return err
		}
		if emAndamento {
			return apperr.Conflict("O envio deste boleto já está em andamento. Aguarde alguns instantes.")
		}
		if jaEnviado && !in.Reenviar {
			out.Status, out.EnviadoAntesEm = EnvioBoletoJaEnviado, antes
			out.Mensagem = "Este boleto já foi enviado por " + map[bool]string{false: "e-mail", true: "WhatsApp"}[whats]
			if antes != nil {
				out.Mensagem += " em " + br.DataHoraBREm(*antes)
			}
			out.Mensagem += ". Confirme para enviar novamente."
			return nil
		}
		// cota por hora da empresa; o reenvio também conta
		var usados int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boleto_envios WHERE created_at > now() - interval '1 hour' AND status IN ('enviando','enviado')`).Scan(&usados); err != nil {
			return err
		}
		if usados >= s.cotaEnvio() {
			return apperr.TooManyRequests(fmt.Sprintf("Limite de %d boletos enviados por hora atingido. Tente novamente mais tarde.", s.cotaEnvio()), time.Hour)
		}
		if !whats { // mesmo teto por lançamento e por usuário do Pix, recibo e fatura (SEG-52/53): não há segundo limitador de caixa de cliente
			if err := s.limitarEnvio(ctx, lancID); err != nil {
				return err
			}
		}
		tentativa++
		if err := tx.QueryRow(ctx, `INSERT INTO boleto_envios (loja_id, boleto_id, lancamento_id, canal, tentativa, para, ator_nome)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, lojaID, boletoID, lancID, out.Canal, tentativa, para, authctx.Atual(ctx).Nome).Scan(&envioID); err != nil {
			return err
		}
		if alterado {
			// o destino alterado fica no histórico ANTES de o envio sair, com o original e o novo
			return audit.Log(ctx, tx, "lancamento", lancID, "boleto_destino_alterado", map[string]any{"boleto_id": boletoID.String(), "canal": out.Canal, "original": padrao, "novo": para, "livre": livre})
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if out.Status == EnvioBoletoJaEnviado {
		return out, nil
	}
	if para == "" {
		para = email
		if whats {
			para = fone
		}
	}

	// 2) monta e envia (fora de qualquer transação); o resultado vai para a linha reservada
	falha := func(e error) (EnvioBoleto, error) {
		s.fecharEnvio(ctx, envioID, "falhou", out.Para, mensagemDoErro(ctx, e))
		return out, e
	}
	d, err := s.boletoDetalhe(ctx, boletoID) // a permissão (editar) já foi conferida em exigirEnvioBoleto
	if err != nil {
		return falha(err)
	}
	var empresa string
	var modelo FinModeloEmail
	var msg mailer.Msg
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if modelo, err = modeloEmail(ctx, tx, "boleto", assuntoBoletoPadrao, corpoBoletoPadrao); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa); err != nil {
			return err
		}
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, lojaID, mailer.Msg{LojaID: lojaID})
		return nil
	})
	if err != nil {
		return falha(err)
	}
	bloco := "Linha digitável: " + d.LinhaDigitavel
	if d.PixCopiaECola != "" {
		bloco += "\n\nPix copia e cola:\n" + d.PixCopiaECola
	}
	vars := map[string]string{"codigo": fmt.Sprint(d.LancamentoNumero), "cliente": d.Pagador.Nome, "valor": br.Moeda(d.Valor), "vencimento": br.DataBR(d.Vencimento),
		"empresa": empresa, "link": bloco, "linha_digitavel": d.LinhaDigitavel, "pix": d.PixCopiaECola}
	if vars["cliente"] == "" {
		vars["cliente"] = d.EntidadeNome
	}

	if whats {
		if strings.TrimSpace(para) == "" {
			return falha(apperr.Invalid(map[string]string{"para": "O cliente não tem telefone cadastrado."}))
		}
		dest, err := mensageria.NormalizarContato(mensageria.CanalWhatsApp, para)
		if err != nil {
			return falha(apperr.Invalid(map[string]string{"para": "Telefone inválido."}))
		}
		out.Para = mensageria.MascararContato(dest)
		ent := mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoTexto,
			Destino: dest, Texto: preencherModelo(textoBoletoWhats, vars), Origem: "boleto", OrigemID: &boletoID,
			Nome: vars["cliente"], PessoaID: pessoa, Chave: fmt.Sprintf("boleto:%s:whatsapp:%d", boletoID, tentativa)}
		if nomeModelo := strings.TrimSpace(in.ModeloOficial); nomeModelo != "" {
			if s.arquivos == nil {
				return falha(apperr.Conflict("O armazenamento de arquivos não está disponível para enviar o PDF do boleto."))
			}
			varsLinha := map[string]string{"codigo": vars["codigo"], "cliente": vars["cliente"], "valor": vars["valor"], "vencimento": vars["vencimento"], "empresa": vars["empresa"], "linha_digitavel": vars["linha_digitavel"]}
			varsMod := make([]string, len(in.ModeloVariaveis))
			for i, v := range in.ModeloVariaveis {
				varsMod[i] = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(preencherModelo(v, varsLinha)))
			}
			mod, cat, txtMod, err := s.msg.PrepararModeloDocumento(ctx, nomeModelo, in.ModeloIdioma, varsMod)
			if err != nil {
				return falha(err)
			}
			pdf, err := s.pdfDoBoleto(ctx, d)
			if err != nil {
				return falha(apperr.InvalidMsg("Não foi possível montar o PDF do boleto: " + err.Error()))
			}
			nomeArq := "boleto-" + nomeArquivoBoleto(d) + ".pdf"
			ref := fmt.Sprintf("mensagens/%s/%s.pdf", authctx.Atual(ctx).TenantID, uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("boleto:%s:%d", boletoID, tentativa))))
			if err := s.arquivos.Put(ctx, ref, pdf); err != nil {
				return falha(err)
			}
			ent.Tipo, ent.Texto, ent.ArquivoRef, ent.ArquivoNome, ent.ArquivoTipo = mensageria.TipoDocumento, txtMod, ref, nomeArq, "application/pdf"
			ent.Modelo, ent.Categoria = mod, cat
		}
		m, err := s.msg.Enfileirar(ctx, ent)
		if err != nil {
			if errors.Is(err, mensageria.ErroCanalInativo) {
				return falha(apperr.Conflict("O canal de WhatsApp da empresa não está ativado."))
			}
			return falha(err)
		}
		// retida não é enviada: fecha como «falhou» com o motivo, sem gastar a cota nem registrar o boleto como enviado
		if m.Estado == mensageria.EstadoBloqueada {
			motivo := "Não enviado: " + m.Erro + "."
			if m.Erro == mensageria.MotivoForaJanelaOficial {
				motivo = "Não enviado: fora da janela de 24 h do WhatsApp oficial. Escolha um modelo aprovado com PDF."
			}
			return falha(apperr.Conflict(motivo))
		}
		switch {
		case ent.Modelo != nil:
			out.Mensagem = "Boleto em PDF na fila do WhatsApp oficial (enviado somente com o consentimento do cliente)."
		default:
			out.Mensagem = "Mensagem na fila do WhatsApp (enviada somente com o consentimento do cliente)."
		}
	} else {
		endereco, ok := texto.EnderecoEmail(para) // validação única de e-mail do produto (sem nome de exibição nem quebra de linha)
		if !ok {
			return falha(apperr.Invalid(map[string]string{"para": "O cliente não tem e-mail válido. Informe um e-mail para enviar."}))
		}
		para, out.Para = endereco, endereco
		pdf, err := s.pdfDoBoleto(ctx, d)
		if err != nil {
			return falha(apperr.InvalidMsg("Não foi possível montar o PDF do boleto: " + err.Error()))
		}
		msg.Para, msg.Assunto, msg.Corpo = para, preencherModelo(modelo.Assunto, vars), preencherModelo(modelo.Corpo, vars)
		if !strings.Contains(modelo.Corpo, "[link]") && !strings.Contains(modelo.Corpo, "[linha_digitavel]") {
			msg.Corpo += "\n\n" + bloco // modelo editado sem a variável: a linha digitável vai mesmo assim
		}
		msg.Anexos = append(msg.Anexos, mailer.Anexo{Nome: "boleto-" + nomeArquivoBoleto(d) + ".pdf", Tipo: "application/pdf", Dados: pdf})
		envio, err := mailer.Preparar(ctx, s.mail)
		if err != nil {
			return falha(apperr.Conflict(err.Error()))
		}
		if envio == nil || !envio.Ativo() {
			return falha(apperr.Conflict("O envio de e-mail não está configurado. Configure o SMTP da empresa em Configurações."))
		}
		erroEnvio := envio.Enviar(ctx, msg)
		s.historicoEnvio(ctx, lancID, para, msg.Assunto, erroEnvio)
		if erroEnvio != nil {
			if errors.Is(erroEnvio, mailer.ErrEnderecoSuprimido) {
				return falha(apperr.InvalidMsg("Este endereço não recebe e-mails (descadastrado ou com retorno de erro)."))
			}
			return falha(apperr.InvalidMsg("Não foi possível enviar o e-mail: " + erroEnvio.Error()))
		}
		out.Mensagem = "Boleto enviado para " + para + "."
	}
	out.Status = EnvioBoletoEnviado
	// o e-mail já saiu: se o registro falhar agora, só vai para o log. Nunca devolvemos erro, para ninguém tentar de novo e duplicar.
	s.fecharEnvio(ctx, envioID, "enviado", out.Para, "")
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		dados := map[string]any{"boleto_id": boletoID.String(), "canal": out.Canal, "para": out.Para, "reenvio": tentativa > 1}
		if err := audit.Log(ctx, tx, "lancamento", lancID, "boleto_enviado", dados); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "boleto", boletoID, "boleto_enviado", dados)
	}); err != nil {
		slog.ErrorContext(ctx, "enviar boleto: o envio saiu, mas o histórico não foi gravado", "boleto", boletoID, "err", err)
	}
	return out, nil
}

// historicoEnvio grava o e-mail do boleto na aba «Envios» do lançamento (FIN-06/07), a mesma do Pix, do recibo e da fatura.
// Transação própria e contexto que sobrevive à requisição: o e-mail já saiu (ou falhou) e o registro não o desfaz.
func (s *Service) historicoEnvio(ctx context.Context, lancID uuid.UUID, para, assunto string, erroEnvio error) {
	bg := context.WithoutCancel(ctx)
	if err := s.db.Tx(bg, func(tx pgx.Tx) error { return registrarEnvio(bg, tx, lancID, DocEnvioBoleto, para, assunto, erroEnvio) }); err != nil {
		slog.ErrorContext(bg, "enviar boleto: não gravou o envio na aba Envios", "lancamento", lancID, "erro", err)
	}
}

// fecharEnvio marca a linha reservada como enviada ou falha. Roda num contexto que sobrevive ao cancelamento da requisição.
func (s *Service) fecharEnvio(ctx context.Context, id uuid.UUID, status, para, erro string) {
	cx, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	if len(erro) > 300 {
		erro = texto.LimitarBytes(erro, 300)
	}
	if err := s.db.Tx(cx, func(tx pgx.Tx) error {
		_, err := tx.Exec(cx, `UPDATE boleto_envios SET status = $2, para = CASE WHEN $3 = '' THEN para ELSE $3 END, erro = $4 WHERE id = $1`, id, status, para, erro)
		return err
	}); err != nil {
		slog.ErrorContext(ctx, "enviar boleto: não consegui fechar o registro do envio", "envio", id, "status", status, "err", err)
	}
}

// pdfDoBoleto usa o PDF do próprio banco quando o boleto foi emitido pela API dele; se o banco não responde, o Nitrous desenha o seu.
func (s *Service) pdfDoBoleto(ctx context.Context, d BoletoDetalhe) ([]byte, error) {
	if d.Canal == "api" {
		if b, err := s.BoletoPDFAPI(ctx, d.ID); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return PDFBoleto(d)
}

func nomeArquivoBoleto(d BoletoDetalhe) string {
	n := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' {
			return r
		}
		return -1
	}, d.NossoNumero)
	if n == "" {
		n = fmt.Sprint(d.LancamentoNumero)
	}
	return n
}
