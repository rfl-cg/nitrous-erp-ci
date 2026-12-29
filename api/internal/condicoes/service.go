package condicoes

import (
	"context"
	"fmt"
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
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Quem cadastra condições é quem cadastra as outras opções auxiliares do Financeiro (formas de pagamento, contas, situações);
// quem vende, compra ou lança no Financeiro só precisa enxergá-las para escolher.
const (
	permCriar  = "financeiro.auxiliares.criar"
	permEditar = "financeiro.auxiliares.editar"
	permVer    = "financeiro.auxiliares.ver|financeiro.pagar.ver|financeiro.receber.ver|financeiro.pagar.criar|financeiro.receber.criar|vendas.orcamentos.criar|vendas.vendas.criar|estoque.compras.criar"
)

type Service struct {
	db   *db.DB
	hoje func() time.Time // injetável nos testes
}

func New(d *db.DB) *Service {
	return &Service{db: d, hoje: func() time.Time { return time.Now().In(br.Fuso) }}
}

// ParcelaCondicaoEntrada é uma linha da condição, como se grava.
type ParcelaCondicaoEntrada struct {
	Base        string `json:"base,omitempty" required:"false" enum:"emissao,fim_mes,dia_fixo," doc:"De onde conta o prazo: emissao (dias depois da emissão, padrão), fim_mes (dias depois do fim do mês da emissão) ou dia_fixo (um dia do mês, alguns meses depois)"`
	Dias        int    `json:"dias" minimum:"0" maximum:"365" doc:"emissao e fim_mes: dias de prazo. dia_fixo: o dia do mês (1 a 31; o mês curto usa o último dia)"`
	Meses       int    `json:"meses,omitempty" required:"false" minimum:"0" maximum:"24" doc:"Só dia_fixo: quantos meses depois da emissão (1 = o mês seguinte)"`
	Percentual  string `json:"percentual" doc:"% do total nesta parcela. A soma de todas fecha 100"`
	ComDesconto bool   `json:"com_desconto,omitempty" required:"false" doc:"Vale o desconto por antecipação (quando a condição escolhe só as parcelas marcadas)"`
}

// CondicaoEntrada é o corpo de criar e editar.
type CondicaoEntrada struct {
	edicao.Precondicao
	Nome             string                   `json:"nome" minLength:"1" maxLength:"80" doc:"Nome da condição, único na empresa (ex.: 30/60/90 dias)"`
	Ativa            *bool                    `json:"ativa,omitempty" required:"false" doc:"Vazio: ativa na criação, mantém na edição"`
	Padrao           bool                     `json:"padrao,omitempty" required:"false" doc:"A condição padrão da empresa (só uma; a anterior deixa de ser)"`
	Observacao       string                   `json:"observacao,omitempty" required:"false" maxLength:"200" doc:"Anotação livre sobre a condição"`
	DescontoPct      string                   `json:"desconto_pct,omitempty" required:"false" doc:"Desconto por antecipação, em %, de 0 a menos de 100. É sugerido como desconto concedido na baixa. Vazio: sem desconto"`
	DescontoDias     int                      `json:"desconto_dias,omitempty" required:"false" minimum:"0" maximum:"365" doc:"O desconto vale até quantos dias antes do vencimento (0 = até o próprio vencimento)"`
	DescontoParcelas string                   `json:"desconto_parcelas,omitempty" required:"false" enum:"todas,marcadas," doc:"todas (as que vencem depois da emissão, padrão) ou só as marcadas com com_desconto"`
	AjusteVencimento string                   `json:"ajuste_vencimento,omitempty" required:"false" enum:"manter,proximo_dia_util,dia_util_anterior," doc:"Se o vencimento cair em fim de semana ou feriado: manter (padrão), proximo_dia_util ou dia_util_anterior. Os feriados são os nacionais e os da UF da loja"`
	Parcelas         []ParcelaCondicaoEntrada `json:"parcelas" minItems:"1" maxItems:"120" doc:"As parcelas, na ordem: prazo e percentual de cada uma; os percentuais somam 100"`
}

type ParcelaCondicao struct {
	Numero      int    `json:"numero"`
	Base        string `json:"base" enum:"emissao,fim_mes,dia_fixo"`
	Dias        int    `json:"dias"`
	Meses       int    `json:"meses"`
	Percentual  string `json:"percentual"`
	ComDesconto bool   `json:"com_desconto"`
}

type CondicaoPagamento struct {
	AtualizadoEm     time.Time         `json:"atualizado_em"`
	ID               uuid.UUID         `json:"id"`
	Nome             string            `json:"nome"`
	Ativa            bool              `json:"ativa"`
	Padrao           bool              `json:"padrao" doc:"A condição padrão da empresa"`
	Observacao       string            `json:"observacao"`
	DescontoPct      string            `json:"desconto_pct" doc:"0.00 = sem desconto por antecipação"`
	DescontoDias     int               `json:"desconto_dias"`
	DescontoParcelas string            `json:"desconto_parcelas" enum:"todas,marcadas"`
	AjusteVencimento string            `json:"ajuste_vencimento" enum:"manter,proximo_dia_util,dia_util_anterior" doc:"O que fazer quando o vencimento cai em fim de semana ou feriado"`
	Parcelas         []ParcelaCondicao `json:"parcelas"`
	Usos             int               `json:"usos" doc:"Em quantos clientes, fornecedores, vendas e compras está escolhida"`
}

// ParcelaSimulada é uma parcela calculada pela condição.
type ParcelaSimulada struct {
	Numero      int     `json:"numero"`
	Vencimento  string  `json:"vencimento"`
	MovidoDe    *string `json:"movido_de,omitempty" required:"false" doc:"Vencimento antes do ajuste de dia útil (AAAA-MM-DD), quando a condição o moveu"`
	Percentual  string  `json:"percentual"`
	Valor       string  `json:"valor"`
	DescontoPct *string `json:"desconto_pct,omitempty" required:"false" doc:"Desconto por antecipação desta parcela, em %"`
	DescontoAte *string `json:"desconto_ate,omitempty" required:"false" doc:"Último dia para pagar com desconto"`
}

// SimulacaoCondicaoEntrada: a condição salva (condicao_id) ou um rascunho ainda não gravado (condicao).
type SimulacaoCondicaoEntrada struct {
	CondicaoID *uuid.UUID       `json:"condicao_id,omitempty" required:"false"`
	Condicao   *CondicaoEntrada `json:"condicao,omitempty" required:"false" doc:"Rascunho para a tela de edição simular sem gravar. Ignorado se vier condicao_id"`
	Valor      string           `json:"valor" doc:"Total a parcelar, em reais"`
	Emissao    string           `json:"emissao,omitempty" required:"false" doc:"AAAA-MM-DD. Vazio: hoje"`
}

type SimulacaoCondicao struct {
	Valida     bool              `json:"valida" doc:"false quando a condição não fecha (percentuais fora de 100 %, total pequeno demais)"`
	Mensagem   string            `json:"mensagem,omitempty" doc:"Por que não é válida"`
	Total      string            `json:"total"`
	SomaPct    string            `json:"soma_pct" doc:"Soma dos percentuais das parcelas"`
	Parcelas   []ParcelaSimulada `json:"parcelas"`
	Conferido  bool              `json:"conferido" doc:"A soma das parcelas fecha o total, em centavos"`
	Emissao    string            `json:"emissao"`
	CondicaoID *uuid.UUID        `json:"condicao_id,omitempty"`
}

type rascunho struct {
	Cond             Cond
	Ativa            *bool
	Padrao           bool
	Observacao       string
	DescontoPct      decimal.Decimal
	DescontoDias     int
	DescontoParcelas string
	Nome             string
}

// montar lê e valida a entrada. Com fechar, os percentuais precisam somar 100 (gravar); sem, só a estrutura (simular).
func montar(f apperr.Fields, in CondicaoEntrada, fechar bool) rascunho {
	r := rascunho{Ativa: in.Ativa, Padrao: in.Padrao, Nome: strings.TrimSpace(in.Nome), Observacao: strings.TrimSpace(in.Observacao)}
	if r.Nome == "" {
		f.Add("nome", "Informe o nome da condição.")
	}
	if len([]rune(r.Nome)) > 80 {
		f.Add("nome", "O nome deve ter no máximo 80 caracteres.")
	}
	r.DescontoPct = num.Dec(f, "desconto_pct", in.DescontoPct)
	if r.DescontoPct.IsNegative() || r.DescontoPct.GreaterThanOrEqual(cem) || r.DescontoPct.Exponent() < -2 {
		f.Add("desconto_pct", "O desconto vai de 0 a menos de 100 %, com até 2 casas decimais.")
	}
	r.DescontoDias = in.DescontoDias
	if r.DescontoDias < 0 || r.DescontoDias > 365 {
		f.Add("desconto_dias", "Informe de 0 a 365 dias.")
	}
	r.DescontoParcelas = in.DescontoParcelas
	switch r.DescontoParcelas {
	case "":
		r.DescontoParcelas = DescTodas
	case DescTodas, DescMarcadas:
	default:
		f.Add("desconto_parcelas", "Escolha todas as parcelas ou só as marcadas.")
	}
	if n := len(in.Parcelas); n == 0 {
		f.Add("parcelas", "A condição precisa de pelo menos uma parcela.")
	} else if n > MaxParcelas {
		f.Add("parcelas", fmt.Sprintf("O máximo é %d parcelas.", MaxParcelas))
	}
	soma, marcadas := decimal.Zero, 0
	for i, p := range in.Parcelas {
		c := ParcelaCond{Numero: i + 1, Base: p.Base, Dias: p.Dias, Meses: p.Meses, ComDesconto: p.ComDesconto}
		if c.Base == "" {
			c.Base = BaseEmissao
		}
		campo := func(s string) string { return fmt.Sprintf("parcelas.%d.%s", i, s) }
		switch c.Base {
		case BaseEmissao, BaseFimMes:
			if c.Dias < 0 || c.Dias > 365 {
				f.Add(campo("dias"), "Informe de 0 a 365 dias.")
			}
			if c.Meses != 0 {
				f.Add(campo("meses"), "Os meses só valem para o dia fixo do mês.")
			}
		case BaseDiaFixo:
			if c.Dias < 1 || c.Dias > 31 {
				f.Add(campo("dias"), "Informe o dia do mês, de 1 a 31.")
			}
			if c.Meses == 0 { // "todo dia 10": o mês seguinte, se não disser
				c.Meses = 1
			}
			if c.Meses < 1 || c.Meses > 24 {
				f.Add(campo("meses"), "Informe de 1 a 24 meses depois da emissão.")
			}
		default:
			f.Add(campo("base"), "Escolha emissão, fim do mês ou dia fixo do mês.")
		}
		c.Percentual = num.Dec(f, campo("percentual"), p.Percentual)
		if !c.Percentual.IsPositive() || c.Percentual.GreaterThan(cem) || c.Percentual.Exponent() < -2 {
			f.Add(campo("percentual"), "O percentual vai de 0,01 a 100, com até 2 casas decimais.")
		}
		soma = soma.Add(c.Percentual)
		if c.ComDesconto {
			marcadas++
		}
		r.Cond.Parcelas = append(r.Cond.Parcelas, c)
	}
	if fechar && len(in.Parcelas) > 0 && !soma.Equal(cem) {
		if soma.LessThan(cem) {
			f.Add("parcelas", fmt.Sprintf("Os percentuais somam %s %%. Faltam %s %% para totalizar 100 %%.", soma.StringFixed(2), cem.Sub(soma).StringFixed(2)))
		} else {
			f.Add("parcelas", fmt.Sprintf("Os percentuais somam %s %%. Excedem 100 %% em %s %%.", soma.StringFixed(2), soma.Sub(cem).StringFixed(2)))
		}
	}
	if fechar && r.DescontoPct.IsPositive() && r.DescontoParcelas == DescMarcadas && marcadas == 0 {
		f.Add("desconto_parcelas", "Marque as parcelas que têm o desconto, ou escolha todas.")
	}
	switch in.AjusteVencimento {
	case "":
		r.Cond.Ajuste = AjusteManter
	case AjusteManter, AjusteProximoDiaUtil, AjusteDiaUtilAnterior:
		r.Cond.Ajuste = in.AjusteVencimento
	default:
		f.Add("ajuste_vencimento", "Escolha manter, próximo dia útil ou dia útil anterior.")
	}
	r.Cond.Nome, r.Cond.DescontoPct, r.Cond.DescontoDias, r.Cond.DescontoParcelas = r.Nome, r.DescontoPct, r.DescontoDias, r.DescontoParcelas
	return r
}

const colunas = `c.id, c.nome, c.ativa, c.padrao, c.observacao, c.desconto_pct, c.desconto_dias, c.desconto_parcelas, c.updated_at, c.ajuste_vencimento,
	(SELECT count(*) FROM pessoas p WHERE p.condicao_pagamento_id = c.id AND p.deleted_at IS NULL)
	+ (SELECT count(*) FROM pedidos p WHERE p.condicao_pagamento_id = c.id AND p.deleted_at IS NULL)
	+ (SELECT count(*) FROM compras p WHERE p.condicao_pagamento_id = c.id AND p.deleted_at IS NULL)`

func lerCondicao(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]CondicaoPagamento, error) {
	// x:ok sql: where é literal passado pelos dois chamadores do pacote; busca e filtros em $n
	rows, err := tx.Query(ctx, `SELECT `+colunas+` FROM condicoes_pagamento c `+where, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (CondicaoPagamento, error) {
		var c CondicaoPagamento
		var pct decimal.Decimal
		err := r.Scan(&c.ID, &c.Nome, &c.Ativa, &c.Padrao, &c.Observacao, &pct, &c.DescontoDias, &c.DescontoParcelas, &c.AtualizadoEm, &c.AjusteVencimento, &c.Usos)
		c.DescontoPct, c.Parcelas = num.S2(pct), []ParcelaCondicao{}
		return c, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]uuid.UUID, len(out))
	pos := map[uuid.UUID]int{}
	for i, c := range out {
		ids[i], pos[c.ID] = c.ID, i
	}
	prs, err := tx.Query(ctx, `SELECT condicao_id, numero, base, dias, meses, percentual, com_desconto FROM condicao_parcelas WHERE condicao_id = ANY($1) ORDER BY condicao_id, numero`, ids)
	if err != nil {
		return nil, err
	}
	defer prs.Close()
	for prs.Next() {
		var id uuid.UUID
		var p ParcelaCondicao
		var pct decimal.Decimal
		if err := prs.Scan(&id, &p.Numero, &p.Base, &p.Dias, &p.Meses, &pct, &p.ComDesconto); err != nil {
			return nil, err
		}
		p.Percentual = num.S2(pct)
		out[pos[id]].Parcelas = append(out[pos[id]].Parcelas, p)
	}
	return out, prs.Err()
}

