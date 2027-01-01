package rotas

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// Metas e ranking (CRM de campo, fase 2). A meta de valor é a de Vendas › Metas (metas_venda); positivação, mix, clientes novos e os
// bônus ficam em metas_campo. O realizado usa a mesma regra do widget de metas do Painel (vendas que lançam financeiro, menos
// devoluções concluídas) e a comissão vem do relatório V-06 (vendas.ComissoesTx): nada é recalculado à parte.

const permComissoesVer = "vendas.comissoes.ver"

var cem = decimal.NewFromInt(100)

type estatVend struct {
	vendas                            decimal.Decimal
	carteira, positivados, mix, novos int
}

// estatisticas calcula, por vendedor, o que vendeu entre ini e fim e a carteira (positivados, mix e clientes novos no mesmo período).
func estatisticas(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, ini, fim time.Time, lojas []uuid.UUID, restrito bool) (map[uuid.UUID]estatVend, error) {
	out := map[uuid.UUID]estatVend{}
	if len(ids) == 0 {
		return out, nil
	}
	const vendaOK = vendas.CondicaoVendaContaMetaSQL + ` AND p.data_venda BETWEEN $2::date AND $3::date AND (NOT $4::boolean OR p.loja_id = ANY($5))`
	rows, err := tx.Query(ctx, `SELECT v.id,
			(SELECT coalesce(sum(p.total), 0) FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id WHERE p.vendedor_id = v.id AND `+vendaOK+`)::text,
			(SELECT coalesce(sum(d.valor), 0) FROM devolucoes d JOIN pedidos p ON p.id = d.pedido_id WHERE p.vendedor_id = v.id AND `+vendas.CondicaoDevolucaoConcluidaSQL+`
				AND d.created_at::date BETWEEN $2::date AND $3::date AND (NOT $4::boolean OR p.loja_id = ANY($5)))::text,
			(SELECT count(*) FROM pessoas c WHERE c.vendedor_id = v.id AND c.papel = 'cliente' AND c.deleted_at IS NULL AND c.ativo)::int,
			(SELECT count(DISTINCT p.cliente_id) FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id JOIN pessoas c ON c.id = p.cliente_id
				WHERE p.vendedor_id = v.id AND c.vendedor_id = v.id AND c.papel = 'cliente' AND c.deleted_at IS NULL AND c.ativo AND `+vendaOK+`)::int,
			(SELECT count(DISTINCT coalesce(i.grupo_id, pai.grupo_id)) FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id JOIN pedido_itens pi ON pi.pedido_id = p.id
				JOIN itens i ON i.id = pi.item_id LEFT JOIN itens pai ON pai.id = i.pai_id WHERE p.vendedor_id = v.id AND coalesce(i.grupo_id, pai.grupo_id) IS NOT NULL AND `+vendaOK+`)::int,
			(SELECT count(*) FROM pessoas c WHERE c.vendedor_id = v.id AND c.papel = 'cliente' AND c.deleted_at IS NULL
				AND (c.created_at AT TIME ZONE 'America/Sao_Paulo')::date BETWEEN $2::date AND $3::date)::int
		FROM unnest($1::uuid[]) v(id)`, ids, ini, fim, restrito, lojas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var v, dv string
		var e estatVend
		if err := rows.Scan(&id, &v, &dv, &e.carteira, &e.positivados, &e.mix, &e.novos); err != nil {
			return nil, err
		}
		e.vendas = num.DecOuZero(v).Sub(num.DecOuZero(dv))
		out[id] = e
	}
	return out, rows.Err()
}

func pctDe(real, meta decimal.Decimal) int {
	if meta.Sign() <= 0 {
		return 0
	}
	return int(real.Mul(cem).Div(meta).Round(0).IntPart())
}

func situacaoMeta(real, meta decimal.Decimal, esperadoPct int) string {
	switch {
	case meta.Sign() <= 0:
		return "sem_meta"
	case real.GreaterThanOrEqual(meta):
		return "atingida"
	case real.Mul(cem).GreaterThanOrEqual(meta.Mul(decimal.NewFromInt(int64(esperadoPct)))):
		return "no_ritmo"
	}
	return "abaixo"
}

