package estoque

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
)

// COM-01: envio do pedido de compra ao fornecedor. O PDF e o link público de confirmação seguem o padrão da cotação
// (cotacoes.go: token no link, página sem login, fornecedor identificado só pelo token); o e-mail sai pelo mesmo
// platform/mail e o WhatsApp pela fila de platform/mensageria (consentimento do contato e chave geral desligada por padrão).

// ComMensageria liga o envio do pedido por WhatsApp (mesma chave NITROUS_MENSAGERIA_SITUACAO da automação das situações, desligada
// por padrão). Sem isso o canal «whatsapp» responde que está desligado.
func (s *Service) ComMensageria(m *mensageria.Service) { s.mensagens = m }

const (
	validadeLinkPedido = 30 * 24 * time.Hour
	// pendenteVelho: um envio que ficou «pendente» (o processo caiu entre gravar e enviar) pode ser tentado de novo depois disso.
	pendenteVelho = 5 * time.Minute
)

func (s *Service) linkPedido(tok string) string { return s.appURL + "/pedido/" + tok }

type EnviarPedidoInput struct {
	Canais       []string `json:"canais,omitempty" required:"false" maxItems:"2" doc:"email e/ou whatsapp. Vazio: email. WhatsApp apenas com a chave geral ativada e o contato com consentimento"`
	Email        string   `json:"email,omitempty" required:"false" maxLength:"200" doc:"Vazio: o e-mail do cadastro do fornecedor"`
	Celular      string   `json:"celular,omitempty" required:"false" maxLength:"40" doc:"Vazio: o celular (ou telefone) do cadastro do fornecedor; só para o canal whatsapp"`
	ComLink      *bool    `json:"com_link,omitempty" required:"false" doc:"Incluir o link público para o fornecedor ver e confirmar o pedido (padrão: sim; o WhatsApp sempre inclui o link)"`
	PrazoEntrega string   `json:"prazo_entrega,omitempty" required:"false" doc:"Prazo de entrega pedido ao fornecedor, AAAA-MM-DD"`
	Mensagem     string   `json:"mensagem,omitempty" required:"false" maxLength:"1000" doc:"Mensagem ao fornecedor (incluída no e-mail e no PDF)"`
	Reenviar     bool     `json:"reenviar,omitempty" required:"false" doc:"Enviar novamente mesmo sem nada ter mudado (o link anterior deixa de valer). Sem isso, o mesmo pedido para o mesmo destino não é enviado duas vezes"`
}

type CompraEnvio struct {
	ID              uuid.UUID  `json:"id"`
	Canal           string     `json:"canal" enum:"email,whatsapp"`
	Destinatario    string     `json:"destinatario" sensivel:"contato"`
	Estado          string     `json:"estado" enum:"pendente,enviado,na_fila,falhou,bloqueado" doc:"enviado (e-mail entregue ao servidor), na_fila (WhatsApp na fila), falhou, bloqueado (canal desativado ou contato sem consentimento)"`
	Erro            string     `json:"erro"`
	ComLink         bool       `json:"com_link"`
	Link            string     `json:"link,omitempty" required:"false" doc:"Só na resposta do envio: o link não é armazenado, apenas o hash"`
	ExpiraEm        *time.Time `json:"expira_em"`
	Revogado        bool       `json:"revogado" doc:"Substituído por um envio mais novo: o link deixou de abrir"`
	PrazoEntrega    string     `json:"prazo_entrega"`
	EnviadoPor      string     `json:"enviado_por"`
	EnviadoEm       *time.Time `json:"enviado_em"`
	AbertoEm        *time.Time `json:"aberto_em" doc:"Primeira vez que o fornecedor abriu o link ou baixou o PDF"`
	Aberturas       int        `json:"aberturas"`
	ConfirmadoEm    *time.Time `json:"confirmado_em"`
	PrevisaoEntrega string     `json:"previsao_entrega" doc:"Previsão de entrega que o fornecedor informou ao confirmar"`
	ConfirmacaoObs  string     `json:"confirmacao_obs"`
	CriadoEm        time.Time  `json:"criado_em"`
	Duplicado       bool       `json:"duplicado,omitempty" required:"false" doc:"Já tinha sido enviado: nada foi enviado novamente"`
}

type ResultadoEnvioPedido struct {
	Envios   []CompraEnvio `json:"envios"`
	Enviados int           `json:"enviados" doc:"Quantidade enviada nesta chamada (e-mail entregue ao servidor ou WhatsApp na fila)"`
	Avisos   []string      `json:"avisos" doc:"Fornecedor sem e-mail ou celular, canal desativado, contato sem consentimento…"`
}

