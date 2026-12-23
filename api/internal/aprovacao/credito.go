package aprovacao

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso/casar"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Crédito de aprovação pré-autorizado (PERM-16b, Q9, docs/modulos/permissoes-v2.md §11.4): quem aprova libera, antes da viagem do vendedor,
// «até R$ X de desconto acima do limite, até tal data», opcionalmente para um cliente ou uma loja. Só pessoa logada concede e revoga, nunca a si
// mesma e nunca além do que ela mesma pode aprovar. O uso (e o saldo) ficam em platform/acesso/consumo e vendas/credito.go.

// permCredito é quem decide sobre os créditos (revoga): quem aprova e quem administra o acesso. Ver também vale para quem vê as aprovações.
const (
	permCredito    = PermAprovar + "|config.grupos"
	permVerCredito = permCredito + "|" + PermVer
)

const msgCreditoDesligado = "O crédito pré-autorizado está desligado. Ele é ligado por quem administra o acesso e só vale com os limites de vendas ativos."

// CreditoConfig é o interruptor do recurso.
type CreditoConfig struct {
	Ligado      bool              `json:"ligado" doc:"A empresa usa o crédito pré-autorizado"`
	ModuloAtivo bool              `json:"modulo_ativo" doc:"Os limites de vendas estão em vigor (modo ativo): sem isso o crédito não vale"`
	Vendedores  []CreditoVendedor `json:"vendedores,omitempty" doc:"Quem pode receber um crédito; só vem para quem concede"`
}

// atendeLoja: o usuário u trabalha numa das lojas do parâmetro (ou tem acesso a todas).
func atendeLoja(param string) string {
	return `(EXISTS (SELECT 1 FROM user_lojas ul WHERE ul.user_id = u.id AND ul.loja_id = ANY(` + param + `))
		OR EXISTS (SELECT 1 FROM grupos_acesso g WHERE g.id = u.grupo_id AND '*' = ANY(g.permissoes)))`
}

// CreditoVendedor é uma opção do seletor de quem recebe o crédito (funcionário ativo com acesso a uma loja de quem concede, menos quem pergunta).
type CreditoVendedor struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

// CreditoInterruptor é o pedido de ligar ou desligar.
type CreditoInterruptor struct {
	Ligado bool `json:"ligado"`
}

// CreditoConcedido é um crédito na lista de quem aprova.
type CreditoConcedido struct {
	ID            uuid.UUID  `json:"id"`
	FuncionarioID *uuid.UUID `json:"funcionario_id"`
	Vendedor      string     `json:"vendedor"`
	Valor         string     `json:"valor"`
	Usado         string     `json:"usado" doc:"Já reservado por pedidos"`
	Disponivel    string     `json:"disponivel"`
	Validade      string     `json:"validade" format:"date"`
	ClienteID     *uuid.UUID `json:"cliente_id"`
	Cliente       string     `json:"cliente"`
	LojaID        *uuid.UUID `json:"loja_id"`
	Loja          string     `json:"loja"`
	Motivo        string     `json:"motivo"`
	ConcedidoPor  string     `json:"concedido_por"`
	CriadoEm      time.Time  `json:"criado_em"`
	RevogadoEm    *time.Time `json:"revogado_em"`
	RevogadoPor   string     `json:"revogado_por"`
	Situacao      string     `json:"situacao" enum:"ativo,usado,vencido,revogado,suspenso"`
	Impedimento   string     `json:"impedimento,omitempty" doc:"Por que o crédito suspenso não pode ser usado agora"`
	concedente    uuid.UUID
}