type metaDefinida struct {
	valor                   decimal.Decimal
	temValor                bool
	positivacao, mix, novos *int
	bonusMix, bonusMeta     decimal.Decimal
	comissaoPct             decimal.Decimal
	id                      uuid.UUID
	nome                    string
}

type comissaoMes struct{ comissao, base decimal.Decimal }

// comissoesDoMes lê a comissão do mês no relatório V-06: a de todos com «ver comissões de todos»; a do próprio vendedor sempre
// (decisão do Rafael, 02/12/2026: o vendedor vê a própria comissão prevista), mesmo sem a permissão do relatório.
func comissoesDoMes(ctx context.Context, tx pgx.Tx, ini, ate time.Time, gestor bool, own *uuid.UUID) (map[uuid.UUID]comissaoMes, bool, error) {
	out := map[uuid.UUID]comissaoMes{}
	ler := func(c context.Context, vend string) error {
		r, err := vendas.ComissoesTx(c, tx, vendas.FiltroComissoes{De: fmtData(ini), Ate: fmtData(ate), VendedorID: vend, LojaID: "todas"})
		if err != nil {
			return err
		}
		for _, v := range r.Vendedores {
			out[v.VendedorID] = comissaoMes{num.DecOuZero(v.Comissao), num.DecOuZero(v.Base)}
		}
		return nil
	}
	if gestor && perms.Has(ctx, "vendas.comissoes.todos") {
		return out, true, ler(ctx, "")
	}
	if own == nil {
		return out, false, nil
	}
	p := authctx.Atual(ctx)
	if !perms.Has(ctx, permComissoesVer) && !perms.Has(ctx, "vendas.comissoes.todos") {
		p.Perms = append(append([]string{}, p.Perms...), permComissoesVer)
	}
	if p.UserID == uuid.Nil {
		p.UserID = p.LojasDe // chave de API ou MCP: vale o usuário que a criou, como nas lojas
	}
	err := ler(authctx.With(ctx, p), own.String())
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindForbidden {
		return out, false, nil // conta sem funcionário ligado: sem comissão para mostrar
	}
	return out, true, err
}

