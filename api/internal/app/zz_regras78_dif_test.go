package app_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	pnum "nitrous/api/internal/platform/num"
)

type difRegra struct {
	id, tabela          uuid.UUID
	nome, tipo          string
	valor, qtdMin       decimal.Decimal
	fim                 *time.Time
	padraoTb, doCliente bool
}

func difOrigem(c difRegra, sigla string) string {
	o := "Tabela " + c.nome
	if c.qtdMin.IsPositive() {
		o += fmt.Sprintf(" · a partir de %s", c.qtdMin.String())
		if sigla != "" {
			o += " " + strings.ToLower(sigla)
		}
	}
	if c.fim != nil {
		o += " · até " + c.fim.Format("02/01")
	}
	return o
}

// ResolverPrecoTx aplica as regras de preço. Sem regra que valha, devolve o preço da tabela como o pedido sempre usou
// (RegraID vazio), para quem chama continuar com o caminho de antes.
func difAntigo(ctx context.Context, tx pgx.Tx, in itens.ResolverPrecoIn, corrigido bool) (itens.PrecoResolvido, error) {
	out := itens.PrecoResolvido{ItemID: in.ItemID}
	inLoja := in.LojaID
	data := strings.TrimSpace(in.Data)
	if data == "" {
		data = br.Hoje()
	}
	if _, ok := br.DataISO(data); !ok {
		return out, apperr.Invalid(map[string]string{"data": "Data inválida (use AAAA-MM-DD)."})
	}
	var paiID, grupo *uuid.UUID
	var marca, sigla string
	var valorVenda *decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT i.pai_id, coalesce(i.grupo_id, p.grupo_id), lower(coalesce(nullif(i.campos_extras ->> m.id::text,''), nullif(p.campos_extras ->> m.id::text,''), '')),
			coalesce(u.sigla, pu.sigla, ''), i.valor_venda
		FROM itens i LEFT JOIN itens p ON p.id = i.pai_id
		LEFT JOIN LATERAL (SELECT c.id FROM campos_extras c WHERE c.entidade = 'produto' AND lower(c.nome) = 'marca' ORDER BY c.nome, c.id LIMIT 1) m ON true
		LEFT JOIN unidades u ON u.id = i.unidade_id LEFT JOIN unidades pu ON pu.id = p.unidade_id
		WHERE i.id = $1`, in.ItemID).Scan(&paiID, &grupo, &marca, &sigla, &valorVenda)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Item")
	}
	if err != nil {
		return out, err
	}
	// preço sem regra: a tabela pedida ou a padrão (o mesmo critério de sempre)
	precisao, err := pnum.LerPrecisao(ctx, tx)
	if err != nil {
		return out, err
	}
	casas := pnum.Casas(precisao.Valores, 2)
	daLoja, err := difDaLoja(ctx, tx, in)
	if err != nil {
		return out, err
	}
	if daLoja != nil { // a tabela própria faz o papel da padrão na loja: escolhê-la é o mesmo que não escolher tabela
		in.TabelaID = nil
	}
	var base decimal.Decimal
	var baseTab *uuid.UUID
	var baseNome string
	err = tx.QueryRow(ctx, `SELECT p.valor, p.tabela_id, t.nome FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = $1 AND ($2::uuid IS NULL AND t.ativo OR p.tabela_id = $2) ORDER BY t.padrao DESC LIMIT 1`, in.ItemID, in.TabelaID).Scan(&base, &baseTab, &baseNome)
	switch {
	case err == nil:
		out.Encontrado = true
	case err == pgx.ErrNoRows:
		base = decimal.Zero
		if valorVenda != nil {
			base = *valorVenda
		}
		if in.TabelaID != nil { // gestaoclick-63: a tabela própria de loja sem preço para o item segue a padrão
			v, _, achou, err := itens.PrecoNaTabela(ctx, tx, in.ItemID, in.TabelaID)
			if err != nil {
				return out, err
			}
			if achou {
				if err := tx.QueryRow(ctx, `SELECT nome FROM tabelas_preco WHERE id = $1`, *in.TabelaID).Scan(&baseNome); err != nil {
					return out, err
				}
				base, baseTab, out.Encontrado = v, in.TabelaID, true
			}
		}
	default:
		return out, err
	}
	// oracle corrections: (1) own price of the store for this item, whatever table was chosen
	temProprio := false
	if corrigido && inLoja != nil {
		p, err := itens.TabelaPropriaTx(ctx, tx, *inLoja)
		if err != nil {
			return out, err
		}
		if p != nil {
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item_precos WHERE item_id=$1 AND tabela_id=$2)`, in.ItemID, *p).Scan(&temProprio); err != nil {
				return out, err
			}
		}
	}
	// (2) with the store price in use, it is the base
	if corrigido && daLoja != nil {
		v := daLoja.valor
		base, baseTab, baseNome, out.Encontrado = v, &daLoja.tabela, daLoja.nome, true
	}
	out.TabelaID, out.TabelaNome, out.Valor, out.PrecoBase = baseTab, baseNome, precisao.UnitarioTexto(base), precisao.UnitarioTexto(base)

	// regras candidatas: só as da tabela pedida (tabela explícita nunca é trocada por regra de outra); sem tabela pedida, as da
	// padrão e das de uso «por regras» da loja
	rows, err := tx.Query(ctx, `SELECT r.id, r.tabela_id, t.nome, r.tipo_ajuste, r.valor, r.qtd_minima, r.fim, t.padrao, r.cliente_id IS NOT NULL
		FROM tabela_preco_regras r JOIN tabelas_preco t ON t.id = r.tabela_id
		WHERE r.ativo AND t.ativo
		  AND ($1::uuid IS NOT NULL AND t.id = $1 OR $1::uuid IS NULL AND (t.padrao OR (t.forma_utilizacao = 'regras'
		       AND ($2::uuid IS NULL AND NOT `+itens.TabelaPropriaSQL("t")+` OR EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = t.id AND tl.loja_id = $2)))))
		  AND (r.inicio IS NULL OR r.inicio <= $3::date) AND (r.fim IS NULL OR r.fim >= $3::date)
		  AND r.qtd_minima <= $4::numeric
		  AND (r.cliente_id IS NULL OR r.cliente_id = $5)
		  AND CASE r.escopo
		        WHEN 'item' THEN r.item_id = $6
		        WHEN 'variacao' THEN r.item_id = $7
		        WHEN 'categoria' THEN r.grupo_id = $8
		        WHEN 'marca' THEN lower(r.marca) = $9 AND $9 <> ''
		        ELSE true END
		ORDER BY CASE r.escopo WHEN 'item' THEN 5 WHEN 'variacao' THEN 4 WHEN 'categoria' THEN 3 WHEN 'marca' THEN 2 ELSE 1 END DESC,
		         r.qtd_minima DESC, (r.cliente_id IS NOT NULL) DESC, r.prioridade DESC, r.created_at, r.id`,
		in.TabelaID, in.LojaID, data, in.Quantidade.String(), in.ClienteID, in.ItemID, paiID, grupo, marca)
	if err != nil {
		return out, err
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (difRegra, error) {
		var c difRegra
		err := r.Scan(&c.id, &c.tabela, &c.nome, &c.tipo, &c.valor, &c.qtdMin, &c.fim, &c.padraoTb, &c.doCliente)
		return c, err
	})
	if err != nil {
		return out, err
	}
	for _, c := range cands {
		// REGRAS-78: na loja com preço próprio, a promoção em percentual da tabela padrão vale sobre o preço dela e o preço
		// promocional fixo não vale. O preço fixo combinado com um cliente não é promoção e continua.
		sobreALoja := daLoja != nil && c.padraoTb
		if (sobreALoja || corrigido && temProprio && c.padraoTb) && c.tipo == "valor" && !c.doCliente {
			continue
		}
		preco := c.valor
		if c.tipo == "percentual" {
			// o ajuste é sobre o preço da própria tabela da regra; sem preço nela, vale o da base
			ref := base
			if sobreALoja {
				ref = daLoja.valor
			} else if c.tabela != pnum.Val(baseTab) {
				var v decimal.Decimal
				if err := tx.QueryRow(ctx, `SELECT valor FROM item_precos WHERE item_id = $1 AND tabela_id = $2`, in.ItemID, c.tabela).Scan(&v); err == nil {
					ref = v
				} else if err != pgx.ErrNoRows {
					return out, err
				}
			}
			if !ref.IsPositive() {
				continue
			}
			preco = ref.Mul(decimal.NewFromInt(100).Add(c.valor)).Div(decimal.NewFromInt(100))
		}
		preco = preco.Round(casas)
		if preco.IsNegative() {
			continue
		}
		id, tab, nome := c.id, c.tabela, c.nome
		if sobreALoja && c.tipo == "percentual" { // o preço é o da tabela da loja; a origem diz qual promoção o reduziu
			tab, nome = daLoja.tabela, daLoja.nome
		}
		out.RegraID, out.TabelaID, out.TabelaNome, out.Valor, out.Encontrado = &id, &tab, nome, precisao.UnitarioTexto(preco), true
		out.Origem = difOrigem(c, sigla)
		break
	}
	return out, nil
}

