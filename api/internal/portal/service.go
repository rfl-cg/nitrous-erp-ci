// Package portal é o portal do cliente (CLI-01): um link seguro por cliente, enviado por e-mail ou WhatsApp, onde ele vê e baixa
// a 2ª via dos boletos em aberto, as notas dele (DANFE e XML), os pedidos e orçamentos recentes (com o aceite que já existe) e os
// vales-compra. Só leitura; nunca custo, margem nem dado de outro cliente.
//
// Segurança do link (mesmo cuidado dos demais links públicos): 128 bits aleatórios, só o hash SHA-256 fica no banco, expira
// (7, 30 ou 90 dias), pode ser revogado e registra o último acesso. LinkPortal errado, vencido ou revogado dá o MESMO 404 (nada vaza
// sobre a existência). O limite por IP e a máscara do endereço no log são os de /publico/* (app.go).
package portal

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/vendas"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	permVer    = "cadastros.clientes.ver|financeiro.receber.ver"
	permEditar = "cadastros.clientes.editar|financeiro.receber.editar"

	CanalEmail    = "email"
	CanalWhatsApp = "whatsapp"
	CanalManual   = "manual"

	validadePadrao = 30
)

var (
	validades = []int{7, 30, 90}
)

// DanfeFonte é o que o portal pede às notas fiscais: o PDF do DANFE da nota (mesmos estados do link público dela).
type DanfeFonte interface {
	DanfePDFDoPortal(ctx context.Context, id uuid.UUID) (notas.ArquivoDanfe, error)
}

type Service struct {
	db     *db.DB
	mail   pmail.Sender
	msg    *mensageria.Service // nil = WhatsApp desligado (chave NITROUS_MENSAGERIA_SITUACAO)
	danfe  DanfeFonte
	appURL string
	agora  func() time.Time // injetável nos testes
	links  *linkpublico.Motor
}

// ComLinks liga o motor dos links públicos dos pedidos (LINK-01).
func (s *Service) ComLinks(m *linkpublico.Motor) { s.links = m }

func New(d *db.DB, m pmail.Sender, appURL string) *Service {
	return &Service{db: d, mail: m, appURL: strings.TrimRight(appURL, "/"), agora: time.Now}
}

// ComMensageria liga o envio por WhatsApp (atrás da mesma chave geral das situações).
func (s *Service) ComMensageria(m *mensageria.Service) *Service { s.msg = m; return s }

// ComDanfe liga o download do DANFE em PDF.
func (s *Service) ComDanfe(d DanfeFonte) *Service { s.danfe = d; return s }

func hashToken(tok string) string { return token.HashHex(tok) }

func novoToken() string { return token.URL(16) } // 128 bits

func (s *Service) link(tok string) string { return s.appURL + "/portal/" + tok }

// ---------- Lado da empresa (com login) ----------

type LinkPortal struct {
	ID            uuid.UUID  `json:"id"`
	Canal         string     `json:"canal" enum:"email,whatsapp,manual"`
	Destino       string     `json:"destino" doc:"Mascarado"`
	Situacao      string     `json:"situacao" enum:"ativo,expirado,revogado"`
	CriadoEm      time.Time  `json:"criado_em"`
	ExpiraEm      time.Time  `json:"expira_em"`
	UltimoAcesso  *time.Time `json:"ultimo_acesso_em"`
	RevogadoEm    *time.Time `json:"revogado_em"`
	CriadoPorNome string     `json:"criado_por_nome"`
}

type EnviarPortalInput struct {
	Canal             string     `json:"canal" enum:"email,whatsapp,manual" doc:"manual apenas cria o link (para copiar); não envia nada"`
	ValidadeDias      int        `json:"validade_dias,omitempty" required:"false" enum:"0,7,30,90" doc:"Padrão: 30"`
	RevogarAnteriores *bool      `json:"revogar_anteriores,omitempty" required:"false" doc:"Padrão: sim. Os outros links ativos do cliente deixam de valer"`
	LancamentoID      *uuid.UUID `json:"lancamento_id,omitempty" required:"false" doc:"Conta em atraso que motivou o envio (cobrança); apenas registrada"`
}