func (s *Service) metasRanking(ctx context.Context, tx pgx.Tx, mes time.Time) (MetasRanking, error) {
	hojeT := dataDe(br.DataEm(s.agora()))
	fim := br.FimMes(mes)
	ate := fim
	if hojeT.Before(ate) {
		ate = hojeT
	}
	passados := fim.Day()
	switch {
	case mes.After(hojeT):
		passados, ate = 0, mes
	case mes.Year() == hojeT.Year() && mes.Month() == hojeT.Month():
		passados = hojeT.Day()
	}
	out := MetasRanking{Mes: mes.Format("2006-01"), DiasMes: fim.Day(), DiasPassados: passados, Ranking: []LinhaRanking{}, Gestor: gestorCRM(ctx, tx)}
	out.EsperadoPct = int(math.Round(float64(passados) * 100 / float64(out.DiasMes)))
	if mes.Year() == hojeT.Year() && mes.Month() == hojeT.Month() {
		uf, err := condicoes.UFDaLoja(ctx, tx, authctx.Atual(ctx).LojaID)
		if err != nil {
			return out, err
		}
		for d := hojeT; !d.After(fim); d = d.AddDate(0, 0, 1) {
			if br.DiaUtil(d, uf) {
				out.DiasUteis = append(out.DiasUteis, d.Format("2006-01-02"))
			}
		}
	}
	var own *uuid.UUID
	if id, _, err := vendedorDoPrincipal(ctx, tx); err == nil {
		own = &id
		out.Voce = own
	} else if !out.Gestor {
		return out, err
	}
	var lojas []uuid.UUID
	var restrito bool
	if out.Gestor {
		var err error
		if lojas, restrito, err = perms.Restrito(ctx, tx); err != nil {
			return out, err
		}
	}
	rows, err := tx.Query(ctx, `SELECT f.id, f.nome, coalesce(f.comissao_pct, 0)::text, mv.valor::text, mc.positivacao_pct::int, mc.mix_linhas::int, mc.clientes_novos::int, coalesce(mc.bonus_mix, 0)::text, coalesce(mc.bonus_meta, 0)::text
		FROM funcionarios f
		LEFT JOIN LATERAL (SELECT sum(m.valor) valor FROM metas_venda m WHERE m.vendedor_id = f.id AND m.mes = $1 AND (NOT $2::boolean OR m.loja_id = ANY($3))) mv ON true
		LEFT JOIN metas_campo mc ON mc.vendedor_id = f.id AND mc.mes = $1
		WHERE f.deleted_at IS NULL AND (mv.valor IS NOT NULL OR mc.id IS NOT NULL
			OR EXISTS (SELECT 1 FROM pedidos p WHERE p.vendedor_id = f.id AND p.etapa = 'venda' AND p.deleted_at IS NULL AND p.data_venda BETWEEN $1 AND $4 AND (NOT $2::boolean OR p.loja_id = ANY($3))))
		ORDER BY lower(f.nome)`, mes, restrito, lojas, fim)
	if err != nil {
		return out, err
	}
	var defs []metaDefinida
	for rows.Next() {
		var d metaDefinida
		var valor *string
		var pct, bm, bmeta string
		if err := rows.Scan(&d.id, &d.nome, &pct, &valor, &d.positivacao, &d.mix, &d.novos, &bm, &bmeta); err != nil {
			rows.Close()
			return out, err
		}
		if valor != nil {
			d.valor = num.DecOuZero(*valor)
			d.temValor = d.valor.Sign() > 0
		}
		d.comissaoPct, d.bonusMix, d.bonusMeta = num.DecOuZero(pct), num.DecOuZero(bm), num.DecOuZero(bmeta)
		defs = append(defs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	ids := make([]uuid.UUID, len(defs))
	for i, d := range defs {
		ids[i] = d.id
	}
	est, err := estatisticas(ctx, tx, ids, mes, ate, lojas, restrito)
	if err != nil {
		return out, err
	}
	comis, temComissao, err := comissoesDoMes(ctx, tx, mes, ate, out.Gestor, own)
	if err != nil {
		return out, err
	}

	type linha struct {
		l    LinhaRanking
		real decimal.Decimal
	}
	var linhas []linha
	var eqMeta, eqReal, eqComis decimal.Decimal
	var eqPos, eqCart int
	for _, d := range defs {
		e := est[d.id]
		voce := own != nil && d.id == *own
		ln := LinhaRanking{VendedorID: d.id, Nome: d.nome, Voce: voce}
		if d.temValor {
			p := pctDe(e.vendas, d.valor)
			ln.PctVendas = &p
		}
		eqMeta, eqReal = eqMeta.Add(d.valor), eqReal.Add(e.vendas)
		eqPos, eqCart = eqPos+e.positivados, eqCart+e.carteira
		if voce || out.Gestor && verValoresDeOutros(ctx) {
			det := &DetalheMetas{Valor: num.S2(e.vendas), Carteira: e.carteira, Metas: []MetaProgresso{}, BonusConquistado: "0.00"}
			valorP := MetaProgresso{Tipo: "valor", Rotulo: "Vendas", Realizado: num.S2(e.vendas), Situacao: situacaoMeta(e.vendas, d.valor, out.EsperadoPct)}
			if d.temValor {
				m := num.S2(d.valor)
				valorP.Meta, valorP.Pct = &m, pctDe(e.vendas, d.valor)
			}
			det.Metas = append(det.Metas, valorP)
			pos := MetaProgresso{Tipo: "positivacao", Rotulo: "Positivação", Realizado: fmt.Sprint(e.positivados), Situacao: "sem_meta", Base: &e.carteira}
			posAtingida := true
			if d.positivacao != nil {
				alvo := int(math.Ceil(float64(*d.positivacao) * float64(e.carteira) / 100))
				a := fmt.Sprint(alvo)
				pos.Meta, pos.Pct = &a, pctDe(decimal.NewFromInt(int64(e.positivados)), decimal.NewFromInt(int64(alvo)))
				pos.Situacao = situacaoMeta(decimal.NewFromInt(int64(e.positivados)), decimal.NewFromInt(int64(alvo)), out.EsperadoPct)
				posAtingida = alvo > 0 && e.positivados >= alvo
			}
			det.Metas = append(det.Metas, pos)
			contagem := func(tipo, rotulo string, meta *int, real int) MetaProgresso {
				p := MetaProgresso{Tipo: tipo, Rotulo: rotulo, Realizado: fmt.Sprint(real), Situacao: "sem_meta"}
				if meta != nil && *meta > 0 {
					m := fmt.Sprint(*meta)
					p.Meta, p.Pct = &m, pctDe(decimal.NewFromInt(int64(real)), decimal.NewFromInt(int64(*meta)))
					p.Situacao = situacaoMeta(decimal.NewFromInt(int64(real)), decimal.NewFromInt(int64(*meta)), out.EsperadoPct)
				}
				return p
			}
			det.Metas = append(det.Metas, contagem("mix", "Mix de linhas", d.mix, e.mix), contagem("novos", "Clientes novos", d.novos, e.novos))
			if temComissao && (out.Gestor && perms.Has(ctx, "vendas.comissoes.todos") || voce) {
				cm := comis[d.id]
				bonus := decimal.Zero
				if d.mix != nil && e.mix >= *d.mix {
					bonus = bonus.Add(d.bonusMix)
				}
				if d.temValor && e.vendas.GreaterThanOrEqual(d.valor) && posAtingida {
					bonus = bonus.Add(d.bonusMeta)
				}
				prev := cm.comissao.Add(bonus)
				ps := num.S2(prev)
				det.ComissaoPrevista, det.BonusConquistado = &ps, num.S2(bonus)
				eqComis = eqComis.Add(prev)
				if d.temValor {
					taxa := d.comissaoPct.Div(cem)
					if cm.base.Sign() > 0 {
						taxa = cm.comissao.Div(cm.base)
					}
					proj := d.valor.Mul(taxa)
					if d.mix != nil {
						proj = proj.Add(d.bonusMix)
					}
					proj = proj.Add(d.bonusMeta)
					pj := num.S2(proj)
					det.ComissaoSeBater = &pj
				}
			}
			ln.Detalhe = det
		}
		linhas = append(linhas, linha{ln, e.vendas})
	}
	sort.SliceStable(linhas, func(i, j int) bool {
		a, b := linhas[i].l.PctVendas, linhas[j].l.PctVendas
		switch {
		case a != nil && b != nil && *a != *b:
			return *a > *b
		case (a == nil) != (b == nil):
			return a != nil
		}
		if c := linhas[i].real.Cmp(linhas[j].real); c != 0 {
			return c > 0
		}
		return strings.ToLower(linhas[i].l.Nome) < strings.ToLower(linhas[j].l.Nome)
	})
	for i, l := range linhas {
		l.l.Posicao = i + 1
		out.Ranking = append(out.Ranking, l.l)
	}
	if out.Gestor {
		eq := &EquipeMetas{Meta: num.S2(eqMeta), Realizado: num.S2(eqReal), Positivados: eqPos, Carteira: eqCart}
		if eqMeta.Sign() > 0 {
			p := pctDe(eqReal, eqMeta)
			eq.Pct = &p
		}
		if temComissao && perms.Has(ctx, "vendas.comissoes.todos") { // a soma da equipe só com «comissões de todos»: sem ela, só a própria
			c := num.S2(eqComis)
			eq.Comissao = &c
		}
		out.Equipe = eq
	}
	return out, nil
}

// verValoresDeOutros: os valores de vendas, as metas e os bônus de OUTRO vendedor só com «editar metas» ou «ver comissões de todos»
// (decisão do orquestrador, 17/12/2026). O vendedor sempre vê os próprios; dos colegas, só a posição e o percentual.
func verValoresDeOutros(ctx context.Context) bool {
	return perms.Has(ctx, vendas.PermMetasEditar) || perms.Has(ctx, "vendas.comissoes.todos")
}

// MetasRanking: o vendedor vê as próprias metas e a comissão prevista e, dos colegas, só a posição e o percentual; o gestor vê tudo.
func (s *Service) MetasRanking(ctx context.Context, fl FiltroMetasRanking) (MetasRanking, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return MetasRanking{}, err
	}
	f := apperr.Fields{}
	mes := fl.Mes
	if mes == "" {
		mes = br.DataEm(s.agora())[:7]
	}
	ini := vendas.MesPrimeiroDia(f, "mes", mes)
	if err := f.Err(); err != nil {
		return MetasRanking{}, err
	}
	var out MetasRanking
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = s.metasRanking(ctx, tx, ini)
		return err
	})
	return out, err
}