// CreditoEntrada é o crédito a conceder.
type CreditoEntrada struct {
	FuncionarioID uuid.UUID  `json:"funcionario_id" format:"uuid" doc:"O vendedor (funcionário com acesso ao sistema)"`
	Valor         string     `json:"valor" maxLength:"24" doc:"Até quanto, em R$, o desconto pode passar do limite dele"`
	Validade      string     `json:"validade,omitempty" required:"false" format:"date" doc:"Último dia em que vale (horário de Brasília); vazio = hoje"`
	ClienteID     *uuid.UUID `json:"cliente_id,omitempty" required:"false" format:"uuid" doc:"Só para este cliente"`
	LojaID        *uuid.UUID `json:"loja_id,omitempty" required:"false" format:"uuid" doc:"Só nesta loja. Obrigatória para quem não tem acesso a todas as lojas"`
	Motivo        string     `json:"motivo,omitempty" required:"false" maxLength:"300"`
}

// CreditoFiltro filtra a lista.
type CreditoFiltro struct {
	httpapi.ListParams
	FuncionarioID string `query:"funcionario_id" required:"false" format:"uuid"`
	Situacao      string `query:"situacao" required:"false" enum:"ativos,todos" default:"ativos"`
}

// CreditoPagina é uma página de créditos.
type CreditoPagina struct {
	Items   []CreditoConcedido `json:"items"`
	Total   int                `json:"total"`
	Page    int                `json:"page"`
	PerPage int                `json:"per_page"`
}

// ConfigCredito lê o interruptor.
func (s *Service) ConfigCredito(ctx context.Context) (CreditoConfig, error) {
	if err := perms.Require(ctx, permVerCredito); err != nil {
		return CreditoConfig{}, err
	}
	out := CreditoConfig{ModuloAtivo: consumo.CreditoPossivel(ctx)}
	p := authctx.Atual(ctx)
	concede := perms.RequireHumano(ctx, PermAprovar, "") == nil
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT credito_preautorizado FROM acesso_config), false)`).Scan(&out.Ligado); err != nil || !concede || !out.Ligado {
			return err
		}
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT f.id, f.nome FROM funcionarios f JOIN users u ON u.id = f.user_id AND u.ativo
			WHERE f.deleted_at IS NULL AND f.ativo AND u.id <> $1 AND ($2 OR `+atendeLoja("$3")+`) ORDER BY f.nome, f.id`, p.UserID, todas, lojas)
		if err != nil {
			return err
		}
		out.Vendedores, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CreditoVendedor])
		return err
	})
	return out, err
}