type EnvioPortal struct {
	LinkPortal LinkPortal `json:"link"`
	URL        string     `json:"url,omitempty" doc:"Apenas no canal manual: o link para copiar. Nos demais, é enviado apenas ao cliente"`
}

func situacaoLink(rev *time.Time, expira, agora time.Time) string {
	switch {
	case rev != nil:
		return "revogado"
	case !expira.After(agora):
		return "expirado"
	}
	return "ativo"
}

const colunasLink = `id, canal, destino, created_at, expira_em, ultimo_acesso_em, revogado_em, criado_por_nome`

func (s *Service) lerLink(r pgx.Row) (LinkPortal, error) {
	var l LinkPortal
	if err := r.Scan(&l.ID, &l.Canal, &l.Destino, &l.CriadoEm, &l.ExpiraEm, &l.UltimoAcesso, &l.RevogadoEm, &l.CriadoPorNome); err != nil {
		return l, err
	}
	l.Situacao = situacaoLink(l.RevogadoEm, l.ExpiraEm, s.agora())
	return l, nil
}

// Listar mostra os links do cliente (do mais novo para o mais antigo). Nunca devolve o token: ele só existe no envio.
func (s *Service) Listar(ctx context.Context, pessoaID uuid.UUID) ([]LinkPortal, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	out := []LinkPortal{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, pessoaID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasLink+` FROM cliente_portal_links WHERE pessoa_id = $1 ORDER BY created_at DESC LIMIT 50`, pessoaID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			l, err := s.lerLink(rows)
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return rows.Err()
	})
	return out, err
}

type pessoaPortal struct {
	nome, email, fone string
	ativa             bool
}