// ---- Metas do vendedor (gestor) ----

func (s *Service) lerMetasVendedor(ctx context.Context, tx pgx.Tx, vend uuid.UUID, nome string, mes time.Time) (MetasVendedor, error) {
	out := MetasVendedor{Vendedor: IDNome{vend, nome}, Mes: mes.Format("2006-01"), BonusMix: "0.00", BonusMeta: "0.00"}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return out, err
	}
	var v *string
	if err := tx.QueryRow(ctx, `SELECT sum(valor)::text, (array_agg(loja_id ORDER BY valor DESC))[1] FROM metas_venda WHERE vendedor_id = $1 AND mes = $2 AND (NOT $3::boolean OR loja_id = ANY($4))`, vend, mes, restrito, lojas).Scan(&v, &out.LojaID); err != nil {
		return out, err
	}
	out.Valor = v
	err = tx.QueryRow(ctx, `SELECT positivacao_pct::int, mix_linhas::int, clientes_novos::int, bonus_mix::text, bonus_meta::text FROM metas_campo WHERE vendedor_id = $1 AND mes = $2`, vend, mes).
		Scan(&out.PositivacaoPct, &out.MixLinhas, &out.ClientesNovos, &out.BonusMix, &out.BonusMeta)
	if err != nil && err != pgx.ErrNoRows {
		return out, err
	}
	out.Sugestao, err = s.sugerirMetas(ctx, tx, vend, mes, lojas, restrito)
	return out, err
}

