// Package satisfacao é a pesquisa de satisfação pós-venda (NPS-01): dias depois de a venda ser entregue ou paga, o cliente que
// aceita e-mails recebe um link público com uma pergunta (0 a 10) e um comentário opcional. O resultado (nota média e NPS por
// período, loja e vendedor) vai para o relatório «Satisfação (NPS)» e para o Painel; nota de 0 a 6 gera aviso no sino do gestor.
// Desligado por padrão. A varredura diária é a de platform/eventos (tempo_satisfacao.go); o envio, o consumidor «satisfacao».
package satisfacao

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
)

const (
	// PermConfig liga, desliga e ajusta a pesquisa.
	PermConfig = "config.satisfacao"
	// NotaBaixaMax: de 0 a 6 é detrator (e gera aviso no sino).
	NotaBaixaMax = 6

	diasAposPadrao  = 3
	validadePadrao  = 30
	maxLojasFiltro  = 200
	maxComentario   = 1000
	respostasPorMin = 12
)

// Supressao diz quais endereços não aceitam e-mail de marketing (plataforma: descadastro, bloqueio do provedor). É o mesmo
// controle das promoções (mail.Supressoes).
type Supressao interface {
	SupressoesMarketing(ctx context.Context, emails []string) (map[string]bool, error)
}

// Descadastro monta o token do link «não quero mais receber» das promoções (marketing.Service).
type Descadastro interface {
	LinkDescadastro(empresa, cliente uuid.UUID, email string) string
}

type Service struct {
	db          *db.DB
	mail        mail.Sender
	supressao   Supressao
	descadastro Descadastro
	appURL      string
	segredo     string                             // deriva o token de cada pesquisa (vazio: aleatório)
	limite      *limite.Limitador                  // respostas por IP (o limite geral de /publico/ vale também)
	agora       func() time.Time                   // injetável nos testes
	publicar    func(context.Context) (int, error) // só dev/test: publica as pesquisas devidas de hoje (eventos.Despachante)
}

func New(d *db.DB, m mail.Sender, sup Supressao, desc Descadastro, appURL, segredo string) *Service {
	return &Service{segredo: segredo, db: d, mail: m, supressao: sup, descadastro: desc, appURL: strings.TrimRight(appURL, "/"),
		limite: limite.NovoLimitador(respostasPorMin, time.Minute), agora: time.Now}
}

// ComPublicador liga a rota de teste (RegisterTeste) à publicação das pesquisas devidas.
func (s *Service) ComPublicador(f func(context.Context) (int, error)) { s.publicar = f }

// ConfigSatisfacao é a configuração da empresa.
type ConfigSatisfacao struct {
	AtualizadoEm time.Time   `json:"atualizado_em" doc:"Versão: devolva em «versao» ao salvar"`
	Ativo        bool        `json:"ativo" doc:"Envia a pesquisa por e-mail. Desativado por padrão"`
	DiasApos     int         `json:"dias_apos" doc:"Quantos dias depois de a venda ser entregue ou paga"`
	ValidadeDias int         `json:"validade_dias" doc:"Por quantos dias o link responde"`
	Lojas        []uuid.UUID `json:"lojas" doc:"Apenas estas lojas enviam a pesquisa. Vazio: todas"`
	Envio        bool        `json:"envio_disponivel" doc:"Há por onde enviar e-mail (SMTP da empresa ou da plataforma)"`
}

// EntradaConfigSatisfacao é o corpo de PUT /vendas/satisfacao/config.
type EntradaConfigSatisfacao struct {
	edicao.Precondicao
	Ativo        bool        `json:"ativo"`
	DiasApos     int         `json:"dias_apos" minimum:"1" maximum:"60"`
	ValidadeDias int         `json:"validade_dias" minimum:"7" maximum:"90"`
	Lojas        []uuid.UUID `json:"lojas" maxItems:"200" doc:"Vazio: todas as lojas"`
}

func (s *Service) Config(ctx context.Context) (ConfigSatisfacao, error) {
	if err := perms.Require(ctx, PermConfig); err != nil {
		return ConfigSatisfacao{}, err
	}
	out := ConfigSatisfacao{AtualizadoEm: time.Unix(0, 0).UTC(), DiasApos: diasAposPadrao, ValidadeDias: validadePadrao, Lojas: []uuid.UUID{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT ativo, dias_apos, validade_dias, updated_at FROM satisfacao_config`).Scan(&out.Ativo, &out.DiasApos, &out.ValidadeDias, &out.AtualizadoEm)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT loja_id FROM satisfacao_config_lojas ORDER BY loja_id`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			out.Lojas = ids
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.Envio = mail.AtivoPara(ctx, s.mail)
	return out, nil
}

func (s *Service) SalvarConfig(ctx context.Context, in EntradaConfigSatisfacao) (ConfigSatisfacao, error) {
	if err := perms.Require(ctx, PermConfig); err != nil {
		return ConfigSatisfacao{}, err
	}
	if in.DiasApos < 1 || in.DiasApos > 60 || in.ValidadeDias < 7 || in.ValidadeDias > 90 {
		return ConfigSatisfacao{}, apperr.InvalidMsg("Informe de 1 a 60 dias para enviar e de 7 a 90 dias de validade do link.")
	}
	lojas := slices.Clone(in.Lojas)
	slices.SortFunc(lojas, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	lojas = slices.Compact(lojas)
	if len(lojas) > maxLojasFiltro {
		return ConfigSatisfacao{}, apperr.InvalidMsg("O filtro excede o limite de lojas.")
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('satisfacao_config'), hashtext(app_tenant()::text))`); err != nil {
			return err
		}
		var atual time.Time
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT updated_at FROM satisfacao_config), 'epoch')`).Scan(&atual); err != nil {
			return err
		}
		if err := edicao.Conferir(in.Versao, atual); err != nil {
			return err
		}
		if len(lojas) > 0 {
			campos := apperr.Fields{}
			if err := db.ConferirIds(ctx, tx, campos, "lojas", db.Lojas, "Loja não encontrada.", lojas...); err != nil {
				return err
			}
			if err := campos.Err(); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO satisfacao_config (tenant_id, ativo, dias_apos, validade_dias, updated_at)
			VALUES (app_tenant(), $1, $2, $3, clock_timestamp())
			ON CONFLICT (tenant_id) DO UPDATE SET ativo = $1, dias_apos = $2, validade_dias = $3,
				updated_at = greatest(clock_timestamp(), satisfacao_config.updated_at + interval '1 microsecond')`, in.Ativo, in.DiasApos, in.ValidadeDias); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM satisfacao_config_lojas`); err != nil {
			return err
		}
		for _, l := range lojas {
			if _, err := tx.Exec(ctx, `INSERT INTO satisfacao_config_lojas (tenant_id, loja_id) VALUES (app_tenant(), $1)`, l); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "satisfacao_config", uuid.Nil, "atualizada", map[string]any{"ativo": in.Ativo, "dias_apos": in.DiasApos, "lojas": len(lojas)})
	})
	if err != nil {
		return ConfigSatisfacao{}, err
	}
	return s.Config(ctx)
}

func principalSistema(tenant uuid.UUID) authctx.Principal {
	return authctx.Principal{TenantID: tenant, Nome: "Pesquisa de satisfação", Tipo: "sistema", Canal: "agendador"}
}