const colunasEnvio = `id, canal, destinatario, estado, erro, com_link, expira_em, revogado_em IS NOT NULL, prazo_entrega, enviado_por, enviado_em, aberto_em, aberturas, confirmado_em, previsao_entrega, confirmacao_obs, created_at`

func lerEnvio(r pgx.Row) (CompraEnvio, error) {
	var e CompraEnvio
	var prazo, prev *time.Time
	err := r.Scan(&e.ID, &e.Canal, &e.Destinatario, &e.Estado, &e.Erro, &e.ComLink, &e.ExpiraEm, &e.Revogado, &prazo, &e.EnviadoPor, &e.EnviadoEm, &e.AbertoEm, &e.Aberturas, &e.ConfirmadoEm, &prev, &e.ConfirmacaoObs, &e.CriadoEm)
	e.PrazoEntrega, e.PrevisaoEntrega = dstr(prazo), dstr(prev)
	return e, err
}

// chaveEnvio identifica o conteúdo enviado: a mesma versão da compra, canal, destino e opções dão a mesma chave.
func chaveEnvio(c Compra, canal, destino string, comLink bool, prazo, mensagem, nonce string) string {
	return token.HashHex(strings.Join([]string{c.ID.String(), canal, strings.ToLower(destino), c.AtualizadoEm.UTC().Format(time.RFC3339Nano), fmt.Sprint(comLink), prazo, mensagem, nonce}, "|"))
}

// exigirAlcadaEnvio (OE-19): a compra acima do limite da alçada só sai ao fornecedor aprovada. A aprovação não é gasta aqui (ela vale
// para lançar a compra); compra que já lançou estoque ou financeiro já passou pela alçada.
func exigirAlcadaEnvio(ctx context.Context, tx pgx.Tx, c Compra) error {
	if c.EstoqueLancado || lancaFinanceiro(c.Situacao.Lancamento) {
		return nil
	}
	total := num.DecOuZero(c.Total)
	err := aprovacao.Exigir(ctx, tx, aprovacao.Consulta{Tipo: aprovacao.Compra, Loja: c.LojaID, AlvoID: c.ID, Valor: total})
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == aprovacao.CodigoNecessaria {
		ae.Msg += " O pedido só é enviado ao fornecedor depois de aprovado."
	}
	return err
}

// dadosPedido reúne o que o PDF e a página pública mostram: só o que o fornecedor pode ver.
func dadosPedido(ctx context.Context, tx pgx.Tx, c Compra, prazo, mensagem string) (pedidoDados, error) {
	d := pedidoDados{Numero: c.Numero, Emissao: c.DataEmissao, Fornecedor: c.FornecedorNome, PrazoEntrega: prazo, Itens: c.Itens,
		TotalItens: c.TotalItens, Frete: c.Frete, FreteSoma: c.FreteSoma, Desconto: c.Desconto, Total: c.Total, FormaPagamento: c.FormaPagamento,
		Parcelas: c.Parcelas, Observacoes: c.Observacoes, Mensagem: mensagem, GeradoEm: time.Now()}
	if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&d.Empresa); err != nil {
		return d, err
	}
	var logr, numero, bairro, cidade, uf, cep string
	if err := tx.QueryRow(ctx, `SELECT l.nome, coalesce(l.cnpj,''), coalesce(f.logradouro,''), coalesce(f.numero,''), coalesce(f.bairro,''), coalesce(f.cidade,''), coalesce(f.uf,''), coalesce(f.cep,'')
		FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.id = $1`, c.LojaID).Scan(&d.LojaNome, &d.LojaDoc, &logr, &numero, &bairro, &cidade, &uf, &cep); err != nil {
		return d, err
	}
	if d.LojaDoc != "" {
		d.LojaDoc = "CNPJ " + br.FormatDoc(d.LojaDoc)
	}
	var partes []string
	for _, p := range []string{strings.TrimSpace(logr + " " + numero), bairro, strings.TrimSpace(cidade + "/" + uf), cep} {
		if strings.Trim(p, "/ ") != "" {
			partes = append(partes, p)
		}
	}
	d.LojaEndereco = strings.Join(partes, ", ")
	if err := tx.QueryRow(ctx, `SELECT coalesce(documento,'') FROM pessoas WHERE id = $1`, c.FornecedorID).Scan(&d.FornecedorDoc); err != nil {
		return d, err
	}
	return d, nil
}

