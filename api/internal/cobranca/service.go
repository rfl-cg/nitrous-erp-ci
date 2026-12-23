package cobranca

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const (
	permConfig = "config.cobranca"
	permVer    = "financeiro.receber.ver"
	permEditar = "financeiro.receber.editar"
	// permCobrar só anota o contato de cobrança (MCP-38: o escopo mcp:write leva esta, não a de editar a conta).
	permCobrar = "financeiro.receber.cobrar"
	maxPassos  = 12
)

type Service struct {
	db        *db.DB
	mail      mail.Sender
	hoje      func() time.Time    // injetável nos testes
	mensagens *mensageria.Service // CH: lembrete por WhatsApp (nil = só e-mail)
}

func New(d *db.DB, m mail.Sender) *Service {
	return &Service{db: d, mail: m, hoje: func() time.Time { return time.Now().In(br.Fuso) }}
}

// ConfigLoja é a política de uma loja.
type ConfigLoja struct {
	AtualizadoEm  time.Time `json:"atualizado_em"`
	LojaID        uuid.UUID `json:"loja_id"`
	LojaNome      string    `json:"loja_nome"`
	EncargosAtivo bool      `json:"encargos_ativo" doc:"Sugere multa e juros ao baixar conta a receber em atraso"`
	MultaPct      string    `json:"multa_pct" doc:"% de multa, uma vez"`
	JurosMesPct   string    `json:"juros_mes_pct" doc:"% de juros ao mês, pro rata die (1/30 por dia)"`
	CarenciaDias  int       `json:"carencia_dias" doc:"Até quantos dias de atraso não cobra"`
	JurosTetoPct  string    `json:"juros_teto_pct" doc:"Os juros acumulados nunca passam deste % do valor"`
	ReguaAtiva    bool      `json:"regua_ativa" doc:"Envia os lembretes da régua (e-mail) das contas desta loja"`
}

// EntradaLoja é o corpo de PUT /financeiro/cobranca/lojas/{id}.
type EntradaLoja struct {
	edicao.Precondicao
	EncargosAtivo bool   `json:"encargos_ativo"`
	MultaPct      string `json:"multa_pct" doc:"0 a 20"`
	JurosMesPct   string `json:"juros_mes_pct" doc:"0 a 30"`
	CarenciaDias  int    `json:"carencia_dias" minimum:"0" maximum:"60"`
	JurosTetoPct  string `json:"juros_teto_pct,omitempty" required:"false" doc:"0 a 1000. Vazio = 100"`
	ReguaAtiva    bool   `json:"regua_ativa"`
}

// ConfigCobranca é a configuração completa: a política de cada loja e os passos da régua (da empresa).
type ConfigCobranca struct {
	AtualizadoEm time.Time    `json:"atualizado_em"`
	Lojas        []ConfigLoja `json:"lojas"`
	Passos       []Passo      `json:"passos"`
	Sugestao     []Passo      `json:"sugestao" doc:"Régua pronta para usar. Só aparece enquanto a empresa não tem passos."`
	Variaveis    []string     `json:"variaveis"`
	Envio        bool         `json:"envio_disponivel" doc:"Há por onde enviar e-mail (SMTP da empresa ou do sistema)"`
}

// EntradaPassos é o corpo de PUT /financeiro/cobranca/passos: a lista inteira substitui a anterior.
type EntradaPassos struct {
	edicao.Precondicao
	Passos []Passo `json:"passos" maxItems:"12"`
}

