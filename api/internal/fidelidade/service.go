// Package fidelidade é o programa de pontos (FID-01): configuração por loja, extrato do cliente e resgate em vale-compra.
// O livro de pontos fica em platform/pontos (compartilhado com Vendas e com a rotina diária de eventos); o resgate cria o crédito
// pelo serviço de vales de Vendas (injetado), nunca por um segundo tipo de crédito.
package fidelidade

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/livro"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/pontos"
)

const (
	PermVer      = "marketing.fidelidade.ver"
	PermEditar   = "marketing.fidelidade.editar"
	PermResgatar = "marketing.fidelidade.resgatar"
)

// EmitirVale cria o vale-compra do resgate dentro da transação (vendas.EmitirValeTx).
type EmitirVale func(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, valor decimal.Decimal, origem, observacao string) (uuid.UUID, string, error)

// LinkDescadastro devolve o link de descadastro de promoções do cliente (marketing.Service.URLDescadastro).
type LinkDescadastro func(empresa, cliente uuid.UUID, email string) string

type Service struct {
	db          *db.DB
	vale        EmitirVale
	mail        mail.Sender
	descadastro LinkDescadastro
	fila        PelaFila
}

// PelaFila manda o aviso pelo caminho das promoções do marketing (marketing.Service.EnviarAviso): janela, cota, bloqueios e link.
type PelaFila func(ctx context.Context, chave string, cliente uuid.UUID, msg mail.Msg) error

// ComFila troca o envio direto do aviso pelo caminho das promoções (FID-02; desligado por padrão: NITROUS_FIDELIDADE_AVISO_FILA).
func (s *Service) ComFila(f PelaFila) *Service {
	s.fila = f
	return s
}

func New(d *db.DB, vale EmitirVale, m mail.Sender, descadastro LinkDescadastro) *Service {
	return &Service{db: d, vale: vale, mail: m, descadastro: descadastro}
}

// ---------- Configuração por loja ----------

type FidelidadeConfigLoja struct {
	LojaID        uuid.UUID `json:"loja_id"`
	LojaNome      string    `json:"loja_nome"`
	Ativo         bool      `json:"ativo" doc:"Programa ativado nesta loja. Inicia desativado."`
	PontosPorReal string    `json:"pontos_por_real" doc:"Pontos ganhos por R$ 1 vendido (arredonda para baixo no total da venda)"`
	PontosResgate int       `json:"pontos_resgate" doc:"Pontos de cada bloco de resgate"`
	ValorResgate  string    `json:"valor_resgate" doc:"Valor em reais do vale gerado por bloco de pontos"`
	ValidadeMeses int       `json:"validade_meses" doc:"Meses de validade dos pontos; 0 = não vencem"`
	AvisarDias    int       `json:"avisar_dias" doc:"Quantos dias antes do vencimento avisar o cliente; 0 = não avisa"`
	AtivoDesde    string    `json:"ativo_desde" doc:"Dia (AAAA-MM-DD, Brasília) em que o programa foi ativado pela última vez; vazio: nunca ativado. Somente leitura: vendas anteriores a essa data não geram pontos"`
}

type FidelidadeConfigEntrada struct {
	Ativo         bool   `json:"ativo"`
	PontosPorReal string `json:"pontos_por_real"`
	PontosResgate int    `json:"pontos_resgate" minimum:"1" maximum:"1000000"`
	ValorResgate  string `json:"valor_resgate"`
	ValidadeMeses int    `json:"validade_meses" minimum:"0" maximum:"120"`
	AvisarDias    int    `json:"avisar_dias" minimum:"0" maximum:"365"`
}