// Listar devolve as condições da empresa. Só ativas: apenas as ativas (para escolher numa venda, compra ou lançamento).
func (s *Service) Listar(ctx context.Context, busca string, soAtivas bool) ([]CondicaoPagamento, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	out := []CondicaoPagamento{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerCondicao(ctx, tx, `WHERE ($1 = '' OR lower(c.nome) LIKE lower($3)) AND (NOT $2 OR c.ativa) ORDER BY c.padrao DESC, lower(c.nome), c.id`, strings.TrimSpace(busca), soAtivas, db.Contem(strings.TrimSpace(busca)))
		return err
	})
	if out == nil {
		out = []CondicaoPagamento{}
	}
	return out, err
}

func (s *Service) Obter(ctx context.Context, id uuid.UUID) (CondicaoPagamento, error) {
	var out CondicaoPagamento
	if err := perms.Require(ctx, permVer); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = obter(ctx, tx, id)
		return err
	})
	return out, err
}

func obter(ctx context.Context, tx pgx.Tx, id uuid.UUID) (CondicaoPagamento, error) {
	cs, err := lerCondicao(ctx, tx, `WHERE c.id = $1`, id)
	if err != nil {
		return CondicaoPagamento{}, err
	}
	if len(cs) == 0 {
		return CondicaoPagamento{}, apperr.NotFound("Condição de pagamento")
	}
	return cs[0], nil
}