// Ler devolve a política de todas as lojas ativas (as nunca configuradas vêm desligadas) e os passos da régua.
func (s *Service) Ler(ctx context.Context) (ConfigCobranca, error) {
	out := ConfigCobranca{Lojas: []ConfigLoja{}, Passos: []Passo{}, Sugestao: []Passo{}, Variaveis: Variaveis}
	if err := perms.Require(ctx, permConfig+"|"+permVer); err != nil {
		return out, err
	}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		permitidas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT l.id, l.nome, coalesce(c.encargos_ativo, false), coalesce(c.multa_pct, 0), coalesce(c.juros_mes_pct, 0),
			       coalesce(c.carencia_dias, 0), coalesce(c.juros_teto_pct, 100), coalesce(c.regua_ativa, false), coalesce(c.atualizado_em, 'epoch')
			FROM lojas l LEFT JOIN cobranca_lojas c ON c.loja_id = l.id
			WHERE l.ativo AND (NOT $1 OR l.id = ANY($2)) ORDER BY lower(l.nome), l.id`, restrito, permitidas)
		if err != nil {
			return err
		}
		out.Lojas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ConfigLoja, error) {
			var c ConfigLoja
			var m, j, t decimal.Decimal
			err := r.Scan(&c.LojaID, &c.LojaNome, &c.EncargosAtivo, &m, &j, &c.CarenciaDias, &t, &c.ReguaAtiva, &c.AtualizadoEm)
			c.MultaPct, c.JurosMesPct, c.JurosTetoPct = num.S2(m), num.S2(j), num.S2(t)
			return c, err
		})
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT cobranca_passos_atualizado_em FROM financeiro_config), 'epoch')`).Scan(&out.AtualizadoEm); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT dias, assunto, mensagem, ativo FROM cobranca_passos ORDER BY dias`)
		if err != nil {
			return err
		}
		out.Passos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Passo])
		return err
	})
	if err != nil {
		return out, err
	}
	if len(out.Passos) == 0 {
		out.Sugestao = Sugestao()
	}
	out.Envio = mail.AtivoPara(ctx, s.mail)
	return out, nil
}

func decEntre(f apperr.Fields, campo, valor string, min, max int64, padrao string) decimal.Decimal {
	if strings.TrimSpace(valor) == "" {
		valor = padrao
	}
	d := num.Dec(f, campo, valor)
	if d.LessThan(decimal.NewFromInt(min)) || d.GreaterThan(decimal.NewFromInt(max)) {
		f.Add(campo, "Informe um valor de "+decimal.NewFromInt(min).String()+" a "+decimal.NewFromInt(max).String()+".")
	}
	return d
}

// SalvarLoja grava a política da loja.
func (s *Service) SalvarLoja(ctx context.Context, loja uuid.UUID, in EntradaLoja) (ConfigLoja, error) {
	if err := perms.Require(ctx, permConfig); err != nil {
		return ConfigLoja{}, err
	}
	var out ConfigLoja
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, err := conferirLoja(ctx, tx, loja, in.Versao)
		if err != nil {
			return err
		}
		return salvarLoja(ctx, tx, loja, nome, in, &out)
	})
	return out, err
}

func salvarLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, nome string, in EntradaLoja, out *ConfigLoja) error {
	f := apperr.Fields{}
	multa := decEntre(f, "multa_pct", in.MultaPct, 0, 20, "0")
	juros := decEntre(f, "juros_mes_pct", in.JurosMesPct, 0, 30, "0")
	teto := decEntre(f, "juros_teto_pct", in.JurosTetoPct, 0, 1000, "100")
	if in.CarenciaDias < 0 || in.CarenciaDias > 60 {
		f.Add("carencia_dias", "A carência vai de 0 a 60 dias.")
	}
	if err := f.Err(); err != nil {
		return err
	}

	var nova time.Time
	if err := tx.QueryRow(ctx, `
			INSERT INTO cobranca_lojas (tenant_id, loja_id, encargos_ativo, multa_pct, juros_mes_pct, carencia_dias, juros_teto_pct, regua_ativa)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (tenant_id, loja_id) DO UPDATE SET encargos_ativo = $2, multa_pct = $3, juros_mes_pct = $4, carencia_dias = $5,
			  juros_teto_pct = $6, regua_ativa = $7, atualizado_em = greatest(clock_timestamp(), cobranca_lojas.atualizado_em + interval '1 microsecond')
			RETURNING atualizado_em`,
		loja, in.EncargosAtivo, multa, juros, in.CarenciaDias, teto, in.ReguaAtiva).Scan(&nova); err != nil {
		return err
	}
	*out = ConfigLoja{AtualizadoEm: nova, LojaID: loja, LojaNome: nome, EncargosAtivo: in.EncargosAtivo, MultaPct: num.S2(multa), JurosMesPct: num.S2(juros),
		CarenciaDias: in.CarenciaDias, JurosTetoPct: num.S2(teto), ReguaAtiva: in.ReguaAtiva}
	return audit.Log(ctx, tx, "cobranca_loja", loja, "atualizado", map[string]any{"encargos_ativo": in.EncargosAtivo, "regua_ativa": in.ReguaAtiva})
}

func conferirLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, versao *time.Time) (string, error) {
	if err := perms.RequireLoja(ctx, tx, loja); err != nil {
		return "", err
	}
	var nome string
	//nome:ok trava a linha da loja (FOR NO KEY UPDATE) na mesma leitura do nome
	if err := tx.QueryRow(ctx, `SELECT nome FROM lojas WHERE id = $1 FOR NO KEY UPDATE`, loja).Scan(&nome); err != nil {
		if err == pgx.ErrNoRows {
			return "", apperr.NotFound("Loja")
		}
		return "", err
	}
	var atual time.Time
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT atualizado_em FROM cobranca_lojas WHERE loja_id = $1), 'epoch')`, loja).Scan(&atual); err != nil {
		return "", err
	}
	return nome, edicao.Conferir(versao, atual)
}

