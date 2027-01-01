package canais

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/estoque/reserva"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Regras de estoque e de preço por conta (CV-04). Ficam em mkt_contas.config (jsonb), junto das demais chaves da conta;
// a loja de onde sai o saldo é a da conta (uma conta atende uma loja).

const (
	EstoqueCompartilhado = "compartilhado"
	EstoqueReservado     = "reservado"

	PrecoOK            = "ok"
	PrecoDivergente    = "divergente"
	PrecoAbaixoMargem  = "abaixo_margem"
	PrecoSemPreco      = "sem_preco"
	maxAjusteCanalPct  = 500
	margemMinimaMaxPct = 99
)

// ConfigContaCanal é a configuração de preço e estoque de uma conta, como a API a lê e a grava.
type ConfigContaCanal struct {
	Preco   RegrasPrecoCanal   `json:"preco"`
	Estoque RegrasEstoqueCanal `json:"estoque"`
	LojaID  uuid.UUID          `json:"loja_id" required:"false" doc:"Loja de onde sai o saldo (a da conta; só leitura)"`
}

// RegrasPrecoCanal: o preço do canal nasce do preço do produto (da tabela escolhida, ou o de venda) mais o ajuste do canal;
// um anúncio pode ter preço fixo, que vale no lugar. A margem mínima barra preço no prejuízo.
type RegrasPrecoCanal struct {
	TabelaID         *uuid.UUID `json:"tabela_id,omitempty" required:"false" doc:"Tabela de preço de origem; vazio usa a tabela própria da loja da conta, se houver, ou o preço de venda do produto"`
	AjustePct        string     `json:"ajuste_pct" required:"false" pattern:"^-?\\d{1,3}(\\.\\d{1,2})?$" default:"0" doc:"Ajuste do canal sobre o preço-base, em %. Ex.: 8 soma 8%"`
	Arredondar90     bool       `json:"arredondar_90" required:"false" doc:"Termina o preço em ,90 (312,40 passa a 312,90)"`
	MargemMinimaPct  string     `json:"margem_minima_pct" required:"false" pattern:"^\\d{1,2}(\\.\\d{1,2})?$" default:"0" doc:"Margem mínima sobre o preço, em %, calculada sobre o custo do produto; 0 desativa. As tarifas do canal ainda não entram (CV-11)"`
	EnviarAutomatico bool       `json:"enviar_automatico" required:"false" doc:"Reenvia o preço quando a sincronização encontrar o preço do canal diferente do calculado (só anúncios com «enviar preço»)"`
}

// RegrasEstoqueCanal: compartilhado envia o saldo da loja menos a reserva; reservado envia a quantidade fixa de cada anúncio
// (limitada ao saldo disponível: nunca se vende o que não existe).
type RegrasEstoqueCanal struct {
	Regra            string `json:"regra" required:"false" enum:"compartilhado,reservado" default:"compartilhado"`
	ReservaSeguranca int    `json:"reserva_seguranca" required:"false" minimum:"0" maximum:"100000" doc:"Unidades que nunca vão ao canal"`
	PausarAZero      bool   `json:"pausar_a_zero" required:"false" default:"true" doc:"Registra que o anúncio deve pausar a zero e reativar com saldo (o Mercado Livre já faz isso automaticamente ao receber zero)"`
}

// configInterna é o que fica no jsonb da conta (nomes planos, junto de reserva_estoque que veio da CV-01).
type configInterna struct {
	TabelaID         *uuid.UUID `json:"preco_tabela_id,omitempty"`
	AjustePct        string     `json:"preco_ajuste_pct,omitempty"`
	Arredondar90     bool       `json:"preco_arredondar_90,omitempty"`
	MargemMinimaPct  string     `json:"margem_minima_pct,omitempty"`
	EnviarAutomatico bool       `json:"preco_automatico,omitempty"`
	Regra            string     `json:"estoque_regra,omitempty"`
	Reserva          int        `json:"reserva_estoque,omitempty"`
	PausarAZero      *bool      `json:"pausar_a_zero,omitempty"`
}