func gravarParcelas(ctx context.Context, tx pgx.Tx, id uuid.UUID, r rascunho) error {
	if _, err := tx.Exec(ctx, `DELETE FROM condicao_parcelas WHERE condicao_id = $1`, id); err != nil {
		return err
	}
	for _, p := range r.Cond.Parcelas {
		if _, err := tx.Exec(ctx, `INSERT INTO condicao_parcelas (tenant_id, condicao_id, numero, base, dias, meses, percentual, com_desconto) VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7)`,
			id, p.Numero, p.Base, p.Dias, p.Meses, p.Percentual, p.ComDesconto); err != nil {
			return err
		}
	}
	return nil
}

// nomeLivre diz se outra condição já usa o nome (sem diferenciar maiúsculas).
func nomeLivre(ctx context.Context, tx pgx.Tx, f apperr.Fields, nome string, exceto uuid.UUID) error {
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM condicoes_pagamento WHERE lower(nome) = lower($1) AND id <> $2)`, nome, exceto).Scan(&existe); err != nil {
		return err
	}
	if existe {
		f.Add("nome", "Já existe uma condição com este nome.")
	}
	return nil
}

func (s *Service) gravar(ctx context.Context, id uuid.UUID, in CondicaoEntrada) (CondicaoPagamento, error) {
	novo := id == uuid.Nil
	perm := permEditar
	if novo {
		perm = permCriar
	}
	if err := perms.Require(ctx, perm); err != nil {
		return CondicaoPagamento{}, err
	}
	f := apperr.Fields{}
	r := montar(f, in, true)
	if err := f.Err(); err != nil {
		return CondicaoPagamento{}, err
	}
	var out CondicaoPagamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if !novo {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Condição de pagamento", `SELECT updated_at FROM condicoes_pagamento WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			if _, err := obter(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := nomeLivre(ctx, tx, f, r.Nome, id); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		ativa := true
		if r.Ativa != nil {
			ativa = *r.Ativa
		} else if !novo {
			if err := tx.QueryRow(ctx, `SELECT ativa FROM condicoes_pagamento WHERE id = $1`, id).Scan(&ativa); err != nil {
				return err
			}
		}
		padrao := r.Padrao && ativa
		if r.Padrao && !ativa {
			return apperr.Invalid(map[string]string{"padrao": "Uma condição inativa não pode ser a padrão da empresa."})
		}
		if padrao { // só uma padrão: tira das outras antes (índice único parcial)
			if _, err := tx.Exec(ctx, `UPDATE condicoes_pagamento SET padrao = false, updated_at = now() WHERE padrao AND id <> $1`, id); err != nil {
				return err
			}
		}
		if novo {
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO condicoes_pagamento (id, tenant_id, nome, ativa, padrao, observacao, desconto_pct, desconto_dias, desconto_parcelas, ajuste_vencimento)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`, id, r.Nome, ativa, padrao, r.Observacao, r.DescontoPct, r.DescontoDias, r.DescontoParcelas, r.Cond.Ajuste); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE condicoes_pagamento SET nome = $2, ativa = $3, padrao = $4, observacao = $5, desconto_pct = $6, desconto_dias = $7,
			desconto_parcelas = $8, ajuste_vencimento = $9, updated_at = now() WHERE id = $1`, id, r.Nome, ativa, padrao, r.Observacao, r.DescontoPct, r.DescontoDias, r.DescontoParcelas, r.Cond.Ajuste); err != nil {
			return err
		}
		if err := gravarParcelas(ctx, tx, id, r); err != nil {
			return err
		}
		acao := "atualizado"
		if novo {
			acao = "criado"
		}
		if err := audit.Log(ctx, tx, "condicao_pagamento", id, acao, map[string]any{"nome": r.Nome, "parcelas": len(r.Cond.Parcelas), "ativa": ativa, "padrao": padrao}); err != nil {
			return err
		}
		var err error
		out, err = obter(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) Criar(ctx context.Context, in CondicaoEntrada) (CondicaoPagamento, error) {
	return s.gravar(ctx, uuid.Nil, in)
}

func (s *Service) Atualizar(ctx context.Context, id uuid.UUID, in CondicaoEntrada) (CondicaoPagamento, error) {
	return s.gravar(ctx, id, in)
}

// Duplicar copia a condição com o nome "… (cópia)" (ativa, sem ser a padrão).
func (s *Service) Duplicar(ctx context.Context, id uuid.UUID) (CondicaoPagamento, error) {
	if err := perms.Require(ctx, permCriar); err != nil {
		return CondicaoPagamento{}, err
	}
	var out CondicaoPagamento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := obter(ctx, tx, id)
		if err != nil {
			return err
		}
		nome := c.Nome + " (cópia)"
		for i := 2; ; i++ {
			var existe bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM condicoes_pagamento WHERE lower(nome) = lower($1))`, nome).Scan(&existe); err != nil {
				return err
			}
			if !existe {
				break
			}
			nome = fmt.Sprintf("%s (cópia %d)", c.Nome, i)
		}
		novoID := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO condicoes_pagamento (id, tenant_id, nome, ativa, padrao, observacao, desconto_pct, desconto_dias, desconto_parcelas, ajuste_vencimento)
			SELECT $2, app_tenant(), $3, true, false, observacao, desconto_pct, desconto_dias, desconto_parcelas, ajuste_vencimento FROM condicoes_pagamento WHERE id = $1`, id, novoID, nome); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO condicao_parcelas (tenant_id, condicao_id, numero, base, dias, meses, percentual, com_desconto)
			SELECT app_tenant(), $2, numero, base, dias, meses, percentual, com_desconto FROM condicao_parcelas WHERE condicao_id = $1`, id, novoID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "condicao_pagamento", novoID, "criado", map[string]any{"nome": nome, "copia_de": id}); err != nil {
			return err
		}
		out, err = obter(ctx, tx, novoID)
		return err
	})
	return out, err
}

func dataOuHoje(f apperr.Fields, hoje time.Time, campo, s string) time.Time {
	if d := num.Data(f, campo, s, false); d != nil {
		return *d
	}
	return br.DiaCivil(hoje)
}

func simular(c Cond, total decimal.Decimal, emissao time.Time) SimulacaoCondicao {
	out := SimulacaoCondicao{Total: num.S2(total), Emissao: emissao.Format(time.DateOnly), Parcelas: []ParcelaSimulada{}}
	pct := decimal.Zero
	for _, p := range c.Parcelas {
		pct = pct.Add(p.Percentual)
	}
	out.SomaPct = num.S2(pct)
	gs, err := Gerar(c, total, emissao)
	if err != nil {
		out.Mensagem = err.Error()
		return out
	}
	soma := decimal.Zero
	for _, g := range gs {
		p := ParcelaSimulada{Numero: g.Numero, Vencimento: g.Vencimento.Format(time.DateOnly), Percentual: num.S2(g.Percentual), Valor: num.S2(g.Valor)}
		if g.DescontoPct.IsPositive() {
			pp, ate := num.S2(g.DescontoPct), g.DescontoAte.Format(time.DateOnly)
			p.DescontoPct, p.DescontoAte = &pp, &ate
		}
		if !g.Original.IsZero() {
			mv := g.Original.Format(time.DateOnly)
			p.MovidoDe = &mv
		}
		out.Parcelas = append(out.Parcelas, p)
		soma = soma.Add(g.Valor)
	}
	out.Valida, out.Conferido = true, soma.Equal(total)
	return out
}

// Simular mostra as parcelas que a condição daria para um total e uma emissão. Não grava nada.
func (s *Service) Simular(ctx context.Context, in SimulacaoCondicaoEntrada) (SimulacaoCondicao, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return SimulacaoCondicao{}, err
	}
	f := apperr.Fields{}
	total := num.MoedaPositiva(f, "valor", in.Valor)
	emissao := dataOuHoje(f, s.hoje(), "emissao", in.Emissao)
	var c Cond
	switch {
	case in.CondicaoID != nil:
	case in.Condicao != nil:
		c = montar(f, *in.Condicao, false).Cond
	default:
		f.Add("condicao_id", "Escolha uma condição.")
	}
	if err := f.Err(); err != nil {
		return SimulacaoCondicao{}, err
	}
	var out SimulacaoCondicao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.CondicaoID != nil {
			var err error
			if c, err = Carregar(ctx, tx, *in.CondicaoID); err != nil {
				return err
			}
		}
		var err error
		if c.UF, err = UFDaLoja(ctx, tx, authctx.Atual(ctx).LojaID); err != nil {
			return err
		}
		out = simular(c, total, emissao)
		if in.CondicaoID != nil {
			out.CondicaoID = in.CondicaoID
		}
		return nil
	})
	return out, err
}

// Carregar lê uma condição (com as parcelas) para gerar parcelas; não confere permissão (quem chama é a venda, a compra ou o Financeiro).
func Carregar(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Cond, error) {
	var c Cond
	var ativa bool
	err := tx.QueryRow(ctx, `SELECT id::text, nome, ativa, desconto_pct, desconto_dias, desconto_parcelas, ajuste_vencimento FROM condicoes_pagamento WHERE id = $1`, id).
		Scan(&c.ID, &c.Nome, &ativa, &c.DescontoPct, &c.DescontoDias, &c.DescontoParcelas, &c.Ajuste)
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Condição de pagamento")
	}
	if err != nil {
		return c, err
	}
	if !ativa {
		return c, apperr.InvalidMsg("A condição de pagamento \"" + c.Nome + "\" está inativa.")
	}
	rows, err := tx.Query(ctx, `SELECT numero, base, dias, meses, percentual, com_desconto FROM condicao_parcelas WHERE condicao_id = $1 ORDER BY numero`, id)
	if err != nil {
		return c, err
	}
	c.Parcelas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ParcelaCond, error) {
		var p ParcelaCond
		err := r.Scan(&p.Numero, &p.Base, &p.Dias, &p.Meses, &p.Percentual, &p.ComDesconto)
		return p, err
	})
	return c, err
}

// Existe confere que a condição é da empresa e está ativa; o erro cai no campo informado.
func Existe(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, id uuid.UUID) error {
	return existe(ctx, tx, f, campo, id, true)
}

// ExisteQualquer confere só que a condição é da empresa (ativa ou não): serve ao padrão do cliente e do fornecedor, que não
// pode travar o cadastro quando alguém inativa a condição depois. A venda e a compra conferem a ativa na hora de gerar as parcelas.
func ExisteQualquer(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, id uuid.UUID) error {
	return existe(ctx, tx, f, campo, id, false)
}

func existe(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, id uuid.UUID, soAtiva bool) error {
	var nome string
	var ativa bool
	err := tx.QueryRow(ctx, `SELECT nome, ativa FROM condicoes_pagamento WHERE id = $1`, id).Scan(&nome, &ativa)
	switch {
	case err == pgx.ErrNoRows:
		f.Add(campo, "Condição de pagamento não encontrada.")
		return nil
	case err != nil:
		return err
	case !ativa && soAtiva:
		f.Add(campo, "A condição de pagamento \""+nome+"\" está inativa.")
	}
	return nil
}

// UFDaLoja é a UF cadastrada da loja (vazio se não houver), que decide os feriados estaduais do ajuste de vencimento.
func UFDaLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (string, error) {
	var uf string
	err := tx.QueryRow(ctx, `SELECT uf FROM fiscal_lojas WHERE loja_id = $1`, loja).Scan(&uf)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	return uf, err
}

// GerarDe carrega a condição e divide o total entre as parcelas, a partir da emissão. A loja dá a UF dos feriados. Erro de condição inativa, inexistente ou
// que não fecha vai no campo informado.
func GerarDe(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, id, loja uuid.UUID, total decimal.Decimal, emissao time.Time) ([]Gerada, error) {
	c, err := Carregar(ctx, tx, id)
	if e, ok := apperr.As(err); ok {
		f.Add(campo, e.Msg)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if c.UF, err = UFDaLoja(ctx, tx, loja); err != nil {
		return nil, err
	}
	gs, err := Gerar(c, total, emissao)
	if e, ok := err.(ErroGerar); ok {
		f.Add(campo, string(e))
		return nil, nil
	}
	return gs, err
}