// SalvarPassos substitui os passos da régua da empresa.
func (s *Service) SalvarPassos(ctx context.Context, in EntradaPassos) ([]Passo, error) {
	if err := perms.Require(ctx, permConfig); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := conferirPassos(ctx, tx, in.Versao); err != nil {
			return err
		}
		return salvarPassos(ctx, tx, in)
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(in.Passos, func(a, b Passo) int { return a.Dias - b.Dias })
	return in.Passos, nil
}

func salvarPassos(ctx context.Context, tx pgx.Tx, in EntradaPassos) error {
	if len(in.Passos) > maxPassos {
		return apperr.InvalidMsg("No máximo 12 passos.")
	}
	vistos := map[int]bool{}
	for i, p := range in.Passos {
		p.Assunto, p.Mensagem = strings.TrimSpace(p.Assunto), strings.TrimSpace(p.Mensagem)
		in.Passos[i] = p
		switch {
		case p.Dias < -60 || p.Dias > 365:
			return apperr.InvalidMsg("Os dias de um passo vão de -60 a 365.")
		case vistos[p.Dias]:
			return apperr.InvalidMsg("Há dois passos no mesmo dia.")
		case p.Assunto == "" || len(p.Assunto) > 200:
			return apperr.InvalidMsg("Todo passo precisa de assunto (até 200 caracteres).")
		case p.Mensagem == "" || len(p.Mensagem) > 4000:
			return apperr.InvalidMsg("Todo passo precisa de mensagem (até 4000 caracteres).")
		}
		vistos[p.Dias] = true
	}

	if _, err := tx.Exec(ctx, `DELETE FROM cobranca_passos`); err != nil {
		return err
	}
	for _, p := range in.Passos {
		if _, err := tx.Exec(ctx, `INSERT INTO cobranca_passos (id, tenant_id, dias, assunto, mensagem, ativo) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
			uuid.Must(uuid.NewV7()), p.Dias, p.Assunto, p.Mensagem, p.Ativo); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO financeiro_config (tenant_id, cobranca_passos_atualizado_em)
			VALUES (app_tenant(), clock_timestamp()) ON CONFLICT (tenant_id) DO UPDATE SET cobranca_passos_atualizado_em =
			greatest(clock_timestamp(), financeiro_config.cobranca_passos_atualizado_em + interval '1 microsecond')`); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "cobranca_regua", uuid.Nil, "atualizada", map[string]any{"passos": len(in.Passos)})
}

func conferirPassos(ctx context.Context, tx pgx.Tx, versao *time.Time) error {
	if err := edicao.TravarColecao(ctx, tx, "cobranca_passos"); err != nil {
		return err
	}
	var atual time.Time
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT cobranca_passos_atualizado_em FROM financeiro_config), 'epoch')`).Scan(&atual); err != nil {
		return err
	}
	return edicao.Conferir(versao, atual)
}

type AlteracaoLojaCobranca struct {
	LojaID uuid.UUID `json:"loja_id"`
	EntradaLoja
}

type AlteracoesCobranca struct {
	Lojas []AlteracaoLojaCobranca `json:"lojas,omitempty" maxItems:"200"`
	Regua *EntradaPassos          `json:"regua,omitempty"`
}

// SalvarConfig aplica todas as alterações em uma transação.
func (s *Service) SalvarConfig(ctx context.Context, in AlteracoesCobranca) error {
	if err := perms.Require(ctx, permConfig); err != nil {
		return err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") {
		return f.Err()
	}
	lojas := slices.Clone(in.Lojas)
	slices.SortFunc(lojas, func(a, b AlteracaoLojaCobranca) int {
		return strings.Compare(a.LojaID.String(), b.LojaID.String())
	})
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		nomes := make([]string, len(lojas))
		for i, l := range lojas {
			if i > 0 && l.LojaID == lojas[i-1].LojaID {
				return apperr.InvalidMsg("Informe cada loja uma única vez.")
			}
			nome, err := conferirLoja(ctx, tx, l.LojaID, l.Versao)
			if err != nil {
				return err
			}
			nomes[i] = nome
		}
		if in.Regua != nil {
			if err := conferirPassos(ctx, tx, in.Regua.Versao); err != nil {
				return err
			}
		}
		for i, l := range lojas {
			if err := salvarLoja(ctx, tx, l.LojaID, nomes[i], l.EntradaLoja, &ConfigLoja{}); err != nil {
				return err
			}
		}
		if in.Regua != nil {
			return salvarPassos(ctx, tx, *in.Regua)
		}
		return nil
	})
}

func principalSistema(tenant uuid.UUID) authctx.Principal {
	return authctx.Principal{TenantID: tenant, Nome: "Régua de cobrança", Tipo: "sistema", Canal: "agendador"}
}

// DefinirHoje troca o relógio do service (só os testes): o dia da régua e dos encargos passa a vir do teste.
func (s *Service) DefinirHoje(f func() time.Time) { s.hoje = f }