func (c configInterna) publica(loja uuid.UUID) ConfigContaCanal {
	out := ConfigContaCanal{LojaID: loja}
	out.Preco = RegrasPrecoCanal{TabelaID: c.TabelaID, AjustePct: orZero(c.AjustePct), Arredondar90: c.Arredondar90, MargemMinimaPct: orZero(c.MargemMinimaPct), EnviarAutomatico: c.EnviarAutomatico}
	out.Estoque = RegrasEstoqueCanal{Regra: c.Regra, ReservaSeguranca: c.Reserva, PausarAZero: c.PausarAZero == nil || *c.PausarAZero}
	if out.Estoque.Regra == "" {
		out.Estoque.Regra = EstoqueCompartilhado
	}
	return out
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

func lerConfig(ctx context.Context, tx pgx.Tx, conta uuid.UUID) (configInterna, uuid.UUID, error) {
	var raw []byte
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT config, loja_id FROM mkt_contas WHERE id = $1`, conta).Scan(&raw, &loja); err != nil {
		return configInterna{}, uuid.Nil, err
	}
	var c configInterna
	_ = json.Unmarshal(raw, &c) // chave estranha ou inválida: vale o padrão
	return c, loja, nil
}

// ObterConfigConta devolve as regras de preço e estoque da conta.
func (s *Service) ObterConfigConta(ctx context.Context, id uuid.UUID) (ConfigContaCanal, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return ConfigContaCanal{}, err
	}
	var out ConfigContaCanal
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, _, err := s.confereConta(ctx, tx, id)
		if err != nil {
			return err
		}
		c, loja, err := lerConfig(ctx, tx, ref.ID)
		if err != nil {
			return err
		}
		out = c.publica(loja)
		return nil
	})
	return out, err
}

// SalvarConfigConta grava as regras (só as chaves de preço e estoque; as outras do jsonb ficam) e recalcula o estado do
// preço dos anúncios da conta com a regra nova. Não envia nada ao canal: «Recalcular preço» faz isso.
func (s *Service) SalvarConfigConta(ctx context.Context, id uuid.UUID, in ConfigContaCanal) (ConfigContaCanal, error) {
	if err := perms.Require(ctx, PermConfigurar); err != nil {
		return ConfigContaCanal{}, err
	}
	f := apperr.Fields{}
	ajuste, err := decimal.NewFromString(orZero(in.Preco.AjustePct))
	if err != nil || ajuste.Abs().GreaterThan(decimal.NewFromInt(maxAjusteCanalPct)) || ajuste.LessThanOrEqual(decimal.NewFromInt(-100)) {
		f.Add("preco.ajuste_pct", "Ajuste inválido (use de -99 a 500).")
	}
	margem, err := decimal.NewFromString(orZero(in.Preco.MargemMinimaPct))
	if err != nil || margem.IsNegative() || margem.GreaterThan(decimal.NewFromInt(margemMinimaMaxPct)) {
		f.Add("preco.margem_minima_pct", "Margem mínima inválida (use de 0 a 99).")
	}
	if in.Estoque.Regra != "" && in.Estoque.Regra != EstoqueCompartilhado && in.Estoque.Regra != EstoqueReservado {
		f.Add("estoque.regra", "Escolha compartilhado ou reservado.")
	}
	if in.Estoque.ReservaSeguranca < 0 || in.Estoque.ReservaSeguranca > 100000 {
		f.Add("estoque.reserva_seguranca", "Reserva inválida.")
	}
	if err := f.Err(); err != nil {
		return ConfigContaCanal{}, err
	}
	novo := configInterna{TabelaID: in.Preco.TabelaID, AjustePct: ajuste.String(), Arredondar90: in.Preco.Arredondar90, MargemMinimaPct: margem.String(),
		EnviarAutomatico: in.Preco.EnviarAutomatico, Regra: in.Estoque.Regra, Reserva: in.Estoque.ReservaSeguranca, PausarAZero: &in.Estoque.PausarAZero}
	if novo.Regra == "" {
		novo.Regra = EstoqueCompartilhado
	}
	var out ConfigContaCanal
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		ref, _, err := s.confereConta(ctx, tx, id)
		if err != nil {
			return err
		}
		if novo.TabelaID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tabelas_preco WHERE id = $1 AND ativo)`, *novo.TabelaID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return apperr.Invalid(map[string]string{"preco.tabela_id": "Tabela de preço não encontrada."})
			}
		}
		// o jsonb novo substitui as chaves de preço e estoque (inclusive as vazias) e preserva as demais
		if _, err := tx.Exec(ctx, `UPDATE mkt_contas SET config = (config - 'preco_tabela_id' - 'preco_ajuste_pct' - 'preco_arredondar_90' - 'margem_minima_pct' - 'preco_automatico'
			- 'estoque_regra' - 'reserva_estoque' - 'pausar_a_zero') || $2::jsonb, updated_at = now() WHERE id = $1`, ref.ID, mustJSON(novo)); err != nil {
			return err
		}
		if err := s.reavaliarPrecosConta(ctx, tx, ref.ID, novo); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "canal_conta", ref.ID, "config", map[string]any{"preco": in.Preco, "estoque": in.Estoque}); err != nil {
			return err
		}
		out = novo.publica(ref.LojaID)
		return nil
	})
	return out, err
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// ---------- preço ----------

