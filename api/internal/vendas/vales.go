package vendas

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/token"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/pontos"
	"nitrous/api/internal/platform/texto"
)

// ---------- Vale-compra: código + saldo. Nasce na devolução ou é avulso; paga a venda (forma "vale") ----------

const (
	permValeVer    = "vendas.vales.ver"
	permValeCriar  = "vendas.vales.criar"
	permValeEditar = "vendas.vales.editar"
	// quem vende precisa consultar o vale que o cliente apresenta
	permValeConsultar = "vendas.vales.ver|vendas.vendas.criar|vendas.vendas.editar"
)

// alfabeto sem 0/O/1/I para o código ser fácil de ditar
const alfabetoVale = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

type ValeMovimento struct {
	ID           uuid.UUID  `json:"id"`
	Tipo         string     `json:"tipo" enum:"credito,uso,estorno_uso,cancelamento"`
	Valor        string     `json:"valor"`
	SaldoApos    string     `json:"saldo_apos"`
	PedidoID     *uuid.UUID `json:"pedido_id"`
	PedidoNumero *int64     `json:"pedido_numero" doc:"Número da venda em que o vale foi usado"`
	DevolucaoID  *uuid.UUID `json:"devolucao_id"`
	Observacao   string     `json:"observacao"`
	AtorNome     string     `json:"ator_nome"`
	CriadoEm     time.Time  `json:"criado_em"`
}

type ValeCompra struct {
	ID              uuid.UUID       `json:"id"`
	Codigo          string          `json:"codigo"`
	ClienteID       *uuid.UUID      `json:"cliente_id" doc:"Vazio: qualquer pessoa pode usar"`
	ClienteNome     string          `json:"cliente_nome"`
	ValorInicial    string          `json:"valor_inicial"`
	Saldo           string          `json:"saldo"`
	Origem          string          `json:"origem" enum:"avulso,devolucao,fidelidade"`
	Situacao        string          `json:"situacao" enum:"ativo,usado,cancelado,vencido" doc:"ativo = com saldo; usado = saldo zerado; cancelado = não pode mais ser usado; vencido = validade expirada com saldo (não paga venda até ser prorrogado; o saldo é mantido)"`
	Validade        *string         `json:"validade" doc:"Último dia em que o vale pode pagar uma venda (AAAA-MM-DD). Vazio: sem validade"`
	Observacao      string          `json:"observacao"`
	DevolucaoID     *uuid.UUID      `json:"devolucao_id" doc:"Devolução que gerou o vale"`
	DevolucaoCodigo *int64          `json:"devolucao_codigo"`
	Movimentos      []ValeMovimento `json:"movimentos" doc:"Apenas na consulta de um vale"`
	CriadoPor       string          `json:"criado_por"`
	CriadoEm        time.Time       `json:"criado_em"`
}

type ValeCompraInput struct {
	ClienteID  *uuid.UUID `json:"cliente_id,omitempty" required:"false" doc:"Vazio: válido para qualquer pessoa"`
	Valor      string     `json:"valor" doc:"Valor do vale, em reais"`
	Observacao string     `json:"observacao,omitempty" required:"false" maxLength:"200"`
	Validade   string     `json:"validade,omitempty" required:"false" doc:"Último dia de uso (AAAA-MM-DD, hoje ou depois). Vazio: o prazo padrão de Configurações de vendas (sem prazo padrão, o vale não vence)"`
}

type ProrrogarValeInput struct {
	Validade string `json:"validade" doc:"Nova validade (AAAA-MM-DD), depois de hoje"`
}

type FiltroVales struct {
	Q         string `query:"q" doc:"Código ou cliente"`
	ClienteID string `query:"cliente_id"`
	Situacao  string `query:"situacao" enum:"ativo,usado,cancelado,vencido," doc:"Vazio: todos"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" minimum:"1" maximum:"200"`
}

type PaginaVales struct {
	Items      []ValeCompra `json:"items"`
	Total      int          `json:"total"`
	SaldoTotal string       `json:"saldo_total" doc:"Soma do saldo dos vales ativos filtrados"`
	Page       int          `json:"page"`
	PerPage    int          `json:"per_page"`
}

