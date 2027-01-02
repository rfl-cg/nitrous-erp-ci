package contabilidade

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Vinculo é a tela «Configurar contabilidade» da empresa: o convite, o estado e o que o contador pode fazer.
type ContabVinculo struct {
	ID            uuid.UUID   `json:"id"`
	Status        string      `json:"status" enum:"convidado,conectado,revogado,expirado"`
	Nome          string      `json:"nome"`
	Email         string      `json:"email" sensivel:"contato"`
	Telefone      string      `json:"telefone" sensivel:"contato"`
	Mensagem      string      `json:"mensagem"`
	Escopos       []string    `json:"escopos"`
	Lojas         []uuid.UUID `json:"lojas" doc:"Vazio: todas as lojas"`
	ConvidadoPor  string      `json:"convidado_por"`
	ConvidadoEm   time.Time   `json:"convidado_em"`
	ConviteExpira *time.Time  `json:"convite_expira"`
	AceitoEm      *time.Time  `json:"aceito_em"`
	RevogadoEm    *time.Time  `json:"revogado_em"`
	AutXMLCNPJ    string      `json:"autxml_cnpj" doc:"CNPJ do escritório incluído em «XML autorizados» quando o contador aceitou"`
	Escritorio    string      `json:"escritorio"`
}

type ContabVinculoOut struct {
	ContabVinculo *ContabVinculo `json:"vinculo" doc:"Nulo quando a empresa ainda não convidou ninguém"`
	Escopos       []ContabEscopo `json:"escopos_disponiveis"`
}

type ContabConviteInput struct {
	Nome     string      `json:"nome" minLength:"2" maxLength:"120"`
	Email    string      `json:"email" format:"email"`
	Telefone string      `json:"telefone,omitempty" required:"false" maxLength:"30"`
	Mensagem string      `json:"mensagem,omitempty" required:"false" maxLength:"1000"`
	Escopos  []string    `json:"escopos,omitempty" maxItems:"50" required:"false" doc:"Vazio: os de leitura e «Gerar arquivos»"`
	Lojas    []uuid.UUID `json:"lojas,omitempty" maxItems:"200" required:"false" doc:"Vazio: todas as lojas"`
}

const colunasVinculo = `v.id, v.status, v.nome, v.email_convidado, v.telefone, v.mensagem, v.escopos, v.lojas, v.convidado_por, v.created_at,
	v.convite_expira, v.aceito_em, v.revogado_em, v.autxml_cnpj, v.escritorio`

func lerVinculo(row pgx.Row) (ContabVinculo, error) {
	var v ContabVinculo
	err := row.Scan(&v.ID, &v.Status, &v.Nome, &v.Email, &v.Telefone, &v.Mensagem, &v.Escopos, &v.Lojas, &v.ConvidadoPor, &v.ConvidadoEm, &v.ConviteExpira, &v.AceitoEm, &v.RevogadoEm, &v.AutXMLCNPJ, &v.Escritorio)
	if v.Escopos == nil {
		v.Escopos = []string{}
	}
	if v.Lojas == nil {
		v.Lojas = []uuid.UUID{}
	}
	return v, err
}

func (s *Service) exigirEmpresa(ctx context.Context) (authctx.Principal, error) {
	if err := perms.RequireHumano(ctx, PermEmpresa, "Somente um usuário conectado pode gerenciar o contador."); err != nil {
		return authctx.Principal{}, err
	}
	p := authctx.Atual(ctx)
	return p, nil
}