// compraParaEnvio lê a compra do tipo da rota, com a conferência de loja do usuário.
func compraParaEnvio(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID, lock bool) (Compra, error) {
	c, err := obterCompra(ctx, tx, id, lock)
	if err != nil {
		return c, err
	}
	if tipo != "" && c.Tipo != tipo {
		return c, apperr.NotFound("Compra")
	}
	if err := ocultarQuantidadesSeCega(ctx, tx, &c); err != nil {
		return c, err
	}
	if c.QuantidadesOcultas {
		return c, apperr.Conflict("Esta compra está em conferência cega: o pedido ao fornecedor precisa das quantidades, que só a gerência de estoque vê.")
	}
	return c, nil
}

type ArquivoPedido struct {
	Nome  string
	Dados []byte
}

// PedidoCompraPDF gera o PDF do pedido para conferir antes de enviar (o mesmo que vai por e-mail).
func (s *Service) PedidoCompraPDF(ctx context.Context, tipo string, id uuid.UUID, prazo string) (ArquivoPedido, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return ArquivoPedido{}, err
	}
	if err := perms.ExigirImpressao(ctx, "estoque.compras"); err != nil {
		return ArquivoPedido{}, err
	}
	if err := acesso.ExigirCusto(ctx); err != nil {
		return ArquivoPedido{}, err
	}
	f := apperr.Fields{}
	p := data(f, "prazo_entrega", prazo, false)
	if err := f.Err(); err != nil {
		return ArquivoPedido{}, err
	}
	var out ArquivoPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := compraParaEnvio(ctx, tx, tipo, id, false)
		if err != nil {
			return err
		}
		d, err := dadosPedido(ctx, tx, c, dstr(p), "")
		if err != nil {
			return err
		}
		out.Dados, err = pedidoPDF(d)
		out.Nome = fmt.Sprintf("pedido-de-compra-%d.pdf", c.Numero)
		return err
	})
	return out, err
}

// EnviosDoPedido lista os envios da compra, do mais novo para o mais antigo.
func (s *Service) EnviosDoPedido(ctx context.Context, tipo string, id uuid.UUID) ([]CompraEnvio, error) {
	if err := perms.Require(ctx, "estoque.compras.ver"); err != nil {
		return nil, err
	}
	out := []CompraEnvio{}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		if _, err := compraParaEnvio(ctx, tx, tipo, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasEnvio+` FROM compra_envios WHERE compra_id = $1 ORDER BY created_at DESC, id`, id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (CompraEnvio, error) { return lerEnvio(r) })
		return err
	})
	return out, err
}

type saidaEnvio struct {
	envio    *CompraEnvio
	tokenURL string
	msg      mail.Msg
	entrada  *mensageria.Entrada
	desligue string // motivo de o e-mail não sair (servidor desligado)
}