func (s *Service) ListarConfig(ctx context.Context) ([]FidelidadeConfigLoja, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	out := []FidelidadeConfigLoja{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		permitidas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT l.id, l.nome FROM lojas l WHERE (NOT $1::boolean OR l.id = ANY($2)) ORDER BY l.nome, l.id`, restrito, permitidas)
		if err != nil {
			return err
		}
		type loja struct {
			id   uuid.UUID
			nome string
		}
		lojas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (loja, error) {
			var l loja
			return l, r.Scan(&l.id, &l.nome)
		})
		if err != nil {
			return err
		}
		for _, l := range lojas {
			c, err := pontos.LerConfig(ctx, tx, l.id)
			if err != nil {
				return err
			}
			out = append(out, configLoja(c, l.nome))
		}
		return nil
	})
	return out, err
}

func configLoja(c pontos.Config, nome string) FidelidadeConfigLoja {
	desde := ""
	if c.AtivoDesde != nil {
		desde = br.DataEm(*c.AtivoDesde)
	}
	return FidelidadeConfigLoja{AtivoDesde: desde, LojaID: c.LojaID, LojaNome: nome, Ativo: c.Ativo, PontosPorReal: c.PontosPorReal.StringFixed(2), PontosResgate: c.PontosResgate,
		ValorResgate: num.S2(c.ValorResgate), ValidadeMeses: c.ValidadeMeses, AvisarDias: c.AvisarDias}
}

func (s *Service) SalvarConfig(ctx context.Context, loja uuid.UUID, in FidelidadeConfigEntrada) (FidelidadeConfigLoja, error) {
	if err := perms.Require(perms.SemPlanoSe(ctx, !in.Ativo), PermEditar); err != nil {
		return FidelidadeConfigLoja{}, err
	}
	f := apperr.Fields{}
	ppr := num.Dec(f, "pontos_por_real", in.PontosPorReal)
	if ppr.Exponent() < -2 || !ppr.IsPositive() || ppr.GreaterThan(decimal.NewFromInt(1000)) {
		f.Add("pontos_por_real", "Informe um valor entre 0,01 e 1.000, com no máximo 2 casas decimais.")
	}
	val := num.MoedaPositiva(f, "valor_resgate", in.ValorResgate)
	if err := f.Err(); err != nil {
		return FidelidadeConfigLoja{}, err
	}
	var out FidelidadeConfigLoja
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, achou, err := db.NomeDe(ctx, tx, "lojas", loja)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.NotFound("Loja")
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fidelidade_config (tenant_id, loja_id, ativo, pontos_por_real, pontos_resgate, valor_resgate, validade_meses, avisar_dias, ativo_desde)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, CASE WHEN $2::boolean THEN now() END)
			ON CONFLICT (tenant_id, loja_id) DO UPDATE SET
				ativo_desde = CASE WHEN $2::boolean AND (NOT fidelidade_config.ativo OR fidelidade_config.ativo_desde IS NULL) THEN now() ELSE fidelidade_config.ativo_desde END,
				ativo = $2, pontos_por_real = $3, pontos_resgate = $4, valor_resgate = $5, validade_meses = $6, avisar_dias = $7, updated_at = now()`,
			loja, in.Ativo, ppr, in.PontosResgate, val, in.ValidadeMeses, in.AvisarDias); err != nil {
			return err
		}
		c, err := pontos.LerConfig(ctx, tx, loja)
		if err != nil {
			return err
		}
		out = configLoja(c, nome)
		return audit.Log(ctx, tx, "fidelidade_config", loja, "alterada", out)
	})
	return out, err
}

// ---------- Saldo e extrato ----------

type FidelidadeSaldo struct {
	ClienteID    uuid.UUID `json:"cliente_id"`
	Saldo        int       `json:"saldo" doc:"A soma do livro de pontos do cliente. Pode ficar negativo quando uma venda cujos pontos já foram resgatados é devolvida: o resgate fica bloqueado até a recomposição do saldo"`
	Disponivel   int       `json:"disponivel" doc:"Pontos que o cliente pode gastar hoje: o saldo sem os pontos já vencidos que a rotina diária ainda não lançou"`
	AVencer      int       `json:"a_vencer" doc:"Pontos que vencem na janela de aviso (os mais antigos saem primeiro)"`
	VenceEm      string    `json:"vence_em" doc:"Data do próximo vencimento (AAAA-MM-DD); vazio se nada vence"`
	AceitaAvisos bool      `json:"aceita_avisos" doc:"O cliente aceitou receber promoções por e-mail; apenas nesse caso recebe o aviso de pontos a vencer"`
}

type FidelidadeMovimento struct {
	ID          uuid.UUID  `json:"id"`
	Tipo        string     `json:"tipo" enum:"ganho,resgate,estorno,expiracao"`
	Motivo      string     `json:"motivo" enum:"venda,ajuste,resgate_cancelado,resgate,devolucao,cancelamento,expiracao,mesclagem,mesclagem_divida"`
	Pontos      int        `json:"pontos" doc:"Positivo no ganho; negativo nos demais (zero só em registro sem efeito no saldo)"`
	LojaID      uuid.UUID  `json:"loja_id"`
	PedidoID    *uuid.UUID `json:"pedido_id"`
	DevolucaoID *uuid.UUID `json:"devolucao_id"`
	ValeID      *uuid.UUID `json:"vale_id"`
	ValeCodigo  string     `json:"vale_codigo"`
	ExpiraEm    string     `json:"expira_em" doc:"Só no ganho; vazio: não vence"`
	Observacao  string     `json:"observacao"`
	Ator        string     `json:"ator"`
	CriadoEm    time.Time  `json:"criado_em"`
}