// Enviar cria o link e o manda ao cliente. O e-mail respeita a lista de endereços suprimidos; o WhatsApp só sai com a chave
// geral ligada, o canal da empresa ativo e o consentimento do contato (sem ele a mensagem fica bloqueada e o link é revogado).
// Se o envio falha, o link novo é revogado: nenhum link vivo sem ter chegado ao cliente.
func (s *Service) Enviar(ctx context.Context, pessoaID uuid.UUID, in EnviarPortalInput) (EnvioPortal, error) {
	if err := perms.Require(ctx, permEditar); err != nil {
		return EnvioPortal{}, err
	}
	dias := in.ValidadeDias
	if dias == 0 {
		dias = validadePadrao
	}
	if !slices.Contains(validades, dias) {
		return EnvioPortal{}, apperr.Invalid(map[string]string{"validade_dias": "Escolha 7, 30 ou 90 dias."})
	}
	if !slices.Contains([]string{CanalEmail, CanalWhatsApp, CanalManual}, in.Canal) {
		return EnvioPortal{}, apperr.Invalid(map[string]string{"canal": "Escolha e-mail, WhatsApp ou link manual."})
	}
	revogarAntes := in.RevogarAnteriores == nil || *in.RevogarAnteriores

	var envio pmail.Sender
	if in.Canal == CanalEmail {
		var err error
		if envio, err = pmail.Preparar(ctx, s.mail); err != nil {
			return EnvioPortal{}, err
		}
		if envio == nil || !envio.Ativo() {
			return EnvioPortal{}, apperr.Conflict("Não há servidor de e-mail configurado para enviar.")
		}
	}
	if in.Canal == CanalWhatsApp {
		if s.msg == nil {
			return EnvioPortal{}, apperr.Conflict("O envio por WhatsApp está desativado neste servidor.")
		}
		ativo, err := s.msg.CanalAtivo(ctx, mensageria.CanalWhatsApp)
		if err != nil {
			return EnvioPortal{}, err
		}
		if !ativo {
			return EnvioPortal{}, apperr.Conflict("O canal de WhatsApp da empresa não está ativado.")
		}
	}

	tok := novoToken()
	url := s.link(tok)
	expira := s.agora().Add(time.Duration(dias) * 24 * time.Hour)
	var l LinkPortal
	var pe pessoaPortal
	var empresa, destino string
	id := uuid.Must(uuid.NewV7())
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT coalesce(nullif(razao_social, ''), nome), coalesce(email, ''), `+br.SQLCelularOuTelefone("celular", "telefone")+`, ativo
			FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, pessoaID).Scan(&pe.nome, &pe.email, &pe.fone, &pe.ativa)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Cliente")
		}
		if err != nil {
			return err
		}
		if !pe.ativa {
			return apperr.Conflict("O cliente está inativo.")
		}
		var recente bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cliente_portal_links WHERE pessoa_id = $1 AND created_at > now() - interval '1 minute')`, pessoaID).Scan(&recente); err != nil {
			return err
		}
		if recente {
			return apperr.TooManyRequests("Um link deste cliente acabou de ser criado. Aguarde um minuto para criar outro.", time.Minute)
		}
		if in.LancamentoID != nil { // a conta que motivou o envio: do mesmo cliente e de uma loja a que o usuário tem acesso
			var loja uuid.UUID
			var dono *uuid.UUID
			err := tx.QueryRow(ctx, `SELECT loja_id, pessoa_id FROM lancamentos WHERE id = $1`, *in.LancamentoID).Scan(&loja, &dono)
			if err == pgx.ErrNoRows || (err == nil && (dono == nil || *dono != pessoaID)) {
				return apperr.NotFound("Conta")
			}
			if err != nil {
				return err
			}
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
		}
		switch in.Canal {
		case CanalEmail:
			var ok bool
			if pe.email, ok = texto.EnderecoEmail(pe.email); !ok {
				return apperr.InvalidMsg("O cliente não tem e-mail válido cadastrado.")
			}
			destino = texto.MascararEmail(pe.email)
		case CanalWhatsApp:
			if strings.TrimSpace(pe.fone) == "" {
				return apperr.InvalidMsg("O cliente não tem celular cadastrado.")
			}
			destino = mensageria.MascararContato(pe.fone)
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&empresa); err != nil {
			return err
		}
		p := authctx.Atual(ctx)
		if _, err := tx.Exec(ctx, `INSERT INTO cliente_portal_links (id, tenant_id, pessoa_id, token_hash, expira_em, canal, destino, lancamento_id, criado_por_nome)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8)`, id, pessoaID, hashToken(tok), expira, in.Canal, destino, in.LancamentoID, p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cliente_portal", id, "criado", map[string]any{"pessoa_id": pessoaID, "canal": in.Canal, "validade_dias": dias}); err != nil {
			return err
		}
		l, err = s.lerLink(tx.QueryRow(ctx, `SELECT `+colunasLink+` FROM cliente_portal_links WHERE id = $1`, id))
		return err
	})
	if err != nil {
		return EnvioPortal{}, err
	}

	if err := s.entregar(ctx, in.Canal, envio, pe, empresa, url, expira, id); err != nil {
		_ = s.revogarUm(context.WithoutCancel(ctx), id, "envio falhou")
		return EnvioPortal{}, err
	}
	if revogarAntes {
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE cliente_portal_links SET revogado_em = now() WHERE pessoa_id = $1 AND id <> $2 AND revogado_em IS NULL`, pessoaID, id)
			return err
		}); err != nil {
			slog.WarnContext(ctx, "portal: não revogou os links anteriores", "cliente", pessoaID, "err", err)
		}
	}
	// LINK-01: enviar o portal é enviar os documentos que ele mostra. Só depois de o link ter saído; o link já foi, então uma falha
	// aqui não desfaz o envio (os documentos apenas mantêm o prazo que tinham).
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return s.estenderDocumentos(ctx, tx, id, pessoaID, expira) }); err != nil {
		slog.WarnContext(ctx, "portal: não estendeu os links dos documentos", "cliente", pessoaID, "err", err)
	}
	out := EnvioPortal{LinkPortal: l}
	if in.Canal == CanalManual {
		out.URL = url
	}
	return out, nil
}