// EnviarPedidoCompra manda o pedido ao fornecedor (PDF por e-mail e/ou link por WhatsApp) e registra cada envio.
func (s *Service) EnviarPedidoCompra(ctx context.Context, tipo string, id uuid.UUID, in EnviarPedidoInput) (ResultadoEnvioPedido, error) {
	if err := perms.Require(ctx, "estoque.compras.editar"); err != nil {
		return ResultadoEnvioPedido{}, err
	}
	if err := acesso.ExigirCusto(ctx); err != nil {
		return ResultadoEnvioPedido{}, err
	}
	out := ResultadoEnvioPedido{Envios: []CompraEnvio{}, Avisos: []string{}}
	if pr := authctx.Atual(ctx); s.limiteEnvio != nil {
		chave := pr.TenantID.String() + "/" + pr.UserID.String() + "/" + pr.APIKeyID.String()
		if retry, ok := s.limiteEnvio.Permitir(chave); !ok {
			return out, apperr.TooManyRequests("Muitos envios de pedido em pouco tempo. Tente novamente mais tarde.", retry)
		}
	}
	f := apperr.Fields{}
	canais := []string{}
	vistos := map[string]bool{}
	for _, c := range in.Canais {
		if c != "email" && c != "whatsapp" {
			f.Add("canais", "Escolha email ou whatsapp.")
			continue
		}
		if !vistos[c] {
			vistos[c] = true
			canais = append(canais, c)
		}
	}
	if len(canais) == 0 && len(in.Canais) == 0 {
		canais, vistos["email"] = []string{"email"}, true // sem canal informado, o padrão é o e-mail: o envio dele também é preparado
	}
	prazoPed := data(f, "prazo_entrega", in.PrazoEntrega, false)
	if e := strings.TrimSpace(in.Email); e != "" && !texto.EmailValido(e) {
		f.Add("email", "E-mail inválido.")
	}
	mensagem := strings.TrimSpace(in.Mensagem)
	if err := f.Err(); err != nil {
		return out, err
	}
	comLink := in.ComLink == nil || *in.ComLink
	if vistos["whatsapp"] {
		comLink = true // o texto do WhatsApp só leva o link; o PDF vai pelo link
		if s.mensagens == nil {
			return out, apperr.Conflict("O envio por WhatsApp está desativado nesta instalação. Envie por e-mail.")
		}
	}
	// a configuração de e-mail da empresa é resolvida antes da transação e o envio sai dela: SMTP lento não segura conexão do banco
	var envio mail.Sender
	if vistos["email"] {
		var err error
		if envio, err = mail.Preparar(ctx, s.mail); err != nil {
			return out, apperr.Conflict(err.Error())
		}
	}
	emailLigado := envio != nil && envio.Ativo()
	autor := authctx.Atual(ctx).Nome
	var fila []*saidaEnvio
	var empresaNome string
	var numero int64

	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := compraParaEnvio(ctx, tx, tipo, id, true)
		if err != nil {
			return err
		}
		numero = c.Numero
		if err := aprovacao.ConferirRetrato(ctx, tx, id); err != nil { // Q14
			return err
		}
		if err := exigirAlcadaEnvio(ctx, tx, c); err != nil {
			return err
		}
		var email, celular, telefone string
		if err := tx.QueryRow(ctx, `SELECT coalesce(email,''), coalesce(celular,''), coalesce(telefone,'') FROM pessoas WHERE id = $1`, c.FornecedorID).Scan(&email, &celular, &telefone); err != nil {
			return err
		}
		prazo := dstr(prazoPed)
		d, err := dadosPedido(ctx, tx, c, prazo, mensagem)
		if err != nil {
			return err
		}
		empresaNome = d.Empresa
		pdf, err := pedidoPDF(d)
		if err != nil {
			return err
		}
		var modelo ModeloEmail
		var logo string
		if vistos["email"] {
			if modelo, err = modeloEmail(ctx, tx, "compra"); err != nil {
				return err
			}
			if emailLigado {
				logo, _ = cadastros.LogoNaTransacao(ctx, tx, s.st, c.LojaID)
			}
		}
		for _, canal := range canais {
			destino := strings.TrimSpace(in.Email)
			if canal == "whatsapp" {
				destino = strings.TrimSpace(in.Celular)
				if destino == "" {
					destino = celular
				}
				if destino == "" {
					destino = telefone
				}
			} else if destino == "" {
				destino = email
			}
			if destino == "" {
				out.Avisos = append(out.Avisos, fmt.Sprintf("%s não tem %s cadastrado: informe um destino ou complete o cadastro do fornecedor.", c.FornecedorNome, map[string]string{"email": "e-mail", "whatsapp": "celular"}[canal]))
				continue
			}
			if canal == "whatsapp" {
				if destino, err = mensageria.NormalizarContato(mensageria.CanalWhatsApp, destino); err != nil {
					out.Avisos = append(out.Avisos, "Celular do fornecedor inválido: "+err.Error())
					continue
				}
			}
			nonce := ""
			if in.Reenviar {
				nonce = time.Now().UTC().Format(time.RFC3339Nano)
			}
			chave := chaveEnvio(c, canal, destino, comLink, prazo, mensagem, nonce)
			var ex CompraEnvio
			var atualizado time.Time
			err := tx.QueryRow(ctx, `SELECT `+colunasEnvio+`, updated_at FROM compra_envios WHERE compra_id = $1 AND chave = $2 FOR UPDATE`, id, chave).Scan(
				&ex.ID, &ex.Canal, &ex.Destinatario, &ex.Estado, &ex.Erro, &ex.ComLink, &ex.ExpiraEm, &ex.Revogado, new(*time.Time), &ex.EnviadoPor, &ex.EnviadoEm, &ex.AbertoEm, &ex.Aberturas, &ex.ConfirmadoEm, new(*time.Time), &ex.ConfirmacaoObs, &ex.CriadoEm, &atualizado)
			achou := err == nil
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
			if achou && (ex.Estado == "enviado" || ex.Estado == "na_fila" || (ex.Estado == "pendente" && time.Since(atualizado) < pendenteVelho)) {
				if r, err := lerEnvio(tx.QueryRow(ctx, `SELECT `+colunasEnvio+` FROM compra_envios WHERE id = $1`, ex.ID)); err == nil {
					r.Duplicado = true
					out.Envios = append(out.Envios, r)
				}
				continue
			}
			tok := ""
			var hash *string
			var expira *time.Time
			if comLink {
				tok = token.URL(24)
				h := token.HashHex(tok)
				e := time.Now().Add(validadeLinkPedido)
				hash, expira = &h, &e
			}
			// o envio novo substitui os anteriores ao mesmo destino e, se a compra mudou desde o envio deles, todos os da compra
			// (o link velho mostraria o pedido antigo); no histórico ficam como «substituído»
			if _, err := tx.Exec(ctx, `UPDATE compra_envios SET revogado_em = now() WHERE compra_id = $1 AND token_hash IS NOT NULL AND revogado_em IS NULL
				AND (compra_versao <> $4 OR (canal = $2 AND lower(destinatario) = lower($3)))`, id, canal, destino, c.AtualizadoEm); err != nil {
				return err
			}
			var novo CompraEnvio
			if achou {
				novo, err = lerEnvio(tx.QueryRow(ctx, `UPDATE compra_envios SET estado = 'pendente', erro = '', token_hash = $2, expira_em = $3, revogado_em = NULL, enviado_por = $4, compra_versao = $5 WHERE id = $1 RETURNING `+colunasEnvio,
					ex.ID, hash, expira, autor, c.AtualizadoEm))
			} else {
				novo, err = lerEnvio(tx.QueryRow(ctx, `INSERT INTO compra_envios (id, compra_id, canal, destinatario, chave, com_link, token_hash, expira_em, prazo_entrega, mensagem, enviado_por, compra_versao)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING `+colunasEnvio,
					uuid.Must(uuid.NewV7()), id, canal, destino, chave, comLink, hash, expira, prazoPed, mensagem, autor, c.AtualizadoEm))
			}
			if err != nil {
				return err
			}
			sd := &saidaEnvio{envio: &novo}
			if comLink {
				sd.tokenURL = s.linkPedido(tok)
				novo.Link = sd.tokenURL
			}
			vars := map[string]string{"codigo": fmt.Sprint(c.Numero), "fornecedor": c.FornecedorNome, "empresa": d.Empresa, "link": sd.tokenURL,
				"data": dataBR(c.DataEmissao), "valor_total": br.Moeda(c.Total), "prazo": "a combinar"}
			if prazo != "" {
				vars["prazo"] = dataBR(prazo)
			}
			switch canal {
			case "email":
				tmpl := modelo.Corpo
				if !comLink { // sem link: a linha do modelo que o cita sai (não fica «[link]» vazio)
					var mantidas []string
					for _, l := range strings.Split(tmpl, "\n") {
						if !strings.Contains(l, "[link]") {
							mantidas = append(mantidas, l)
						}
					}
					tmpl = strings.Join(mantidas, "\n")
				}
				corpo := preencher(tmpl, vars)
				if prazo != "" {
					corpo += "\n\nPrazo de entrega: " + dataBR(prazo)
				}
				if mensagem != "" {
					corpo += "\n\n" + mensagem
				}
				if comLink && !strings.Contains(modelo.Corpo, "[link]") {
					corpo += "\n\nConsulte e confirme o pedido pelo link (válido por 30 dias):\n" + sd.tokenURL
				}
				corpo += "\n\nO pedido em PDF segue em anexo."
				sd.msg = mail.ComLogomarca(mail.Msg{LojaID: c.LojaID, Para: destino, Assunto: preencher(modelo.Assunto, vars), Corpo: corpo,
					Anexos: []mail.Anexo{{Nome: fmt.Sprintf("pedido-de-compra-%d.pdf", c.Numero), Tipo: "application/pdf", Dados: pdf}}}, logo)
				if !emailLigado {
					sd.desligue = "O envio de e-mail está desativado nesta instalação: copie o link e envie por outro meio."
				}
			case "whatsapp":
				texto := fmt.Sprintf("Olá, %s. Segue o pedido de compra nº %d de %s, no valor de R$ %s.", c.FornecedorNome, c.Numero, d.Empresa, br.Moeda(c.Total))
				if prazo != "" {
					texto += " Prazo de entrega: " + dataBR(prazo) + "."
				}
				if mensagem != "" {
					texto += " " + mensagem
				}
				texto += "\nVeja o pedido e confirme: " + sd.tokenURL
				eid := novo.ID // a chave leva o token da tentativa: refazer um envio bloqueado (agora com consentimento) entra na fila de novo
				sd.entrada = &mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoTexto, Destino: destino,
					Texto: texto, Chave: "compra-envio:" + eid.String() + ":" + token.HashHex(tok)[:16], Origem: "compra_envio", OrigemID: &eid}
			}
			fila = append(fila, sd)
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// envio de fato, fora da transação
	for _, sd := range fila {
		e := sd.envio
		now := time.Now()
		switch {
		case sd.entrada != nil:
			m, err := s.mensagens.Enfileirar(ctx, *sd.entrada)
			switch {
			case errors.Is(err, mensageria.ErroCanalInativo):
				e.Estado, e.Erro = "bloqueado", "O canal de WhatsApp da empresa está desativado."
			case err != nil:
				e.Estado, e.Erro = "falhou", err.Error()
			case m.Estado == mensageria.EstadoBloqueada:
				e.Estado, e.Erro = "bloqueado", "Contato sem consentimento para receber mensagens."
			default:
				e.Estado = "na_fila"
			}
		case sd.desligue != "":
			e.Estado, e.Erro = "bloqueado", sd.desligue
		default:
			if err := envio.Enviar(ctx, sd.msg); err != nil {
				e.Estado, e.Erro = "falhou", truncar(err.Error(), 400)
			} else {
				e.Estado = "enviado"
			}
		}
		if e.Estado == "enviado" || e.Estado == "na_fila" {
			e.EnviadoEm = &now
			out.Enviados++
		} else {
			out.Avisos = append(out.Avisos, fmt.Sprintf("%s (%s): %s", map[string]string{"email": "E-mail", "whatsapp": "WhatsApp"}[e.Canal], e.Destinatario, e.Erro))
		}
	}
	if len(fila) > 0 {
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			for _, sd := range fila {
				e := sd.envio
				if _, err := tx.Exec(ctx, `UPDATE compra_envios SET estado = $2, erro = $3, enviado_em = $4 WHERE id = $1`, e.ID, e.Estado, e.Erro, e.EnviadoEm); err != nil {
					return err
				}
				if err := audit.Log(ctx, tx, "compra", id, "pedido_enviado", map[string]any{"canal": e.Canal, "destinatario": e.Destinatario, "estado": e.Estado, "numero": numero, "empresa": empresaNome}); err != nil {
					return err
				}
				out.Envios = append(out.Envios, *e)
			}
			return nil
		})
	}
	return out, err
}