var (
	cem       = decimal.NewFromInt(100)
	noventa   = decimal.RequireFromString("0.90")
	umInteiro = decimal.NewFromInt(1)
)

// arredondar90: sobe o preço até o próximo final ,90 (312,40 vira 312,90; 312,95 vira 313,90).
func arredondar90(p decimal.Decimal) decimal.Decimal {
	base := p.Floor().Add(noventa)
	if base.LessThan(p) {
		base = base.Add(umInteiro)
	}
	return base
}

// precoDoItem lê o preço-base e o custo do produto na loja. O preço vem da tabela escolhida ou, sem escolha, da tabela própria da
// loja da conta (se o produto tem valor nela); sem tabela, ou sem valor nela, da tabela padrão do produto e, por último, do preço de
// venda (serviços). O custo é o da loja da conta.
func precoDoItem(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID, tabela *uuid.UUID) (preco, custo decimal.Decimal, err error) {
	if tabela == nil { // gestaoclick-63
		if tabela, err = itens.TabelaPropriaTx(ctx, tx, loja); err != nil {
			return
		}
	}
	var venda, deTabela, padrao *decimal.Decimal
	if err = tx.QueryRow(ctx, `SELECT i.valor_venda, (SELECT ip.valor FROM item_precos ip WHERE ip.item_id = i.id AND ip.tabela_id = $2),
			(SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id WHERE p.item_id = i.id AND t.ativo ORDER BY t.padrao DESC, t.nome LIMIT 1)
			FROM itens i WHERE i.id = $1`, item, tabela).Scan(&venda, &deTabela, &padrao); err != nil {
		return
	}
	switch {
	case tabela != nil && deTabela != nil && deTabela.IsPositive():
		preco = *deTabela
	case padrao != nil && padrao.IsPositive():
		preco = *padrao
	case venda != nil:
		preco = *venda
	}
	custo, err = movimento.CustoLoja(ctx, tx, loja, item)
	return
}

// ResultadoPreco é o que a regra do canal diz sobre o preço de um anúncio.
type resultadoPreco struct {
	Esperado decimal.Decimal
	Status   string // ok (ainda sem comparar), abaixo_margem, sem_preco
	Motivo   string
}

// calcularPreco aplica a regra do canal ao produto: preço fixo do anúncio, ou preço-base com o ajuste e o arredondamento. A
// margem mínima (sobre o custo do produto) barra o preço que daria prejuízo: o preço não é enviado.
func calcularPreco(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID, cfg configInterna, fixo *decimal.Decimal) (resultadoPreco, error) {
	base, custo, err := precoDoItem(ctx, tx, item, loja, cfg.TabelaID)
	if err != nil {
		return resultadoPreco{}, err
	}
	var preco decimal.Decimal
	if fixo != nil && fixo.IsPositive() {
		preco = *fixo
	} else {
		if !base.IsPositive() {
			return resultadoPreco{Status: PrecoSemPreco, Motivo: "O produto não tem preço de venda."}, nil
		}
		ajuste := num.DecOuZero(orZero(cfg.AjustePct))
		preco = base.Mul(cem.Add(ajuste).Div(cem)).Round(2)
		if cfg.Arredondar90 {
			preco = arredondar90(preco)
		}
	}
	r := resultadoPreco{Esperado: preco, Status: PrecoOK}
	minima := num.DecOuZero(orZero(cfg.MargemMinimaPct))
	if minima.IsPositive() && custo.IsPositive() {
		margem := preco.Sub(custo).Div(preco).Mul(cem)
		if margem.LessThan(minima) {
			r.Status = PrecoAbaixoMargem
			r.Motivo = fmt.Sprintf("Preço de R$ %s recusado: abaixo da margem mínima de %s%% (margem de %s%% sobre o custo).", fmtBR(preco), minima.StringFixed(2), margem.StringFixed(2))
		}
	}
	return r, nil
}

func fmtBR(d decimal.Decimal) string {
	s := d.StringFixed(2)
	return s[:len(s)-3] + "," + s[len(s)-2:]
}