type FidelidadeExtrato struct {
	FidelidadeSaldo
	Movimentos httpapi.Page[FidelidadeMovimento] `json:"movimentos"`
}

type FiltroExtrato struct {
	httpapi.IDPath
	Page    int `query:"page" default:"1" minimum:"1"`
	PerPage int `query:"per_page" minimum:"1" maximum:"200"`
}

func saldoDe(ctx context.Context, tx pgx.Tx, cliente uuid.UUID) (FidelidadeSaldo, error) {
	r := FidelidadeSaldo{ClienteID: cliente}
	if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, cliente); err != nil {
		return r, err
	}
	var venc *time.Time
	// a vencer na janela = o que vence até a antecedência, menos o que já venceu e a rotina diária ainda não lançou
	const janela = `(SELECT coalesce(max(avisar_dias), 30) FROM fidelidade_config WHERE avisar_dias > 0)`
	err := tx.QueryRow(ctx, `SELECT coalesce(sum(pontos), 0)::int,
			coalesce(sum(pontos), 0)::int - `+pontos.SQLAVencer("$1::uuid", "$2::date - 1")+`::int,
			greatest(`+pontos.SQLAVencer("$1::uuid", "$2::date + "+janela)+` - `+pontos.SQLAVencer("$1::uuid", "$2::date - 1")+`, 0)::int,
			(SELECT min(l.expira_em) FROM (`+pontos.SQLLotes("$1::uuid")+`) l WHERE l.rest > 0 AND l.expira_em >= $2::date),
			(SELECT promo_email_consentimento FROM pessoas WHERE id = $1)
		FROM fidelidade_movimentos WHERE cliente_id = $1`, cliente, hojeBR()).Scan(&r.Saldo, &r.Disponivel, &r.AVencer, &venc, &r.AceitaAvisos)
	if err != nil {
		return r, err
	}
	if r.AVencer > 0 && venc != nil {
		r.VenceEm = venc.Format(time.DateOnly)
	} else {
		r.AVencer = 0
	}
	return r, nil
}

// Saldo é o que o MCP (saldo_fidelidade) e a ficha do cliente leem.
func (s *Service) Saldo(ctx context.Context, cliente uuid.UUID) (FidelidadeSaldo, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return FidelidadeSaldo{}, err
	}
	var out FidelidadeSaldo
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = saldoDe(ctx, tx, cliente)
		return
	})
	return out, err
}

func (s *Service) Extrato(ctx context.Context, fl FiltroExtrato) (FidelidadeExtrato, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return FidelidadeExtrato{}, err
	}
	cliente := uuid.MustParse(fl.ID)
	page, per := max(fl.Page, 1), fl.PerPage
	var out FidelidadeExtrato
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if per <= 0 {
			per = s.db.PaginaPadrao(ctx)
		}
		if out.FidelidadeSaldo, err = saldoDe(ctx, tx, cliente); err != nil {
			return err
		}
		out.Movimentos = httpapi.Page[FidelidadeMovimento]{Items: []FidelidadeMovimento{}, Page: page, PerPage: per}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM fidelidade_movimentos WHERE cliente_id = $1`, cliente).Scan(&out.Movimentos.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT m.id, m.tipo, m.motivo, m.pontos, m.loja_id, m.pedido_id, m.devolucao_id, m.vale_id, coalesce(v.codigo, ''), coalesce(to_char(m.expira_em, 'YYYY-MM-DD'), ''),
				coalesce(m.observacao, ''), coalesce(m.ator_nome, ''), m.created_at
			FROM fidelidade_movimentos m LEFT JOIN vales_compra v ON v.id = m.vale_id
			WHERE m.cliente_id = $1 ORDER BY m.created_at DESC, m.id DESC`+(db.Janela{Page: page, Per: per}).SQL(), cliente)
		if err != nil {
			return err
		}
		out.Movimentos.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (m FidelidadeMovimento, err error) {
			err = r.Scan(&m.ID, &m.Tipo, &m.Motivo, &m.Pontos, &m.LojaID, &m.PedidoID, &m.DevolucaoID, &m.ValeID, &m.ValeCodigo, &m.ExpiraEm, &m.Observacao, &m.Ator, &m.CriadoEm)
			return
		})
		return err
	})
	return out, err
}