func truncar(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ---------- Página pública do fornecedor ----------

type PedidoCompraItemPublico struct {
	Nome       string `json:"nome"`
	Detalhes   string `json:"detalhes"`
	Quantidade string `json:"quantidade"`
	Unidade    string `json:"unidade"`
	ValorUnit  string `json:"valor_unit"`
	Desconto   string `json:"desconto"`
	Subtotal   string `json:"subtotal"`
}

// PedidoCompraPublico é o pedido como o fornecedor vê pelo link: sem custo interno, margem, observação interna nem dado de outro fornecedor.
type PedidoCompraPublico struct {
	Empresa         string                    `json:"empresa"`
	Numero          int64                     `json:"numero"`
	Data            string                    `json:"data"`
	Fornecedor      string                    `json:"fornecedor"`
	LojaEntrega     string                    `json:"loja_entrega"`
	EnderecoEntrega string                    `json:"endereco_entrega"`
	PrazoEntrega    string                    `json:"prazo_entrega"`
	Itens           []PedidoCompraItemPublico `json:"itens"`
	TotalItens      string                    `json:"total_itens"`
	Frete           string                    `json:"frete"`
	FreteSoma       bool                      `json:"frete_soma"`
	Desconto        string                    `json:"desconto"`
	Total           string                    `json:"total"`
	FormaPagamento  string                    `json:"forma_pagamento"`
	Parcelas        []Parcela                 `json:"parcelas"`
	Observacoes     string                    `json:"observacoes"`
	Mensagem        string                    `json:"mensagem" doc:"Recado do comprador"`
	ExpiraEm        *time.Time                `json:"expira_em"`
	ConfirmadoEm    *time.Time                `json:"confirmado_em"`
	PrevisaoEntrega string                    `json:"previsao_entrega"`
	ConfirmacaoObs  string                    `json:"confirmacao_obs"`
	Fechado         bool                      `json:"fechado" doc:"A mercadoria já foi recebida ou registrada no estoque: o pedido pode ser apenas consultado, não confirmado"`
}

type ConfirmarPedidoInput struct {
	PrevisaoEntrega string `json:"previsao_entrega,omitempty" required:"false" doc:"Quando o fornecedor consegue entregar, AAAA-MM-DD"`
	Observacoes     string `json:"observacoes,omitempty" required:"false" maxLength:"1000"`
}

// comTokenPedido acha a empresa e o envio pelo hash do token. Token errado, vencido, revogado ou de compra excluída: o mesmo 404.
func (s *Service) comTokenPedido(ctx context.Context, tok string) (context.Context, uuid.UUID, error) {
	if len(tok) < 20 || len(tok) > 64 {
		return ctx, uuid.Nil, apperr.NotFound("Pedido")
	}
	var tenant, eid uuid.UUID
	var nome string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id, nome FROM app_link_pedido_compra($1)`, token.HashHex(tok)).Scan(&tenant, &eid, &nome)
	})
	// SysTx já troca pgx.ErrNoRows por «Registro não encontrado» (db.translate): link sem linha, vencido ou revogado responde
	// o mesmo 404 «Pedido não encontrado» do token malformado (sem enumeração).
	if e, ok := apperr.As(err); errors.Is(err, pgx.ErrNoRows) || (ok && e.Kind == apperr.KindNotFound) {
		return ctx, uuid.Nil, apperr.NotFound("Pedido")
	}
	if err != nil {
		// banco fora não é «link inexistente» (ROB-04, como a cotação): o fornecedor tenta de novo em vez de achar que o link morreu
		return ctx, uuid.Nil, httpapi.IndisponivelSeInfra(ctx, "estoque.pedido_compra_por_link", err, httpapi.RetryIndisponivel)
	}
	return authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: nome, Tipo: "fornecedor", Canal: "link"}), eid, nil
}

// abrirPedido marca a abertura (a primeira guarda a data) e devolve a compra e o envio.
func abrirPedido(ctx context.Context, tx pgx.Tx, eid uuid.UUID, registrar bool) (Compra, CompraEnvio, string, error) {
	var cid uuid.UUID
	var prazo *time.Time
	var mensagem string
	var primeira bool
	if registrar {
		// só a primeira abertura grava: abrir de novo não mexe na linha (nem conta, nem faz escrita)
		err := tx.QueryRow(ctx, `UPDATE compra_envios SET aberto_em = now(), aberturas = 1 WHERE id = $1 AND aberto_em IS NULL RETURNING compra_id, prazo_entrega, mensagem`, eid).Scan(&cid, &prazo, &mensagem)
		primeira = err == nil
		if err != nil && err != pgx.ErrNoRows {
			return Compra{}, CompraEnvio{}, "", err
		}
		registrar = primeira
	}
	if !registrar {
		if err := tx.QueryRow(ctx, `SELECT compra_id, prazo_entrega, mensagem FROM compra_envios WHERE id = $1`, eid).Scan(&cid, &prazo, &mensagem); err != nil {
			return Compra{}, CompraEnvio{}, "", apperr.NotFound("Pedido")
		}
	}
	c, err := lerCompra(ctx, tx, cid, false, false)
	if err != nil {
		return c, CompraEnvio{}, "", err
	}
	if primeira {
		if err := audit.Log(ctx, tx, "compra", cid, "pedido_aberto", map[string]any{"fornecedor": c.FornecedorNome}); err != nil {
			return c, CompraEnvio{}, "", err
		}
	}
	e, err := lerEnvio(tx.QueryRow(ctx, `SELECT `+colunasEnvio+` FROM compra_envios WHERE id = $1`, eid))
	return c, e, mensagem, err
}

// pedidoFechado: a mercadoria já chegou ou o estoque já recebeu; a página do fornecedor vira só leitura.
func pedidoFechado(c Compra) bool { return c.EstoqueLancado || c.Recebimento == "recebida" }

func publicoDoPedido(ctx context.Context, tx pgx.Tx, c Compra, e CompraEnvio, mensagem string) (PedidoCompraPublico, error) {
	d, err := dadosPedido(ctx, tx, c, e.PrazoEntrega, mensagem)
	if err != nil {
		return PedidoCompraPublico{}, err
	}
	out := PedidoCompraPublico{Empresa: d.Empresa, Numero: c.Numero, Data: c.DataEmissao, Fornecedor: c.FornecedorNome, LojaEntrega: d.LojaNome, EnderecoEntrega: d.LojaEndereco,
		PrazoEntrega: e.PrazoEntrega, Itens: []PedidoCompraItemPublico{}, TotalItens: c.TotalItens, Frete: c.Frete, FreteSoma: c.FreteSoma, Desconto: c.Desconto, Total: c.Total,
		FormaPagamento: c.FormaPagamento, Parcelas: c.Parcelas, Observacoes: c.Observacoes, Mensagem: mensagem, ExpiraEm: e.ExpiraEm, ConfirmadoEm: e.ConfirmadoEm,
		PrevisaoEntrega: e.PrevisaoEntrega, ConfirmacaoObs: e.ConfirmacaoObs, Fechado: pedidoFechado(c)}
	for _, it := range c.Itens {
		out.Itens = append(out.Itens, PedidoCompraItemPublico{Nome: it.Nome, Detalhes: it.Detalhes, Quantidade: it.Quantidade, Unidade: it.Unidade, ValorUnit: it.CustoUnit, Desconto: it.Desconto, Subtotal: it.Subtotal})
	}
	return out, nil
}

// PedidoPorToken é a página do fornecedor (sem login). Abrir conta como leitura do pedido.
func (s *Service) PedidoPorToken(ctx context.Context, tok string) (PedidoCompraPublico, error) {
	ctx, eid, err := s.comTokenPedido(ctx, tok)
	if err != nil {
		return PedidoCompraPublico{}, err
	}
	var out PedidoCompraPublico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, e, msg, err := abrirPedido(ctx, tx, eid, true)
		if err != nil {
			return err
		}
		out, err = publicoDoPedido(ctx, tx, c, e, msg)
		return err
	})
	return out, err
}

// PedidoPDFPorToken é o PDF do mesmo pedido, para o fornecedor baixar. Também conta como leitura.
func (s *Service) PedidoPDFPorToken(ctx context.Context, tok string) (ArquivoPedido, error) {
	ctx, eid, err := s.comTokenPedido(ctx, tok)
	if err != nil {
		return ArquivoPedido{}, err
	}
	var out ArquivoPedido
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, e, msg, err := abrirPedido(ctx, tx, eid, true)
		if err != nil {
			return err
		}
		d, err := dadosPedido(ctx, tx, c, e.PrazoEntrega, msg)
		if err != nil {
			return err
		}
		out.Dados, err = pedidoPDF(d)
		out.Nome = fmt.Sprintf("pedido-de-compra-%d.pdf", c.Numero)
		return err
	})
	return out, err
}

// ConfirmarPedido registra que o fornecedor recebeu e aceita o pedido (com a previsão de entrega, se ele informar). Repetir atualiza
// a previsão e a observação e mantém a data da primeira confirmação.
func (s *Service) ConfirmarPedido(ctx context.Context, tok string, in ConfirmarPedidoInput) (PedidoCompraPublico, error) {
	ctx, eid, err := s.comTokenPedido(ctx, tok)
	if err != nil {
		return PedidoCompraPublico{}, err
	}
	f := apperr.Fields{}
	prev := data(f, "previsao_entrega", in.PrevisaoEntrega, false)
	if err := f.Err(); err != nil {
		return PedidoCompraPublico{}, err
	}
	var out PedidoCompraPublico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var cid uuid.UUID
		var primeira bool
		err := tx.QueryRow(ctx, `UPDATE compra_envios SET confirmado_em = coalesce(confirmado_em, now()), previsao_entrega = $2, confirmacao_obs = $3,
				aberto_em = coalesce(aberto_em, now()), aberturas = CASE WHEN aberto_em IS NULL THEN 1 ELSE aberturas END
			WHERE id = $1 RETURNING compra_id, confirmado_em = now()`, eid, prev, strings.TrimSpace(in.Observacoes)).Scan(&cid, &primeira)
		if err != nil {
			return apperr.NotFound("Pedido")
		}
		c, e, msg, err := abrirPedido(ctx, tx, eid, false)
		if err != nil {
			return err
		}
		if pedidoFechado(c) { // o erro desfaz o UPDATE acima
			return apperr.Conflict("Este pedido já foi recebido: não pode mais ser confirmado.")
		}
		if primeira {
			if err := audit.Log(ctx, tx, "compra", cid, "pedido_confirmado", map[string]any{"fornecedor": c.FornecedorNome, "previsao_entrega": e.PrevisaoEntrega}); err != nil {
				return err
			}
		}
		out, err = publicoDoPedido(ctx, tx, c, e, msg)
		return err
	})
	return out, err
}