// avaliarPreco grava o estado do preço de um anúncio (esperado e se bate com o do canal). Só vale para anúncio ligado a um
// produto, sem variações e com «enviar preço» ligado; nos outros casos o estado fica vazio (o preço não é gerido).
func (s *Service) avaliarPreco(ctx context.Context, tx pgx.Tx, anuncio uuid.UUID, cfg configInterna) (status string, err error) {
	var item *uuid.UUID
	var fixo, canal *decimal.Decimal
	var envia bool
	var variacoes int
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT a.item_id, a.preco_fixo, a.preco_canal, a.envia_preco, (SELECT count(*) FROM mkt_variacoes v WHERE v.anuncio_id = a.id), c.loja_id
		FROM mkt_anuncios a JOIN mkt_contas c ON c.id = a.conta_id WHERE a.id = $1`, anuncio).Scan(&item, &fixo, &canal, &envia, &variacoes, &loja); err != nil {
		return "", err
	}
	if item == nil || !envia || variacoes > 0 {
		_, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET preco_esperado = NULL, preco_status = '', preco_motivo = '' WHERE id = $1`, anuncio)
		return "", err
	}
	r, err := calcularPreco(ctx, tx, *item, loja, cfg, fixo)
	if err != nil {
		return "", err
	}
	status = r.Status
	if status == PrecoOK && canal != nil && !canal.Equal(r.Esperado) {
		status, r.Motivo = PrecoDivergente, fmt.Sprintf("O canal está com R$ %s; a regra calcula R$ %s.", fmtBR(*canal), fmtBR(r.Esperado))
	}
	var esperado *decimal.Decimal
	if r.Esperado.IsPositive() {
		esperado = &r.Esperado
	}
	_, err = tx.Exec(ctx, `UPDATE mkt_anuncios SET preco_esperado = $2, preco_status = $3, preco_motivo = $4 WHERE id = $1`, anuncio, esperado, status, r.Motivo)
	return status, err
}

// reavaliarPrecosConta refaz o estado do preço de todos os anúncios da conta (a regra mudou).
func (s *Service) reavaliarPrecosConta(ctx context.Context, tx pgx.Tx, conta uuid.UUID, cfg configInterna) error {
	rows, err := tx.Query(ctx, `SELECT id FROM mkt_anuncios WHERE conta_id = $1 AND item_id IS NOT NULL`, conta)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := s.avaliarPreco(ctx, tx, id, cfg); err != nil {
			return err
		}
	}
	return nil
}

// ---------- estoque ----------

// saldoDisponivel é o DISPONÍVEL do produto na loja (OE-32: saldo − reservas; sem reserva é o próprio saldo): o do cadastro; no kit (composição), quantos kits os componentes formam
// (mínimo entre os componentes, como a baixa de um kit; kit com estoque próprio usa o próprio saldo). Produto que não movimenta estoque devolve ok=false: não se envia.
func saldoDisponivel(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID) (saldo decimal.Decimal, ok bool, err error) {
	var movimenta, kit bool
	if err = tx.QueryRow(ctx, `SELECT movimenta_estoque, possui_composicao AND NOT estoque_proprio_kit FROM itens WHERE id = $1`, item).Scan(&movimenta, &kit); err != nil {
		return
	}
	if !movimenta {
		return decimal.Zero, false, nil
	}
	if kit {
		var min *decimal.Decimal
		if err = tx.QueryRow(ctx, `SELECT min(floor((coalesce(il.atual, 0) - `+reserva.SQLReservado("c.componente_id", "$2::uuid")+`) / c.quantidade)) FROM item_componentes c
			LEFT JOIN item_lojas il ON il.item_id = c.componente_id AND il.loja_id = $2 WHERE c.item_id = $1`, item, loja).Scan(&min); err != nil {
			return
		}
		if min != nil {
			return *min, true, nil
		}
	}
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2), 0) - `+reserva.SQLReservado("$1::uuid", "$2::uuid"), item, loja).Scan(&saldo)
	return saldo, true, err
}

// quantidadeParaCanal aplica a regra de estoque da conta ao saldo: sem frações, nunca negativa, menos a reserva de segurança;
// na regra «reservado», a quantidade fixa do anúncio limitada ao que há.
func quantidadeParaCanal(saldo decimal.Decimal, cfg configInterna, fixa *int) int {
	disp := int(max(saldo.Floor().IntPart()-int64(cfg.Reserva), 0))
	if cfg.Regra == EstoqueReservado && fixa != nil {
		return min(*fixa, disp)
	}
	return disp
}