func (s *Service) entregar(ctx context.Context, canal string, envio pmail.Sender, pe pessoaPortal, empresa, url string, expira time.Time, linkID uuid.UUID) error {
	texto := fmt.Sprintf("Olá, %s.\n\nA %s disponibilizou o seu portal, onde é possível consultar e baixar a 2ª via dos boletos em aberto, as notas fiscais (DANFE e XML), os pedidos e os vales-compra.\n\n%s\n\nO link é válido até %s e é pessoal: não o compartilhe.",
		pe.nome, empresa, url, br.DataBREm(expira))
	switch canal {
	case CanalEmail:
		err := envio.Enviar(ctx, pmail.Msg{Para: pe.email, Assunto: "Seu portal do cliente · " + empresa, Corpo: texto})
		if errors.Is(err, pmail.ErrEnderecoSuprimido) {
			return apperr.Conflict("Este endereço de e-mail solicitou não receber mensagens. Utilize outro canal.")
		}
		if err != nil {
			slog.WarnContext(ctx, "portal: o e-mail não saiu", "err", err) // sem endereço nem link no log
			return apperr.Conflict("Não foi possível enviar o e-mail agora. Tente novamente.")
		}
	case CanalWhatsApp:
		m, err := s.msg.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoTexto,
			Destino: pe.fone, Texto: texto, Origem: "portal_cliente", OrigemID: &linkID, Chave: "portal:" + linkID.String()})
		if err != nil {
			return err
		}
		if m.Estado == mensageria.EstadoBloqueada {
			return apperr.Conflict("O cliente não deu consentimento para receber WhatsApp. Registre o consentimento ou use e-mail.")
		}
	}
	return nil
}

func (s *Service) revogarUm(ctx context.Context, id uuid.UUID, motivo string) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE cliente_portal_links SET revogado_em = now() WHERE id = $1 AND revogado_em IS NULL`, id)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cliente_portal", id, "revogado", map[string]any{"motivo": motivo})
	})
}

// Revogar encerra um link do cliente (o link de outro cliente ou de outra empresa dá 404).
func (s *Service) Revogar(ctx context.Context, pessoaID, linkID uuid.UUID) (LinkPortal, error) {
	if err := perms.Require(ctx, permEditar); err != nil {
		return LinkPortal{}, err
	}
	var l LinkPortal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cliente_portal_links WHERE id = $1 AND pessoa_id = $2)`, linkID, pessoaID).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Link do portal")
		}
		if _, err := tx.Exec(ctx, `UPDATE cliente_portal_links SET revogado_em = now() WHERE id = $1 AND revogado_em IS NULL`, linkID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cliente_portal", linkID, "revogado", map[string]any{"pessoa_id": pessoaID}); err != nil {
			return err
		}
		var err error
		l, err = s.lerLink(tx.QueryRow(ctx, `SELECT `+colunasLink+` FROM cliente_portal_links WHERE id = $1`, linkID))
		return err
	})
	return l, err
}

// RevogarTodos encerra todos os links ativos do cliente e diz quantos eram.
func (s *Service) RevogarTodos(ctx context.Context, pessoaID uuid.UUID) (int, error) {
	if err := perms.Require(ctx, permEditar); err != nil {
		return 0, err
	}
	var n int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, pessoaID); err != nil {
			return err
		}
		r, err := tx.Exec(ctx, `UPDATE cliente_portal_links SET revogado_em = now() WHERE pessoa_id = $1 AND revogado_em IS NULL`, pessoaID)
		if err != nil {
			return err
		}
		n = int(r.RowsAffected())
		return audit.Log(ctx, tx, "cliente_portal", pessoaID, "revogados_todos", map[string]any{"quantos": n})
	})
	return n, err
}

// maxPedidosPortal é quantos documentos o portal mostra (e, ao ser enviado, mantém abertos).
const maxPedidosPortal = 20

// estenderDocumentos só vale para o link que mostra pedidos (o escopo gravado nele).
func (s *Service) estenderDocumentos(ctx context.Context, tx pgx.Tx, linkPortal, pessoaID uuid.UUID, ate time.Time) error {
	var mostraPedidos bool
	if err := tx.QueryRow(ctx, `SELECT 'pedidos' = ANY(escopo) FROM cliente_portal_links WHERE id = $1`, linkPortal).Scan(&mostraPedidos); err != nil || !mostraPedidos {
		return err
	}
	return vendas.EstenderLinksDoCliente(ctx, tx, s.links, pessoaID, maxPedidosPortal, ate)
}