// sugerirMetas propõe as metas do mês pela média dos até 3 meses fechados anteriores (só os que tiveram venda). O gestor ajusta.
func (s *Service) sugerirMetas(ctx context.Context, tx pgx.Tx, vend uuid.UUID, mes time.Time, lojas []uuid.UUID, restrito bool) (SugestaoMetas, error) {
	var out SugestaoMetas
	var somaV decimal.Decimal
	var somaPos, somaMix, somaNovos float64
	for i := 1; i <= 3; i++ {
		ini := mes.AddDate(0, -i, 0)
		est, err := estatisticas(ctx, tx, []uuid.UUID{vend}, ini, br.FimMes(ini), lojas, restrito)
		if err != nil {
			return out, err
		}
		e := est[vend]
		if e.vendas.Sign() <= 0 {
			continue
		}
		out.MesesBase++
		somaV = somaV.Add(e.vendas)
		if e.carteira > 0 {
			somaPos += float64(e.positivados) * 100 / float64(e.carteira)
		}
		somaMix += float64(e.mix)
		somaNovos += float64(e.novos)
	}
	if out.MesesBase == 0 {
		return out, nil
	}
	n := float64(out.MesesBase)
	media := somaV.Div(decimal.NewFromInt(int64(out.MesesBase)))
	v := num.S2(media.Mul(decimal.RequireFromString("1.10")).Div(cem).Ceil().Mul(cem))
	out.Valor = &v
	pos := int(math.Min(100, math.Max(1, math.Round(somaPos/n)+5)))
	out.PositivacaoPct = &pos
	if mix := int(math.Ceil(somaMix / n)); mix > 0 {
		out.MixLinhas = &mix
	}
	novos := int(math.Ceil(somaNovos / n))
	out.ClientesNovos = &novos
	return out, nil
}