// DefinirCredito liga ou desliga o recurso na empresa: só quem administra o acesso, logado.
func (s *Service) DefinirCredito(ctx context.Context, in CreditoInterruptor) (CreditoConfig, error) {
	if err := perms.RequireHumano(ctx, "config.grupos", "Só uma pessoa logada pode ligar ou desligar o crédito pré-autorizado."); err != nil {
		return CreditoConfig{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO acesso_config (tenant_id, credito_preautorizado) VALUES (app_tenant(), $1)
			ON CONFLICT (tenant_id) DO UPDATE SET credito_preautorizado = $1`, in.Ligado); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "alcada", uuid.Must(uuid.NewV7()), "credito_preautorizado_configurado", map[string]any{"ligado": in.Ligado})
	})
	if err != nil {
		return CreditoConfig{}, err
	}
	return s.ConfigCredito(ctx)
}

const selectCredito = `SELECT c.id, f.id, coalesce(f.nome, v.nome), c.valor, coalesce(u.usado, 0), c.validade::text, c.cliente_id, coalesce(p.nome, ''),
	c.loja_id, coalesce(l.nome, ''), c.motivo, c.criado_por_nome, c.criado_em, c.revogado_em, c.revogado_por_nome, c.criado_por
	FROM creditos_preautorizados c
	JOIN users v ON v.id = c.vendedor_id
	LEFT JOIN LATERAL (SELECT id, nome FROM funcionarios WHERE user_id = c.vendedor_id ORDER BY deleted_at NULLS FIRST, id LIMIT 1) f ON true
	LEFT JOIN pessoas p ON p.id = c.cliente_id LEFT JOIN lojas l ON l.id = c.loja_id
	LEFT JOIN LATERAL (SELECT sum(valor) usado FROM credito_preautorizado_usos WHERE credito_id = c.id AND ativo) u ON true`

func lerCredito(hoje string) func(pgx.CollectableRow) (CreditoConcedido, error) {
	return func(r pgx.CollectableRow) (CreditoConcedido, error) {
		var c CreditoConcedido
		var valor, usado decimal.Decimal
		err := r.Scan(&c.ID, &c.FuncionarioID, &c.Vendedor, &valor, &usado, &c.Validade, &c.ClienteID, &c.Cliente,
			&c.LojaID, &c.Loja, &c.Motivo, &c.ConcedidoPor, &c.CriadoEm, &c.RevogadoEm, &c.RevogadoPor, &c.concedente)
		resta := decimal.Max(decimal.Zero, valor.Sub(usado))
		c.Valor, c.Usado, c.Disponivel = valor.StringFixed(2), usado.StringFixed(2), resta.StringFixed(2)
		switch {
		case c.RevogadoEm != nil:
			c.Situacao = "revogado"
		case c.Validade < hoje:
			c.Situacao = "vencido"
		case !resta.IsPositive():
			c.Situacao = "usado"
		default:
			c.Situacao = "ativo"
		}
		return c, err
	}
}

// marcarSuspensos tira de «ativo» o crédito de quem já não o aprovaria (a mesma conta do uso).
func marcarSuspensos(ctx context.Context, tx pgx.Tx, cs []CreditoConcedido) error {
	var concessoes []consumo.Concessao
	var quais []int
	for i, c := range cs {
		if c.Situacao != "ativo" {
			continue
		}
		valor, err := decimal.NewFromString(c.Valor)
		if err != nil {
			return err
		}
		concessoes, quais = append(concessoes, consumo.Concessao{Concedeu: c.concedente, Loja: c.LojaID, Valor: valor}), append(quais, i)
	}
	motivos, err := consumo.Impedimentos(ctx, tx, concessoes)
	if err != nil {
		return err
	}
	for i, m := range motivos {
		if m != "" {
			cs[quais[i]].Situacao, cs[quais[i]].Impedimento, cs[quais[i]].Disponivel = "suspenso", m, "0.00"
		}
	}
	return nil
}

// Creditos lista os créditos concedidos (os de validade mais longa primeiro), das lojas que quem pergunta alcança.
func (s *Service) Creditos(ctx context.Context, f CreditoFiltro) (CreditoPagina, error) {
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 200)
	out := CreditoPagina{Items: []CreditoConcedido{}, Page: jan.Page, PerPage: jan.Per}
	if err := perms.Require(ctx, permVerCredito); err != nil {
		return out, err
	}
	hoje := br.Hoje()
	var funcionario *uuid.UUID
	if t := strings.TrimSpace(f.FuncionarioID); t != "" {
		id, err := uuid.Parse(t)
		if err != nil {
			return out, apperr.Invalid(map[string]string{"funcionario_id": "Informe um id válido."})
		}
		funcionario = &id
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		onde := ` WHERE ($1::uuid IS NULL OR c.vendedor_id = (SELECT user_id FROM funcionarios WHERE id = $1))
			AND ($2 OR c.loja_id IS NULL OR c.loja_id = ANY($3))
			AND ($4 = 'todos' OR (c.revogado_em IS NULL AND c.validade >= $5::text::date))`
		args := []any{funcionario, todas, lojas, f.Situacao, hoje}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM creditos_preautorizados c`+onde, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, extras := jan.SQLParam(len(args) + 1)
		rows, err := tx.Query(ctx, selectCredito+onde+` ORDER BY c.validade DESC, c.criado_em DESC`+limite, append(args, extras...)...)
		if err != nil {
			return err
		}
		if out.Items, err = pgx.CollectRows(rows, lerCredito(hoje)); err != nil {
			return err
		}
		return marcarSuspensos(ctx, tx, out.Items)
	})
	return out, err
}

func obterCredito(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CreditoConcedido, error) {
	rows, err := tx.Query(ctx, selectCredito+` WHERE c.id = $1`, id)
	if err != nil {
		return CreditoConcedido{}, err
	}
	out, err := pgx.CollectExactlyOneRow(rows, lerCredito(br.Hoje()))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperr.NotFound("Crédito pré-autorizado")
	}
	return out, err
}