// ---------- Resgate: pontos viram vale-compra ----------

type FidelidadeResgateEntrada struct {
	LojaID uuid.UUID `json:"loja_id" doc:"Loja cujas regras de resgate valem"`
	Pontos int       `json:"pontos" minimum:"1" maximum:"100000000" doc:"Múltiplo do bloco de resgate da loja"`
}

type FidelidadeResgate struct {
	ValeID     uuid.UUID `json:"vale_id"`
	ValeCodigo string    `json:"vale_codigo"`
	Valor      string    `json:"valor"`
	Pontos     int       `json:"pontos"`
	Saldo      int       `json:"saldo" doc:"Pontos que sobraram"`
}

func (s *Service) Resgatar(ctx context.Context, cliente uuid.UUID, in FidelidadeResgateEntrada) (FidelidadeResgate, error) {
	if err := perms.Require(ctx, PermResgatar); err != nil {
		return FidelidadeResgate{}, err
	}
	var out FidelidadeResgate
	// a resposta perdida, repetida com a mesma Idempotency-Key, devolve o mesmo vale
	err := idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		if err := acesso.ExigirCliente(ctx, tx, acesso.OpVer, cliente); err != nil {
			return err
		}
		_, achou, err := db.NomeDe(ctx, tx, "lojas", in.LojaID)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.Invalid(map[string]string{"loja_id": "Esta loja não existe."})
		}
		if err := perms.RequireLoja(ctx, tx, in.LojaID); err != nil {
			return err
		}
		cfg, err := pontos.LerConfig(ctx, tx, in.LojaID)
		if err != nil {
			return err
		}
		if !cfg.Ativo {
			return apperr.Conflict("O programa de pontos está desativado nesta loja.")
		}
		if in.Pontos%cfg.PontosResgate != 0 {
			return apperr.Invalid(map[string]string{"pontos": fmt.Sprintf("O resgate é em blocos de %d pontos.", cfg.PontosResgate)})
		}
		// duas pessoas resgatando ao mesmo tempo esperam uma pela outra: o saldo é conferido já com o cliente travado
		if err := pontos.Travar(ctx, tx, cliente); err != nil {
			return err
		}
		saldo, err := pontos.Saldo(ctx, tx, cliente)
		if err != nil {
			return err
		}
		disponivel, err := pontos.Disponivel(ctx, tx, cliente, hojeBR()) // sem os pontos vencidos que a rotina diária ainda não lançou
		if err != nil {
			return err
		}
		if livro.NegativoInt(saldo) {
			return apperr.Conflict(fmt.Sprintf("O saldo do cliente está negativo (%d pontos) por devolução de venda cujos pontos já foram utilizados. O resgate será liberado quando o cliente acumular pontos novamente.", saldo))
		}
		if !livro.CobreInt(disponivel, in.Pontos) {
			return apperr.Conflict(fmt.Sprintf("O cliente tem %d pontos disponíveis; não é possível resgatar %d.", max(disponivel, 0), in.Pontos))
		}
		valor := cfg.ValorResgate.Mul(decimal.NewFromInt(int64(in.Pontos / cfg.PontosResgate)))
		obs := fmt.Sprintf("Resgate de %d pontos de fidelidade", in.Pontos)
		valeID, codigo, err := s.vale(ctx, tx, cliente, valor, "fidelidade", obs)
		if err != nil {
			return err
		}
		ator := authctx.Atual(ctx)
		if _, err := pontos.Lancar(ctx, tx, pontos.Lancamento{LojaID: in.LojaID, ClienteID: cliente, Tipo: "resgate", Motivo: "resgate", Pontos: -in.Pontos, ValeID: &valeID, Observacao: obs, Ator: ator.Nome}); err != nil {
			return err
		}
		out = FidelidadeResgate{ValeID: valeID, ValeCodigo: codigo, Valor: num.S2(valor), Pontos: in.Pontos, Saldo: saldo - in.Pontos}
		return audit.Log(ctx, tx, "pessoa", cliente, "fidelidade_resgate", map[string]any{"pontos": in.Pontos, "valor": out.Valor, "vale": codigo})
	})
	return out, err
}

func hojeBR() time.Time {
	return br.HojeEm(time.UTC)
}