func novoCodigoVale(ctx context.Context, tx pgx.Tx) (string, error) {
	for tentativa := 0; tentativa < 20; tentativa++ {
		codigo := "VC-" + token.Codigo(8, alfabetoVale)
		var existe bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vales_compra WHERE codigo = $1)`, codigo).Scan(&existe); err != nil {
			return "", err
		}
		if !existe {
			return codigo, nil
		}
	}
	return "", fmt.Errorf("não foi possível gerar um código de vale único")
}

func normalizaCodigoVale(c string) string { return strings.ToUpper(strings.TrimSpace(c)) }

func situacaoVale(ativo bool, saldo decimal.Decimal, validade *time.Time) string {
	switch {
	case !ativo:
		return "cancelado"
	case saldo.IsZero():
		return "usado"
	case ValeVencido(validade):
		return "vencido"
	}
	return "ativo"
}

// ValeVencido diz se a validade (coluna date) já passou no dia de hoje em Brasília. Sem validade, nunca vence.
// Exportada para o portal do cliente mostrar o vale vencido com a mesma regra da venda.
func ValeVencido(validade *time.Time) bool { return validade != nil && validade.Before(br.HojeData()) }

func validadeTexto(validade *time.Time) *string {
	if validade == nil {
		return nil
	}
	t := validade.Format(br.LayoutData)
	return &t
}

// msgValeVencido é a mensagem de quem tenta pagar com um vale que passou da validade.
func msgValeVencido(codigo string, validade time.Time) string {
	return "O vale " + codigo + " venceu em " + br.DataBRDe(validade) + "."
}

// validadePadraoVale é o prazo padrão de Configurações de vendas aplicado a hoje (nil: a empresa não usa validade).
func validadePadraoVale(ctx context.Context, tx pgx.Tx) (*time.Time, error) {
	c, err := lerConfig(ctx, tx)
	if err != nil || c.ValeValidadeDias <= 0 {
		return nil, err
	}
	t := br.HojeData().AddDate(0, 0, c.ValeValidadeDias)
	return &t, nil
}

const valeCols = `v.id, v.codigo, v.cliente_id, coalesce(c.razao_social, c.nome, ''), v.valor_inicial, v.saldo, v.origem, v.ativo, v.validade, coalesce(v.observacao,''),
	d.id, d.codigo, coalesce((SELECT u.nome FROM users u WHERE u.id = v.created_by), ''), v.created_at`
const valeFrom = ` FROM vales_compra v LEFT JOIN pessoas c ON c.id = v.cliente_id
	LEFT JOIN devolucoes d ON d.vale_id = v.id`

func scanVale(r pgx.Row) (ValeCompra, error) {
	var v ValeCompra
	var ini, saldo decimal.Decimal
	var ativo bool
	var validade *time.Time
	err := r.Scan(&v.ID, &v.Codigo, &v.ClienteID, &v.ClienteNome, &ini, &saldo, &v.Origem, &ativo, &validade, &v.Observacao, &v.DevolucaoID, &v.DevolucaoCodigo, &v.CriadoPor, &v.CriadoEm)
	v.ValorInicial, v.Saldo, v.Situacao, v.Validade, v.Movimentos = num.S2(ini), num.S2(saldo), situacaoVale(ativo, saldo, validade), validadeTexto(validade), []ValeMovimento{}
	return v, err
}

func obterVale(ctx context.Context, tx pgx.Tx, where string, arg any) (ValeCompra, error) {
	// x:ok sql: where é literal passado pelos chamadores do pacote (constantes); arg em $1
	v, err := scanVale(tx.QueryRow(ctx, `SELECT `+valeCols+valeFrom+` WHERE `+where, arg))
	if err == pgx.ErrNoRows {
		return v, apperr.NotFound("Vale-compra")
	}
	if err != nil {
		return v, err
	}
	rows, err := tx.Query(ctx, `SELECT m.id, m.tipo, m.valor, m.saldo_apos, m.pedido_id, p.numero_venda, m.devolucao_id, coalesce(m.observacao,''), coalesce(m.ator_nome,''), m.created_at
		FROM vale_movimentos m LEFT JOIN pedidos p ON p.id = m.pedido_id WHERE m.vale_id = $1 ORDER BY m.created_at, m.id`, v.ID)
	if err != nil {
		return v, err
	}
	v.Movimentos, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ValeMovimento, error) {
		var m ValeMovimento
		var val, saldo decimal.Decimal
		err := r.Scan(&m.ID, &m.Tipo, &val, &saldo, &m.PedidoID, &m.PedidoNumero, &m.DevolucaoID, &m.Observacao, &m.AtorNome, &m.CriadoEm)
		m.Valor, m.SaldoApos = num.S2(val), num.S2(saldo)
		return m, err
	})
	return v, err
}

func movVale(ctx context.Context, tx pgx.Tx, vale uuid.UUID, tipo string, v, saldoApos decimal.Decimal, pedido, devolucao *uuid.UUID, obs string) error {
	_, err := tx.Exec(ctx, `INSERT INTO vale_movimentos (id, tenant_id, vale_id, tipo, valor, saldo_apos, pedido_id, devolucao_id, observacao, ator_nome)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9)`,
		uuid.Must(uuid.NewV7()), vale, tipo, v.Round(2), saldoApos.Round(2), pedido, devolucao, num.Nz(obs), num.Nz(authctx.Atual(ctx).Nome))
	return err
}

// criarVale grava o vale com o crédito inicial. A devolução, quando há, já precisa existir.
// Sem validade informada, vale o prazo padrão de Configurações de vendas (VALE-03); sem prazo padrão, o vale não vence.
func criarVale(ctx context.Context, tx pgx.Tx, cliente *uuid.UUID, valor decimal.Decimal, origem string, devolucao *uuid.UUID, obs string, validade *time.Time) (uuid.UUID, string, error) {
	if err := acesso.ConferirMedidas(ctx, tx, authctx.Atual(ctx).LojaID, uuid.Nil, acesso.Valor("vendas.vale_valor_max", valor)); err != nil {
		return uuid.Nil, "", err
	}
	if validade == nil {
		var err error
		if validade, err = validadePadraoVale(ctx, tx); err != nil {
			return uuid.Nil, "", err
		}
	}
	codigo, err := novoCodigoVale(ctx, tx)
	if err != nil {
		return uuid.Nil, "", err
	}
	busca := codigo
	if cliente != nil {
		var nome string
		if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome) FROM pessoas WHERE id = $1`, *cliente).Scan(&nome); err != nil {
			return uuid.Nil, "", err
		}
		busca += " " + nome
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO vales_compra (id, tenant_id, codigo, cliente_id, valor_inicial, saldo, origem, observacao, busca, created_by, validade)
		VALUES ($1, app_tenant(), $2, $3, $4, $4, $5, $6, $7, $8, $9)`,
		id, codigo, cliente, valor.Round(2), origem, num.Nz(obs), br.Normalize(busca), authctx.Atual(ctx).AtorID(), validade); err != nil {
		return uuid.Nil, "", err
	}
	if err := movVale(ctx, tx, id, "credito", valor, valor, nil, devolucao, obs); err != nil {
		return uuid.Nil, "", err
	}
	return id, codigo, nil
}

// ---------- Uso do vale como forma de pagamento ----------

// resolverVales confere os vales das parcelas da venda (forma da modalidade "vale") e preenche parc.vale.
// A conferência de saldo aqui só dá a mensagem por campo; quem garante o saldo é aplicarVales, de forma atômica.
func resolverVales(ctx context.Context, tx pgx.Tx, f apperr.Fields, etapa string, cliente *uuid.UUID, ps []parc, pedido uuid.UUID, cobrar bool) error {
	atuais, err := usosAtuaisVales(ctx, tx, pedido)
	if err != nil {
		return err
	}
	formas := []uuid.UUID{}
	for _, p := range ps {
		if p.forma != nil {
			formas = append(formas, *p.forma)
		}
	}
	tipos := map[uuid.UUID]string{}
	if len(formas) > 0 {
		rows, err := tx.Query(ctx, `SELECT id, tipo FROM formas_pagamento WHERE id = ANY($1)`, formas)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var t string
			if err := rows.Scan(&id, &t); err != nil {
				rows.Close()
				return err
			}
			tipos[id] = t
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	precisa := map[uuid.UUID]decimal.Decimal{}
	type vencido struct {
		campo, codigo string
		validade      time.Time
	}
	vencidos := map[uuid.UUID]vencido{}
	ordem := []uuid.UUID{}
	for i := range ps {
		p := &ps[i]
		ehVale := p.forma != nil && tipos[*p.forma] == "vale"
		codigo := normalizaCodigoVale(p.valeCodigo)
		campo := p.valeCampo
		if campo == "" {
			campo = "parcelas"
		}
		if !texto.Cabe(f, campo, codigo, texto.MaxCodigoVale, "O código do vale") {
			continue
		}
		switch {
		case !ehVale && codigo != "":
			f.Add(campo, "O código do vale é aceito apenas na forma de pagamento Vale-compra.")
			continue
		case !ehVale:
			continue
		case etapa != Venda:
			f.Add(campo, "O vale-compra pode pagar apenas uma venda, não um orçamento.")
			continue
		case codigo == "":
			f.Add(campo, "Informe o código do vale-compra.")
			continue
		}
		var id uuid.UUID
		var ativo bool
		var saldo decimal.Decimal
		var dono *uuid.UUID
		var validade *time.Time
		err := tx.QueryRow(ctx, `SELECT id, ativo, saldo, cliente_id, validade FROM vales_compra WHERE codigo = $1`, codigo).Scan(&id, &ativo, &saldo, &dono, &validade)
		if err == pgx.ErrNoRows {
			f.Add(campo, "Vale-compra "+codigo+" não encontrado.")
			continue
		}
		if err != nil {
			return err
		}
		if !ativo {
			f.Add(campo, "O vale-compra "+codigo+" está cancelado.")
			continue
		}
		if dono != nil && (cliente == nil || *cliente != *dono) {
			f.Add(campo, "O vale-compra "+codigo+" é de outro cliente.")
			continue
		}
		p.vale = &id
		precisa[id] = precisa[id].Add(p.valor)
		if ValeVencido(validade) {
			if _, visto := vencidos[id]; !visto {
				vencidos[id] = vencido{campo, codigo, *validade}
				ordem = append(ordem, id)
			}
			continue // a recusa por validade vem antes da de saldo (abaixo)
		}
		if cobrar && precisa[id].Sub(atuais[id]).GreaterThan(saldo) {
			f.Add(campo, fmt.Sprintf("O vale-compra %s tem saldo de %s, inferior ao valor informado.", codigo, br.Reais(saldo)))
		}
	}
	// VALE-03: o vale vencido não paga mais nada. O que ele já pagou nesta venda antes de vencer continua valendo (editar a venda
	// sem aumentar o uso do vale não é recusado).
	for _, id := range ordem {
		if v := vencidos[id]; precisa[id].GreaterThan(atuais[id]) {
			f.Add(v.campo, msgValeVencido(v.codigo, v.validade))
		}
	}
	return nil
}

// usosAtuaisVales consulta o débito líquido do pedido, descontando os estornos anteriores.
func usosAtuaisVales(ctx context.Context, tx pgx.Tx, pedido uuid.UUID) (map[uuid.UUID]decimal.Decimal, error) {
	atuais := map[uuid.UUID]decimal.Decimal{}
	rows, err := tx.Query(ctx, `SELECT vale_id, coalesce(sum(CASE tipo WHEN 'uso' THEN valor ELSE -valor END), 0)
		FROM vale_movimentos WHERE pedido_id = $1 AND tipo IN ('uso','estorno_uso') GROUP BY vale_id`, pedido)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		var v decimal.Decimal
		if err := rows.Scan(&id, &v); err != nil {
			rows.Close()
			return nil, err
		}
		if v.IsPositive() {
			atuais[id] = v
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return atuais, nil
}

// aplicarVales gasta ou devolve somente a diferença sobre o uso atual. Sem heurística (OE-22c): decide só pelos usos estruturados
// (parcelas com vale_id e vale_movimentos.tipo), nunca por nome de situação nem por texto.
// O UPDATE condicional impede que usos simultâneos ultrapassem o saldo.
func aplicarVales(ctx context.Context, tx pgx.Tx, pedido uuid.UUID, numero int64, novos map[uuid.UUID]decimal.Decimal) error {
	atuais, err := usosAtuaisVales(ctx, tx, pedido)
	if err != nil {
		return err
	}
	ids := []uuid.UUID{}
	vistos := map[uuid.UUID]bool{}
	for id := range atuais {
		vistos[id] = true
		ids = append(ids, id)
	}
	for id := range novos {
		if !vistos[id] {
			ids = append(ids, id)
		}
	}
	// ordem fixa evita impasse entre vendas que usam os mesmos vales
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	for _, id := range ids {
		diff := novos[id].Sub(atuais[id]).Round(2)
		switch {
		case diff.IsPositive():
			var saldo decimal.Decimal
			var codigo string
			err := tx.QueryRow(ctx, `UPDATE vales_compra SET saldo = saldo - $2 WHERE id = $1 AND ativo AND saldo >= $2 AND (validade IS NULL OR validade >= $3)
				RETURNING saldo, codigo`, id, diff, br.HojeData()).Scan(&saldo, &codigo)
			if err == pgx.ErrNoRows {
				var atual decimal.Decimal
				var cod string
				var ativo bool
				// vale que sumiu segue como «cancelado» (ativo = false), como antes; erro de banco volta (ROB-51)
				var validade *time.Time
				if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT saldo, codigo, ativo, validade FROM vales_compra WHERE id = $1`, id), &atual, &cod, &ativo, &validade); err != nil {
					return err
				}
				if !ativo {
					return apperr.Conflict(fmt.Sprintf("O vale-compra %s está cancelado.", cod))
				}
				if ValeVencido(validade) {
					return apperr.Conflict(msgValeVencido(cod, *validade))
				}
				return apperr.Conflict(fmt.Sprintf("Saldo insuficiente no vale-compra %s: restam %s.", cod, br.Reais(atual)))
			}
			if err != nil {
				return err
			}
			if err := movVale(ctx, tx, id, "uso", diff, saldo, &pedido, nil, fmt.Sprintf("Venda nº %d", numero)); err != nil {
				return err
			}
		case diff.IsNegative():
			var saldo decimal.Decimal
			if err := tx.QueryRow(ctx, `UPDATE vales_compra SET saldo = saldo + $2 WHERE id = $1 RETURNING saldo`, id, diff.Neg()).Scan(&saldo); err != nil {
				return err
			}
			if err := movVale(ctx, tx, id, "estorno_uso", diff.Neg(), saldo, &pedido, nil, fmt.Sprintf("Venda nº %d alterada ou excluída", numero)); err != nil {
				return err
			}
		}
	}
	return nil
}