// ConcederCredito cria o crédito. Só quem aprova por conta própria, logado, nunca para si, e a soma do que essa pessoa deixou em aberto para o
// vendedor não passa do que ela mesma aprova (alcada.aprovacao_valor_max e o seu teto mensal de desconto).
func (s *Service) ConcederCredito(ctx context.Context, in CreditoEntrada) (CreditoConcedido, error) {
	if err := perms.RequireHumano(ctx, PermAprovar, "Só uma pessoa logada concede crédito pré-autorizado."); err != nil {
		return CreditoConcedido{}, err
	}
	p := authctx.Atual(ctx)
	if p.Delegacao != nil && !slices.ContainsFunc(p.Delegacao.Proprias, func(g string) bool { return casar.Concessao(g, PermAprovar) }) {
		return CreditoConcedido{}, apperr.Forbidden("Quem só aprova no lugar de outra pessoa não concede crédito pré-autorizado.")
	}
	f := apperr.Fields{}
	valor := num.MoedaPositiva(f, "valor", in.Valor)
	validade := br.HojeData()
	if t := strings.TrimSpace(in.Validade); t != "" {
		d, ok := br.DataISO(t)
		switch {
		case !ok:
			f.Add("validade", "Informe uma data válida.")
		case d.Before(br.HojeData()):
			f.Add("validade", "A data já passou.")
		case d.After(br.HojeData().AddDate(1, 0, 0)):
			f.Add("validade", "Informe uma data de no máximo um ano.")
		default:
			validade = d
		}
	}
	if err := f.Err(); err != nil {
		return CreditoConcedido{}, err
	}
	var out CreditoConcedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ligado bool
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT credito_preautorizado FROM acesso_config), false)`).Scan(&ligado); err != nil {
			return err
		}
		if !ligado || !consumo.CreditoPossivel(ctx) {
			return apperr.Conflict(msgCreditoDesligado)
		}
		var vendedor *uuid.UUID
		var vendedorNome string
		err := tx.QueryRow(ctx, `SELECT u.id, fu.nome FROM funcionarios fu LEFT JOIN users u ON u.id = fu.user_id AND u.ativo
			WHERE fu.id = $1 AND fu.deleted_at IS NULL`, in.FuncionarioID).Scan(&vendedor, &vendedorNome)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			f.Add("funcionario_id", db.MsgRegistroInexistente)
		case err != nil:
			return err
		case vendedor == nil:
			f.Add("funcionario_id", "Este vendedor não tem acesso ativo ao sistema.")
		case *vendedor == p.UserID:
			f.Add("funcionario_id", "Ninguém concede crédito a si mesmo.")
		}
		if in.ClienteID != nil {
			if err := db.ConferirIds(ctx, tx, f, "cliente_id", db.Clientes, "O cliente não existe.", *in.ClienteID); err != nil {
				return err
			}
		}
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		loja := in.LojaID
		if loja == nil && !todas {
			if len(lojas) != 1 {
				f.Add("loja_id", "Escolha a loja: o seu acesso não vale para todas.")
			} else {
				loja = &lojas[0]
			}
		}
		if loja != nil {
			if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "A loja não existe.", *loja); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if loja != nil {
			if err := perms.RequireLoja(ctx, tx, *loja); err != nil {
				return err
			}
			var atende bool
			if err := tx.QueryRow(ctx, `SELECT `+atendeLoja("ARRAY[$2::uuid]")+` FROM users u WHERE u.id = $1`, *vendedor, *loja).Scan(&atende); err != nil {
				return err
			}
			if !atende {
				f.Add("funcionario_id", "Este vendedor não atende a loja escolhida.")
				return f.Err()
			}
		}
		// duas concessões simultâneas ao mesmo vendedor serializam aqui: a soma do teto não se divide
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('credito:'||$1::text, 0))`, *vendedor); err != nil {
			return err
		}
		if err := conferirTetoDoConcedente(ctx, tx, *vendedor, p.UserID, loja, valor); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		motivo := strings.TrimSpace(in.Motivo)
		if _, err := tx.Exec(ctx, `INSERT INTO creditos_preautorizados (id, vendedor_id, valor, validade, cliente_id, loja_id, motivo, criado_por, criado_por_nome)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, *vendedor, valor, validade, in.ClienteID, loja, motivo, p.UserID, p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "credito_preautorizado", id, "credito_preautorizado_concedido", map[string]any{
			"vendedor": vendedorNome, "valor": valor.StringFixed(2), "validade": validade.Format(time.DateOnly), "cliente_id": in.ClienteID, "loja_id": loja}); err != nil {
			return err
		}
		out, err = obterCredito(ctx, tx, id)
		return err
	})
	return out, err
}

// conferirTetoDoConcedente: o em aberto que essa pessoa deixou para o vendedor, mais o novo, cabe no que ela mesma aprova e no seu teto mensal
// de desconto. Sem esses limites não há teto em reais, como nas aprovações (o percentual continua conferido no uso).
func conferirTetoDoConcedente(ctx context.Context, tx pgx.Tx, vendedor, concede uuid.UUID, loja *uuid.UUID, valor decimal.Decimal) error {
	lojaID := authctx.Atual(ctx).LojaID
	if loja != nil {
		lojaID = *loja
	}
	alcada, err := consumo.AlcadaDe(ctx, tx, concede, lojaID)
	if err != nil {
		return err
	}
	teto := alcada.Teto
	if teto == nil {
		return nil
	}
	var aberto decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(greatest(c.valor - coalesce(u.usado, 0), 0)), 0) FROM creditos_preautorizados c
		LEFT JOIN LATERAL (SELECT sum(valor) usado FROM credito_preautorizado_usos WHERE credito_id = c.id AND ativo) u ON true
		WHERE c.vendedor_id = $1 AND c.criado_por = $2 AND c.revogado_em IS NULL AND c.validade >= $3::text::date`, vendedor, concede, br.Hoje()).Scan(&aberto); err != nil {
		return err
	}
	if aberto.Add(valor).GreaterThan(*teto) {
		msg := "Você pode conceder até " + br.Reais(*teto) + " (o que você mesmo aprova)"
		if aberto.IsPositive() {
			msg += "; já há " + br.Reais(aberto) + " em aberto para este vendedor"
		}
		return apperr.Forbidden(msg + ".")
	}
	return nil
}