// ObterVinculo devolve o vínculo mais recente da empresa (convite pendente, conectado ou o último revogado).
func (s *Service) ObterVinculo(ctx context.Context) (ContabVinculoOut, error) {
	if err := perms.Require(ctx, PermEmpresa); err != nil {
		return ContabVinculoOut{}, err
	}
	out := ContabVinculoOut{Escopos: Escopos}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// convites vencidos viram «expirado» (e liberam a vaga do índice único)
		if _, err := tx.Exec(ctx, `UPDATE contab_vinculos SET status = 'expirado', convite_hash = NULL, updated_at = now() WHERE status = 'convidado' AND convite_expira <= now()`); err != nil {
			return err
		}
		v, err := lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM contab_vinculos  v
			ORDER BY (v.status IN ('convidado','conectado')) DESC, v.created_at DESC LIMIT 1`))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		out.ContabVinculo = &v
		return err
	})
	return out, err
}

func normalizarEscopos(in []string) ([]string, error) {
	if len(in) == 0 {
		for _, e := range Escopos {
			if e.Padrao {
				in = append(in, e.Chave)
			}
		}
	}
	var out []string
	for _, e := range in {
		if !escopoValido(e) {
			return nil, apperr.Invalid(map[string]string{"escopos": "Escopo desconhecido: " + e})
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Service) conviteEmail(v ContabVinculo, empresa, token, quem string) pmail.Msg {
	link := s.appURL + "/contador/aceitar?token=" + token
	corpo := fmt.Sprintf(`Olá, %s.

%s convidou você para acessar os dados fiscais e financeiros de %s no Nitrous ERP, como contador.

%s
Para aceitar, abra o link abaixo, crie sua senha e ative a verificação em duas etapas (obrigatória):
%s

O convite vale %d dias e é válido apenas para este e-mail. Se você não esperava este convite, ignore esta mensagem.
`, v.Nome, quem, empresa, mensagemOu(v.Mensagem), link, conviteValeDias)
	return pmail.Msg{Para: v.Email, Assunto: "Convite de " + empresa + " para acessar a contabilidade no Nitrous", Corpo: corpo}
}

func mensagemOu(m string) string {
	if strings.TrimSpace(m) == "" {
		return ""
	}
	return "Mensagem: " + strings.TrimSpace(m) + "\n"
}

// Convidar cria o vínculo e manda o e-mail com o link de aceite (token aleatório, só o hash fica no banco, uso único, 7 dias).
// Já existindo um contador conectado ou convite aberto, é preciso revogá-lo antes (uma empresa tem um contador ativo por vez).
func (s *Service) Convidar(ctx context.Context, in ContabConviteInput) (ContabVinculo, error) {
	p, err := s.exigirEmpresa(ctx)
	if err != nil {
		return ContabVinculo{}, err
	}
	f := apperr.Fields{}
	ok := texto.CabeLista(f, "escopos", len(in.Escopos), texto.MaxEscopos, "A lista de escopos")
	if ok = texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") && ok; !ok {
		return ContabVinculo{}, f.Err()
	}
	email := texto.NormalizarEmail(in.Email)
	if !texto.EmailValido(email) {
		f.Add("email", "E-mail inválido.")
	}
	escopos, err := normalizarEscopos(in.Escopos)
	if err != nil {
		return ContabVinculo{}, err
	}
	if err := f.Err(); err != nil {
		return ContabVinculo{}, err
	}
	if espera, ok := s.convitesHora.Permitir(p.TenantID.String()); !ok {
		return ContabVinculo{}, apperr.TooManyRequests("Muitos convites em sequência. Tente novamente mais tarde.", espera)
	}
	token := sorteio(24)
	id := uuid.Must(uuid.NewV7())
	var v ContabVinculo
	var empresa string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE contab_vinculos SET status = 'expirado', convite_hash = NULL, updated_at = now() WHERE status = 'convidado' AND convite_expira <= now()`); err != nil {
			return err
		}
		var ativo bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contab_vinculos WHERE status IN ('convidado','conectado'))`).Scan(&ativo); err != nil {
			return err
		}
		if ativo {
			return apperr.Conflict("Já há um contador conectado ou um convite aberto. Revogue o acesso antes de convidar outro.")
		}
		if len(in.Lojas) > 0 {
			// DUP-67b: contra a lista inteira, como antes: loja repetida no convite reprova
			n, err := db.ContarIds(ctx, tx, db.Lojas, in.Lojas)
			if err != nil {
				return err
			}
			if n != len(in.Lojas) {
				return apperr.Invalid(map[string]string{"lojas": "Loja não encontrada."})
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO contab_vinculos (id, tenant_id, email_convidado, nome, telefone, mensagem, status, escopos, lojas, convite_hash, convite_expira, convidado_por)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, 'convidado', $6, $7, $8, now() + make_interval(days => $9), $10)`,
			id, email, strings.TrimSpace(in.Nome), strings.TrimSpace(in.Telefone), strings.TrimSpace(in.Mensagem), escopos, nuloLojas(in.Lojas), hashDe(token), conviteValeDias, p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contab_vinculo", id, "convite_enviado", map[string]any{"email": email, "escopos": escopos}); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa); err != nil {
			return err
		}
		v, err = lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM contab_vinculos  v WHERE v.id = $1`, id))
		return err
	})
	if err != nil {
		return ContabVinculo{}, err
	}
	if err := s.mail.Enviar(ctx, s.conviteEmail(v, empresa, token, p.Nome)); err != nil {
		slog.ErrorContext(ctx, "contabilidade: e-mail do convite", "err", err)
		return v, apperr.Conflict("O convite foi criado, mas o e-mail não foi enviado. Reenvie o convite em instantes.")
	}
	return v, nil
}

func nuloLojas(l []uuid.UUID) []uuid.UUID {
	if l == nil {
		return []uuid.UUID{}
	}
	return l
}

// ReenviarConvite gera um token novo (o anterior deixa de valer) e manda o e-mail de novo.
func (s *Service) ReenviarConvite(ctx context.Context) (ContabVinculo, error) {
	p, err := s.exigirEmpresa(ctx)
	if err != nil {
		return ContabVinculo{}, err
	}
	if espera, ok := s.convitesHora.Permitir(p.TenantID.String()); !ok {
		return ContabVinculo{}, apperr.TooManyRequests("Muitos convites em sequência. Tente novamente mais tarde.", espera)
	}
	token := sorteio(24)
	var v ContabVinculo
	var empresa string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE contab_vinculos SET convite_hash = $1, convite_expira = now() + make_interval(days => $2), updated_at = now()
			WHERE status = 'convidado' RETURNING id`, hashDe(token), conviteValeDias).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("Não há convite aberto para reenviar.")
		}
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contab_vinculo", id, "convite_reenviado", nil); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa); err != nil {
			return err
		}
		v, err = lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM contab_vinculos  v WHERE v.id = $1`, id))
		return err
	})
	if err != nil {
		return ContabVinculo{}, err
	}
	if err := s.mail.Enviar(ctx, s.conviteEmail(v, empresa, token, p.Nome)); err != nil {
		slog.ErrorContext(ctx, "contabilidade: e-mail do convite", "err", err)
		return v, apperr.Conflict("O e-mail não foi enviado. Tente novamente em instantes.")
	}
	return v, nil
}

type ContabEscoposInput struct {
	Escopos []string `json:"escopos" maxItems:"50"`
}

// AtualizarEscopos liga e desliga o que o contador pode fazer; vale na próxima requisição dele (o vínculo é lido a cada uma).
func (s *Service) AtualizarEscopos(ctx context.Context, in ContabEscoposInput) (ContabVinculo, error) {
	if _, err := s.exigirEmpresa(ctx); err != nil {
		return ContabVinculo{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "escopos", len(in.Escopos), texto.MaxEscopos, "A lista de escopos") {
		return ContabVinculo{}, f.Err()
	}
	escopos, err := normalizarEscopos(in.Escopos)
	if err != nil {
		return ContabVinculo{}, err
	}
	if len(in.Escopos) == 0 {
		escopos = []string{}
	}
	var v ContabVinculo
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var antes []string
		err := tx.QueryRow(ctx, `SELECT id, escopos FROM contab_vinculos WHERE status IN ('convidado','conectado') FOR UPDATE`).Scan(&id, &antes)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Vínculo")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE contab_vinculos SET escopos = $2, updated_at = now() WHERE id = $1`, id, escopos); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contab_vinculo", id, "escopos_alterados", map[string]any{"de": antes, "para": escopos}); err != nil {
			return err
		}
		v, err = lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM contab_vinculos  v WHERE v.id = $1`, id))
		return err
	})
	return v, err
}

// Revogar corta o acesso na hora (o contador recebe 403 na próxima requisição) e tira da «XML autorizados» o CNPJ que o aceite pôs.
func (s *Service) Revogar(ctx context.Context) (ContabVinculo, error) {
	p, err := s.exigirEmpresa(ctx)
	if err != nil {
		return ContabVinculo{}, err
	}
	var v ContabVinculo
	var email, nome string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		var cnpj string
		var lojas []uuid.UUID
		var status string
		err := tx.QueryRow(ctx, `SELECT id, status, autxml_cnpj, autxml_lojas, email_convidado, nome FROM contab_vinculos WHERE status IN ('convidado','conectado') FOR UPDATE`).Scan(&id, &status, &cnpj, &lojas, &email, &nome)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("Não há contador conectado nem convite aberto.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE contab_vinculos SET status = 'revogado', convite_hash = NULL, convite_expira = NULL, revogado_em = now(), revogado_por = $2, autxml_lojas = '{}', updated_at = now() WHERE id = $1`, id, p.Nome); err != nil {
			return err
		}
		if cnpj != "" && len(lojas) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET xml_autorizados = array_remove(xml_autorizados, $1::text), updated_at = now() WHERE loja_id = ANY($2)`, cnpj, lojas); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "contab_vinculo", id, "autxml_removido", map[string]any{"cnpj": cnpj, "lojas": len(lojas)}); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "contab_vinculo", id, "acesso_revogado", map[string]any{"estado_anterior": status}); err != nil {
			return err
		}
		v, err = lerVinculo(tx.QueryRow(ctx, `SELECT `+colunasVinculo+` FROM contab_vinculos  v WHERE v.id = $1`, id))
		return err
	})
	if err != nil {
		return ContabVinculo{}, err
	}
	_ = s.mail.Enviar(ctx, pmail.Msg{Para: email, Assunto: "Seu acesso ao Nitrous foi encerrado", Corpo: "Olá, " + nome + ".\n\nA empresa encerrou o seu acesso contábil no Nitrous ERP. Os arquivos já baixados por você não são afetados.\n"})
	return v, nil
}

type ContabAtividade struct {
	ID       uuid.UUID `json:"id"`
	Acao     string    `json:"acao"`
	Quem     string    `json:"quem"`
	Canal    string    `json:"canal"`
	Detalhe  string    `json:"detalhe"`
	CriadoEm time.Time `json:"criado_em"`
}

var rotulosAcao = map[string]string{
	"pacote_gerado": "Gerou o pacote de XML", "pacote_baixado": "Baixou o pacote de XML", "exportacao_gerada": "Gerou a exportação contábil",
	"sped_gerado": "Gerou o SPED EFD ICMS/IPI", "arquivo_baixado": "Baixou um arquivo", "periodo_fechado": "Fechou o período", "periodo_reaberto": "Reabriu o período",
	"sessao_aberta": "Abriu a empresa no portal", "contador_conectado": "Aceitou o convite", "carteira_vista": "Viu a carteira",
}

// Atividade lista o que o contador fez na empresa (a auditoria da empresa filtrada por ator contador): a empresa vê tudo.
func (s *Service) ContabAtividade(ctx context.Context) ([]ContabAtividade, error) {
	if err := perms.Require(ctx, PermEmpresa); err != nil {
		return nil, err
	}
	out := []ContabAtividade{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, acao, ator_nome, canal, coalesce(dados::text, ''), created_at FROM audit_log
			WHERE ator_tipo = 'contador' OR entidade IN ('contab_vinculo', 'contab_periodo') ORDER BY created_at DESC LIMIT 50`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ContabAtividade, error) {
			var a ContabAtividade
			err := r.Scan(&a.ID, &a.Acao, &a.Quem, &a.Canal, &a.Detalhe, &a.CriadoEm)
			if rot, ok := rotulosAcao[a.Acao]; ok {
				a.Acao = rot
			}
			return a, err
		})
		return err
	})
	return out, err
}