// usosDeVales soma o valor das parcelas pagas com vale, por vale.
func usosDeVales(ps []parc) map[uuid.UUID]decimal.Decimal {
	out := map[uuid.UUID]decimal.Decimal{}
	for _, p := range ps {
		if p.vale != nil {
			out[*p.vale] = out[*p.vale].Add(p.valor)
		}
	}
	return out
}

// ---------- Serviço ----------

func (s *Service) ListarVales(ctx context.Context, fl FiltroVales) (PaginaVales, error) {
	if err := perms.Require(ctx, permValeVer); err != nil {
		return PaginaVales{}, err
	}
	jan := s.db.Janela(ctx, fl.Page, fl.PerPage, 200)
	page, per := jan.Page, jan.Per
	out := PaginaVales{Items: []ValeCompra{}, Page: page, PerPage: per, SaldoTotal: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cs := db.NovasCondicoes("true")
		f := apperr.Fields{}
		if id, ok := db.IDFiltro(f, "cliente_id", fl.ClienteID); ok {
			cs.Add("v.cliente_id = ?", id)
		}
		db.OpcaoFiltro(f, "situacao", fl.Situacao, "ativo", "usado", "cancelado", "vencido")
		if err := f.Err(); err != nil {
			return err
		}
		switch fl.Situacao {
		case "ativo":
			cs.Add("v.ativo AND v.saldo > 0 AND (v.validade IS NULL OR v.validade >= ?)", br.HojeData())
		case "vencido":
			cs.Add("v.ativo AND v.saldo > 0 AND v.validade < ?", br.HojeData())
		case "usado":
			cs.Raw("v.ativo AND v.saldo = 0")
		case "cancelado":
			cs.Raw("NOT v.ativo")
		}
		termos := busca.Termos(fl.Q)
		fuzzy, err := busca.Sonda(ctx, tx, "vales_compra", "busca", termos) // achou pouco: soma os parecidos (erro de digitação)
		if err != nil {
			return err
		}
		if c, a := busca.Todas("v.busca", termos, fuzzy, false, cs.Args); c != "" {
			cs.Onde, cs.Args = append(cs.Onde, c), a
		}
		cond := strings.Join(cs.Onde, " AND ")
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum(v.saldo) FILTER (WHERE v.ativo), 0) FROM vales_compra v WHERE `+cond, cs.Args...).Scan(&out.Total, &saldo); err != nil {
			return err
		}
		out.SaldoTotal = num.S2(saldo)
		ordemExatos, argsSel := "", cs.Args
		if fuzzy {
			var c string
			c, argsSel = busca.Todas("v.busca", termos, false, false, append([]any(nil), cs.Args...))
			ordemExatos = "(CASE WHEN " + c + " THEN 0 ELSE 1 END), "
		}
		// x:ok sql: ordemExatos é CASE de busca.Todas (termos em $n); cond com $n; janela por inteiros
		rows, err := tx.Query(ctx, `SELECT `+valeCols+valeFrom+` WHERE `+cond+fmt.Sprintf(` ORDER BY %sv.created_at DESC, v.id`, ordemExatos)+jan.SQL(), argsSel...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ValeCompra, error) { return scanVale(r) })
		return err
	})
	return out, err
}

func (s *Service) ObterVale(ctx context.Context, id uuid.UUID) (ValeCompra, error) {
	if err := perms.Require(ctx, permValeVer); err != nil {
		return ValeCompra{}, err
	}
	var v ValeCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { v, err = obterVale(ctx, tx, "v.id = $1", id); return })
	return v, err
}

// ConsultarVale acha o vale pelo código (o que o cliente apresenta na venda).
func (s *Service) ConsultarVale(ctx context.Context, codigo string) (ValeCompra, error) {
	if err := perms.Require(ctx, permValeConsultar); err != nil {
		return ValeCompra{}, err
	}
	var v ValeCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		v, err = obterVale(ctx, tx, "v.codigo = $1", normalizaCodigoVale(codigo))
		return
	})
	return v, err
}

// CriarVale emite um vale avulso, para um cliente ou para qualquer pessoa.
func (s *Service) CriarVale(ctx context.Context, in ValeCompraInput) (ValeCompra, error) {
	if err := perms.Require(ctx, permValeCriar); err != nil {
		return ValeCompra{}, err
	}
	f := apperr.Fields{}
	valor := num.MoedaPositiva(f, "valor", in.Valor)
	var validade *time.Time
	if strings.TrimSpace(in.Validade) != "" {
		if t, ok := br.ParseData(f, "validade", strings.TrimSpace(in.Validade)); ok {
			if t.Before(br.HojeData()) {
				f.Add("validade", "A validade não pode ser anterior a hoje.")
			}
			validade = &t
		}
	}
	if err := f.Err(); err != nil {
		return ValeCompra{}, err
	}
	var out ValeCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.ClienteID != nil {
			if err := confere(ctx, tx, f, "cliente_id", "clientes", *in.ClienteID); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		id, codigo, err := criarVale(ctx, tx, in.ClienteID, valor, "avulso", nil, in.Observacao, validade)
		if err != nil {
			return err
		}
		if out, err = obterVale(ctx, tx, "v.id = $1", id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "vale_compra", id, "criado", map[string]any{"codigo": codigo, "valor": num.S2(valor), "cliente_id": in.ClienteID, "validade": out.Validade})
	})
	return out, err
}

// CancelarVale zera o saldo e impede novos usos (o histórico fica).
func (s *Service) CancelarVale(ctx context.Context, id uuid.UUID) (ValeCompra, error) {
	if err := perms.Require(ctx, permValeEditar); err != nil {
		return ValeCompra{}, err
	}
	var out ValeCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var saldo, inicial decimal.Decimal
		var ativo bool
		var origem string
		if err := tx.QueryRow(ctx, `SELECT saldo, ativo, origem, valor_inicial FROM vales_compra WHERE id = $1 FOR UPDATE`, id).Scan(&saldo, &ativo, &origem, &inicial); err == pgx.ErrNoRows {
			return apperr.NotFound("Vale-compra")
		} else if err != nil {
			return err
		}
		if !ativo {
			return apperr.Conflict("Este vale-compra já está cancelado.")
		}
		if saldo.IsPositive() {
			if err := movVale(ctx, tx, id, "cancelamento", saldo, decimal.Zero, nil, nil, "Vale cancelado"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE vales_compra SET ativo = false, saldo = 0 WHERE id = $1`, id); err != nil {
			return err
		}
		// FID-01: vale de fidelidade cancelado sem uso devolve os pontos (usado, mesmo em parte, os pontos já valeram)
		if origem == "fidelidade" && saldo.Equal(inicial) {
			if err := pontos.ReverterResgate(ctx, tx, id, authctx.Atual(ctx).Nome); err != nil {
				return err
			}
		}
		if err := audit.Log(ctx, tx, "vale_compra", id, "cancelado", map[string]any{"saldo_perdido": num.S2(saldo)}); err != nil {
			return err
		}
		var err error
		out, err = obterVale(ctx, tx, "v.id = $1", id)
		return err
	})
	return out, err
}