type difLoja struct {
	tabela uuid.UUID
	nome   string
	valor  decimal.Decimal
}

// precoDaLojaTx devolve o preço da loja quando ela tem tabela própria com preço para o item e nenhuma outra tabela foi escolhida.
// nil: o item segue a tabela padrão (ou a escolhida).
func difDaLoja(ctx context.Context, tx pgx.Tx, in itens.ResolverPrecoIn) (*difLoja, error) {
	if in.LojaID == nil {
		return nil, nil
	}
	propria, err := itens.TabelaPropriaTx(ctx, tx, *in.LojaID)
	if err != nil || propria == nil || in.TabelaID != nil && *in.TabelaID != *propria {
		return nil, err
	}
	out := difLoja{tabela: *propria}
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT t.nome, p.valor FROM item_precos p JOIN tabelas_preco t ON t.id = p.tabela_id
		WHERE p.item_id = $1 AND p.tabela_id = $2`, in.ItemID, *propria), &out.nome, &out.valor)
	if err != nil || !achou {
		return nil, err
	}
	return &out, nil
}

func difTexto(p itens.PrecoResolvido, err error) string {
	if err != nil {
		var a *apperr.Error
		if errors.As(err, &a) {
			return "ERR " + a.Error()
		}
		return "ERR " + err.Error()
	}
	return fmt.Sprintf("valor=%s base=%s tab=%s(%s) regra=%s origem=%q achou=%v", p.Valor, p.PrecoBase, pnum.Val(p.TabelaID), p.TabelaNome, pnum.Val(p.RegraID), p.Origem, p.Encontrado)
}

func TestDifRegras78(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Dif Regras")
	x := montarVendas(t, c)
	novaLoja := func(nome, cnpj string) string {
		r := c.do("POST", "/v1/lojas", map[string]any{"nome": nome, "cnpj": cnpj})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	lojaA, lojaB, lojaC := x.b.loja, novaLoja("Filial B", "11222333000181"), novaLoja("Filial C", "11444777000161")
	r := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "produto", "nome": "Marca", "tipo": "texto"})
	expect(t, r, 201)
	marca := r.M()["id"].(string)
	r = c.do("POST", "/v1/clientes", clientePJ("11444777000161", "Segundo Cliente"))
	expect(t, r, 201)
	cli2 := r.M()["id"].(string)
	tenant := tenantDoItem(t, h, x.arroz)
	var padrao, grupo, paiSabonete string
	ctx := context.Background()
	um := func(dst *string, sql string, args ...any) {
		t.Helper()
		if err := h.db.Sys.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
			t.Fatal(err, sql)
		}
	}
	um(&padrao, `SELECT id::text FROM tabelas_preco WHERE tenant_id=$1 AND padrao`, tenant)
	um(&paiSabonete, `SELECT pai_id::text FROM itens WHERE id=$1`, x.coco)
	um(&grupo, `INSERT INTO grupos_produtos (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'Dif') RETURNING id::text`, tenant)
	execSys(t, h, `UPDATE itens SET grupo_id=$1 WHERE id = ANY($2::uuid[])`, grupo, []string{x.arroz, paiSabonete})
	execSys(t, h, `UPDATE itens SET grupo_id=NULL WHERE id = ANY($1::uuid[])`, []string{x.coco, x.limao})
	execSys(t, h, `UPDATE itens SET campos_extras = jsonb_build_object($1::text, 'AcMe') WHERE id = ANY($2::uuid[])`, marca, []string{x.copo, paiSabonete})
	execSys(t, h, `UPDATE itens SET campos_extras = jsonb_build_object($1::text, '') WHERE id = $2`, marca, x.coco)
	execSys(t, h, `UPDATE itens SET campos_extras = jsonb_build_object($1::text, 'Outra') WHERE id = $2`, marca, x.limao)
	items := []string{x.arroz, x.coco, x.limao, paiSabonete, x.copo, x.kit, x.servico, uuid.NewString()}

	// another company's item
	c2, _ := h.empresa("Dif Outra")
	y := montarVendas(t, c2)
	items = append(items, y.arroz)

	tabela := func(nome, forma string, ativo bool, lojas ...string) string {
		var id string
		um(&id, `INSERT INTO tabelas_preco (id, tenant_id, nome, forma_utilizacao, ativo) VALUES (gen_random_uuid(), $1, $2, $3, $4) RETURNING id::text`, tenant, nome, forma, ativo)
		for _, l := range lojas {
			execSys(t, h, `INSERT INTO tabela_preco_lojas (tenant_id, tabela_id, loja_id) VALUES ($1,$2,$3)`, tenant, id, l)
		}
		return id
	}
	propriaA := tabela("Propria A", "regras", true, lojaA)
	propriaC := tabela("Propria C", "regras", true, lojaC)
	tabs := []string{padrao, propriaA, propriaC,
		tabela("Atacado", "regras", true, lojaA, lojaB),
		tabela("Solta", "regras", true),
		tabela("Somente B", "regras", true, lojaB),
		tabela("Inativa", "regras", false, lojaA),
		tabela("Livre", "ilimitada", true)}

	hoje := br.Hoje()
	dia := func(n int) string {
		d, _ := time.Parse("2006-01-02", hoje)
		return d.AddDate(0, 0, n).Format("2006-01-02")
	}
	datas := []any{nil, dia(-10), dia(-1), hoje, dia(1), dia(10)}
	total, aplicou, ambiguos, falhas, mudouAntigo := 0, 0, 0, 0, map[string]int{}
	classes := map[string]int{}
	for rodada := 0; rodada < 30; rodada++ {
		rng := rand.New(rand.NewSource(int64(780 + rodada)))
		execSys(t, h, `DELETE FROM tabela_preco_regras WHERE tenant_id=$1`, tenant)
		execSys(t, h, `DELETE FROM item_precos WHERE tenant_id=$1`, tenant)
		execSys(t, h, `INSERT INTO tenant_config (tenant_id, casas_valores) VALUES ($1,$2) ON CONFLICT (tenant_id) DO UPDATE SET casas_valores=$2`, tenant, 2+rng.Intn(3))
		execSys(t, h, `UPDATE itens SET valor_venda=$2 WHERE id=$1`, x.servico, []any{nil, "0", "250.00"}[rng.Intn(3)])
		precos := map[string]map[string]bool{}
		for _, it := range items[:7] {
			precos[it] = map[string]bool{}
			if rng.Intn(10) == 0 {
				continue // item with no price anywhere
			}
			for _, tb := range tabs {
				p := 2
				if tb == padrao {
					p = 5
				}
				if rng.Intn(p+1) == 0 {
					continue
				}
				v := fmt.Sprintf("%d.%02d", rng.Intn(60), rng.Intn(100))
				if rng.Intn(15) == 0 {
					v = "0"
				}
				execSys(t, h, `INSERT INTO item_precos (tenant_id,item_id,tabela_id,valor) VALUES ($1,$2,$3,$4::numeric)`, tenant, it, tb, v)
				precos[it][tb] = true
			}
		}
		geral := func(tb string) {
			execSys(t, h, `INSERT INTO tabela_preco_regras (tenant_id,tabela_id,escopo,tipo_ajuste,valor,prioridade) VALUES ($1,$2,'geral','percentual',0,-1000)`, tenant, tb)
		}
		geral(propriaA)
		if rng.Intn(3) > 0 {
			geral(propriaC)
		}
		for i, n := 0, 5+rng.Intn(45); i < n; i++ {
			tb := tabs[rng.Intn(len(tabs))]
			if rng.Intn(3) == 0 {
				tb = padrao
			}
			if (tb == propriaA || tb == propriaC) && rng.Intn(3) > 0 {
				tb = padrao
			}
			escopo := []string{"item", "variacao", "categoria", "marca", "geral"}[rng.Intn(5)]
			var item, gr, mc, cli, ini, fim any
			switch escopo {
			case "item":
				item = items[rng.Intn(7)]
			case "variacao":
				item = []string{paiSabonete, paiSabonete, x.coco}[rng.Intn(3)]
			case "categoria":
				gr = grupo
			case "marca":
				mc = []string{"acme", "ACME", "outra", "nada"}[rng.Intn(4)]
			}
			if rng.Intn(5) == 0 {
				cli = []string{x.cliente, cli2}[rng.Intn(2)]
			}
			if rng.Intn(3) == 0 {
				ini = datas[rng.Intn(len(datas))]
			}
			if rng.Intn(3) == 0 {
				fim = datas[rng.Intn(len(datas))]
			}
			if ini != nil && fim != nil && ini.(string) > fim.(string) {
				ini, fim = fim, ini
			}
			tipo, valor := "percentual", []string{"-50", "-10", "-33.3333", "0", "15", "-100", "-150"}[rng.Intn(7)]
			if rng.Intn(2) == 0 {
				tipo, valor = "valor", fmt.Sprintf("%d.%04d", rng.Intn(50), rng.Intn(10000))
			}
			execSys(t, h, `INSERT INTO tabela_preco_regras (tenant_id,tabela_id,escopo,item_id,grupo_id,marca,cliente_id,qtd_minima,inicio,fim,prioridade,tipo_ajuste,valor,ativo,created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8::numeric,$9::date,$10::date,$11,$12,$13::numeric,$14,$15::timestamptz)`,
				tenant, tb, escopo, item, gr, mc, cli, []string{"0", "0", "0", "0.5", "1", "5", "10"}[rng.Intn(7)], ini, fim, []int{0, 0, 1, 5, -1000}[rng.Intn(5)], tipo, valor, rng.Intn(10) > 0,
				[]string{"2026-01-01", "2026-01-02"}[rng.Intn(2)])
		}

		lojas := []*uuid.UUID{nil}
		for _, l := range []string{lojaA, lojaB, lojaC} {
			u := uuid.MustParse(l)
			lojas = append(lojas, &u)
		}
		clientes := []*uuid.UUID{nil}
		for _, l := range []string{x.cliente, cli2} {
			u := uuid.MustParse(l)
			clientes = append(clientes, &u)
		}
		escolhas := []*uuid.UUID{nil, nil, nil}
		for _, l := range append([]string{uuid.NewString()}, tabs...) {
			u := uuid.MustParse(l)
			escolhas = append(escolhas, &u)
		}
		err := h.comTenant(t, "Dif Regras", func(ctx context.Context, tx pgx.Tx) error {
			for li, loja := range lojas {
				cliente := clientes[rng.Intn(len(clientes))]
				data := []string{"", hoje, dia(-1), dia(1), dia(-10)}[rng.Intn(5)]
				var propria *uuid.UUID
				if loja != nil {
					var err error
					if propria, err = itens.TabelaPropriaTx(ctx, tx, *loja); err != nil {
						return err
					}
				}
				var lote []itens.ConsultaPreco
				var singles []string
				for i := 0; i < 150; i++ {
					item := items[rng.Intn(7)]
					if i%50 == 0 {
						item = items[7+rng.Intn(2)] // unknown or other company
					}
					in := itens.ResolverPrecoIn{ItemID: uuid.MustParse(item), ClienteID: cliente, LojaID: loja, Data: data,
						TabelaID: escolhas[rng.Intn(len(escolhas))], Quantidade: decimal.RequireFromString([]string{"0.25", "0.5", "1", "4.999", "5", "10", "12.5"}[rng.Intn(7)])}
					novo, errNovo := itens.ResolverPrecoTx(ctx, tx, in)
					cru, errCru := difAntigo(ctx, tx, in, false)
					cor, errCor := difAntigo(ctx, tx, in, true)
					total++
					a, b, o := difTexto(novo, errNovo), difTexto(cor, errCor), difTexto(cru, errCru)
					if errNovo == nil {
						singles = append(singles, a)
						lote = append(lote, itens.ConsultaPreco{ItemID: in.ItemID, TabelaID: in.TabelaID, Quantidade: in.Quantidade})
						if novo.RegraID != nil {
							aplicou++
						}
					}
					proprio := propria != nil && precos[item][propria.String()]
					classe := "sem-preco-proprio"
					if proprio {
						switch {
						case in.TabelaID == nil || *in.TabelaID == *propria:
							classe = "usa-a-loja"
						case in.TabelaID.String() == padrao:
							classe = "padrao-escolhida"
						default:
							classe = "outra-tabela"
						}
					}
					classes[classe]++
					// old code had no stable choice of base when the default table had no price and two others did
					outras := 0
					for tb := range precos[item] {
						if tb != tabs[6] {
							outras++
						}
					}
					ambiguo := in.TabelaID == nil && !proprio && !precos[item][padrao] && outras > 1
					if a != b {
						if ambiguo {
							ambiguos++
						} else {
							falhas++
							if falhas <= 30 {
								t.Errorf("rodada %d loja %d classe %s item %s tab %s qtd %s cliente %v data %q\n novo   %s\n esper. %s\n antigo %s", rodada, li, classe, item, pnum.Val(in.TabelaID), in.Quantidade, cliente != nil, data, a, b, o)
							}
						}
					}
					if a != o && !ambiguo {
						k := classe
						if errNovo == nil && errCru == nil && novo.Valor != cru.Valor {
							k += ":valor"
						}
						mudouAntigo[k]++
						if (classe == "sem-preco-proprio" || classe == "outra-tabela") && falhas < 60 {
							falhas++
							t.Errorf("mudou onde não podia (rodada %d, %s)\n novo   %s\n antigo %s", rodada, classe, a, o)
						}
					}
				}
				// the batch answers like the one-by-one calls, duplicates included
				rs, err := itens.ResolverPrecosTx(ctx, tx, itens.ContextoPreco{ClienteID: cliente, LojaID: loja, Data: data}, lote)
				if err != nil {
					return err
				}
				for i := range rs {
					if got := difTexto(rs[i], nil); got != singles[i] {
						falhas++
						if falhas <= 60 {
							t.Errorf("lote difere: %s != %s", got, singles[i])
						}
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	fmt.Printf("DIF-RESUMO total=%d regra=%d ambiguos=%d falhas=%d classes=%v mudou-do-antigo=%v\n", total, aplicou, ambiguos, falhas, classes, mudouAntigo)
}