func (s *Service) MetasDoVendedor(ctx context.Context, vend uuid.UUID, mesTxt string) (MetasVendedor, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar+"|"+vendas.PermMetasEditar); err != nil {
		return MetasVendedor{}, err
	}
	f := apperr.Fields{}
	if mesTxt == "" {
		mesTxt = br.DataEm(s.agora())[:7]
	}
	mes := vendas.MesPrimeiroDia(f, "mes", mesTxt)
	if err := f.Err(); err != nil {
		return MetasVendedor{}, err
	}
	var out MetasVendedor
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", vend); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		nome, err := nomeVendedor(ctx, tx, vend)
		if err != nil {
			return err
		}
		out, err = s.lerMetasVendedor(ctx, tx, vend, nome, mes)
		if err != nil {
			return err
		}
		if !verValoresDeOutros(ctx) {
			if own, _, e := vendedorDoPrincipal(ctx, tx); e != nil || own != vend {
				// vazio = sem permissão para ver os valores de outro vendedor: bônus, meta de valor e a sugestão (média das vendas dele)
				out.BonusMix, out.BonusMeta, out.Valor, out.Sugestao = "", "", nil, SugestaoMetas{}
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) DefinirMetasVendedor(ctx context.Context, vend uuid.UUID, in MetasVendedorInput) (MetasVendedor, error) {
	if err := perms.Require(ctx, vendas.PermMetasEditar); err != nil {
		return MetasVendedor{}, err
	}
	f := apperr.Fields{}
	mes := vendas.MesPrimeiroDia(f, "mes", in.Mes)
	valor, bonusMix, bonusMeta := decimal.Zero, decimal.Zero, decimal.Zero
	informouValor := strings.TrimSpace(in.Valor) != ""
	if informouValor {
		valor = num.Moeda(f, "valor", in.Valor)
	}
	// valor omitido = manter a meta de valor; só apaga com «limpar_valor» ou com um valor explícito de zero
	apagaValor := in.LimparValor || (informouValor && valor.Sign() == 0)
	if in.LimparValor && informouValor && valor.Sign() > 0 {
		f.Add("limpar_valor", "Não informe o valor junto com «limpar_valor».")
	}
	if strings.TrimSpace(in.BonusMix) != "" {
		bonusMix = num.Moeda(f, "bonus_mix", in.BonusMix)
	}
	if strings.TrimSpace(in.BonusMeta) != "" {
		bonusMeta = num.Moeda(f, "bonus_meta", in.BonusMeta)
	}
	if f.Err() == nil && (valor.Sign() < 0 || bonusMix.Sign() < 0 || bonusMeta.Sign() < 0) {
		f.Add("valor", "Informe valores a partir de zero.")
	}
	if err := f.Err(); err != nil {
		return MetasVendedor{}, err
	}
	var out MetasVendedor
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", vend); err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if in.LojaID != nil {
			loja = *in.LojaID
		}
		if valor.Sign() > 0 {
			if loja == uuid.Nil {
				f.Add("loja_id", "Informe a loja da meta de valor.")
			} else if err := confere(ctx, tx, f, "loja_id", "lojas", loja); err != nil {
				return err
			} else if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		nome, err := nomeVendedor(ctx, tx, vend)
		if err != nil {
			return err
		}
		if valor.Sign() > 0 {
			if err := vendas.DefinirMetaVendedorTx(ctx, tx, loja, vend, mes, valor); err != nil {
				return err
			}
		} else if apagaValor {
			// «sem meta de valor»: tira a meta do vendedor só nas lojas que ele pode mexer
			lojas, restrito, err := perms.Restrito(ctx, tx)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `DELETE FROM metas_venda WHERE vendedor_id = $1 AND mes = $2 AND (NOT $3::boolean OR loja_id = ANY($4))`, vend, mes, restrito, lojas)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if err := audit.Log(ctx, tx, "meta_venda", vend, "excluido", map[string]any{"mes": in.Mes, "vendedor_id": vend, "metas": tag.RowsAffected()}); err != nil {
					return err
				}
			}
		}
		vazio := in.PositivacaoPct == nil && in.MixLinhas == nil && in.ClientesNovos == nil && bonusMix.IsZero() && bonusMeta.IsZero()
		if vazio {
			if _, err := tx.Exec(ctx, `DELETE FROM metas_campo WHERE vendedor_id = $1 AND mes = $2`, vend, mes); err != nil {
				return err
			}
		} else {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `INSERT INTO metas_campo (vendedor_id, mes, positivacao_pct, mix_linhas, clientes_novos, bonus_mix, bonus_meta, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (tenant_id, vendedor_id, mes) DO UPDATE SET positivacao_pct = EXCLUDED.positivacao_pct, mix_linhas = EXCLUDED.mix_linhas, clientes_novos = EXCLUDED.clientes_novos,
					bonus_mix = EXCLUDED.bonus_mix, bonus_meta = EXCLUDED.bonus_meta, updated_by = EXCLUDED.updated_by, updated_at = now() RETURNING id`,
				vend, mes, in.PositivacaoPct, in.MixLinhas, in.ClientesNovos, bonusMix, bonusMeta, num.UUIDOuNil(authctx.Atual(ctx).AtorID())).Scan(&id); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "metas_campo", id, "definir", map[string]any{"mes": in.Mes, "vendedor_id": vend, "valor": num.S2(valor)}); err != nil {
				return err
			}
		}
		out, err = s.lerMetasVendedor(ctx, tx, vend, nome, mes)
		return err
	})
	return out, err
}