// ProrrogarVale empurra a validade do vale para uma data depois de hoje (VALE-03). Serve ao vale vencido, que volta a pagar
// vendas com o mesmo saldo, e ao que ainda vai vencer (aí a data nova precisa ser depois da atual: prorrogar não encurta).
// Vale sem validade não vence, então não há o que prorrogar; cancelado ou já usado não muda. A data antiga e a nova vão à auditoria.
func (s *Service) ProrrogarVale(ctx context.Context, id uuid.UUID, in ProrrogarValeInput) (ValeCompra, error) {
	if err := perms.Require(ctx, permValeEditar); err != nil {
		return ValeCompra{}, err
	}
	f := apperr.Fields{}
	nova, ok := br.ParseData(f, "validade", strings.TrimSpace(in.Validade))
	if ok && !nova.After(br.HojeData()) {
		f.Add("validade", "A nova validade deve ser posterior a hoje.")
	}
	if err := f.Err(); err != nil {
		return ValeCompra{}, err
	}
	var out ValeCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var saldo decimal.Decimal
		var ativo bool
		var antiga *time.Time
		if err := tx.QueryRow(ctx, `SELECT saldo, ativo, validade FROM vales_compra WHERE id = $1 FOR UPDATE`, id).Scan(&saldo, &ativo, &antiga); err == pgx.ErrNoRows {
			return apperr.NotFound("Vale-compra")
		} else if err != nil {
			return err
		}
		switch situacaoVale(ativo, saldo, antiga) {
		case "cancelado":
			return apperr.Conflict("Este vale-compra está cancelado: não é possível prorrogar.")
		case "usado":
			return apperr.Conflict("Este vale-compra já foi usado integralmente:  não há saldo para prorrogar.")
		}
		if antiga == nil {
			return apperr.Conflict("Este vale-compra não vence: não há validade para prorrogar.")
		}
		if !ValeVencido(antiga) && !nova.After(*antiga) {
			f.Add("validade", "A nova validade deve ser posterior à atual ("+br.DataBRDe(*antiga)+").")
			return f.Err()
		}
		if _, err := tx.Exec(ctx, `UPDATE vales_compra SET validade = $2 WHERE id = $1`, id, nova); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "vale_compra", id, "prorrogado", map[string]any{"validade_antiga": validadeTexto(antiga), "validade_nova": nova.Format(br.LayoutData)}); err != nil {
			return err
		}
		var err error
		out, err = obterVale(ctx, tx, "v.id = $1", id)
		return err
	})
	return out, err
}