// RevogarCredito encerra o crédito na hora. O que já virou venda continua; orçamento ainda não vendido deixa de contar com ele.
func (s *Service) RevogarCredito(ctx context.Context, id uuid.UUID) (CreditoConcedido, error) {
	if err := perms.RequireHumano(ctx, permCredito, "Só uma pessoa logada revoga crédito pré-autorizado."); err != nil {
		return CreditoConcedido{}, err
	}
	p := authctx.Atual(ctx)
	var out CreditoConcedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja *uuid.UUID
		var revogado *time.Time
		err := tx.QueryRow(ctx, `SELECT loja_id, revogado_em FROM creditos_preautorizados WHERE id = $1 FOR UPDATE`, id).Scan(&loja, &revogado)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Crédito pré-autorizado")
		}
		if err != nil {
			return err
		}
		if err := perms.RequireLojaOpcional(ctx, tx, loja); err != nil {
			return err
		}
		if revogado != nil {
			return apperr.Conflict("Este crédito já foi revogado.")
		}
		if _, err := tx.Exec(ctx, `UPDATE creditos_preautorizados SET revogado_em = now(), revogado_por = $2, revogado_por_nome = $3 WHERE id = $1`,
			id, p.UserID, p.Nome); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "credito_preautorizado", id, "credito_preautorizado_revogado", nil); err != nil {
			return err
		}
		out, err = obterCredito(ctx, tx, id)
		return err
	})
	return out, err
}