// CopiarMetasCampo repete no mês de destino as metas de valor e as do CRM de campo dos vendedores (o que já existe fica como está).
func (s *Service) CopiarMetasCampo(ctx context.Context, in CopiarMetasCampoInput) (MetasCampoCopiadas, error) {
	if err := perms.Require(ctx, vendas.PermMetasEditar); err != nil {
		return MetasCampoCopiadas{}, err
	}
	f := apperr.Fields{}
	de, para := vendas.MesPrimeiroDia(f, "de", in.De), vendas.MesPrimeiroDia(f, "para", in.Para)
	if f.Err() == nil && de.Equal(para) {
		f.Add("para", "Escolha um mês diferente do de origem.")
	}
	if err := f.Err(); err != nil {
		return MetasCampoCopiadas{}, err
	}
	var out MetasCampoCopiadas
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		nv, err := vendas.CopiarMetasVendedoresTx(ctx, tx, de, para, lojas, restrito)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO metas_campo (vendedor_id, mes, positivacao_pct, mix_linhas, clientes_novos, bonus_mix, bonus_meta, updated_by)
			SELECT m.vendedor_id, $2, m.positivacao_pct, m.mix_linhas, m.clientes_novos, m.bonus_mix, m.bonus_meta, $3 FROM metas_campo m
			WHERE m.mes = $1 AND EXISTS (SELECT 1 FROM funcionarios x WHERE x.id = m.vendedor_id AND x.deleted_at IS NULL)
			ON CONFLICT (tenant_id, vendedor_id, mes) DO NOTHING`, de, para, num.UUIDOuNil(authctx.Atual(ctx).AtorID()))
		if err != nil {
			return err
		}
		out.Copiadas = nv
		if n := int(tag.RowsAffected()); n > out.Copiadas {
			out.Copiadas = n
		}
		if out.Copiadas > 0 {
			return audit.Log(ctx, tx, "metas_campo", uuid.Nil, "copiado", map[string]any{"de": in.De, "para": in.Para, "vendedores": out.Copiadas})
		}
		return nil
	})
	return out, err
}
