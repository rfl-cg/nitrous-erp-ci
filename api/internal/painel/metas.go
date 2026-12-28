package painel

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Widget «Metas» (LX-01 + D-10 + OE-25): meta do mês contra o realizado e contra o ritmo esperado, por empresa, loja
// e vendedor. O realizado usa o mesmo filtro do relatório de vendas (vendasPor), e a comissão vem do relatório V-06.
// O mês é o do fim do período do painel, limitado a hoje (o painel de «este ano» mostra o mês corrente, não dezembro).

type PainelMetaLinha struct {
	ID          string `json:"id,omitempty" doc:"Loja ou vendedor; vazio na linha da empresa"`
	Tipo        string `json:"tipo" enum:"empresa,loja,vendedor"`
	Rotulo      string `json:"rotulo"`
	Subtitulo   string `json:"subtitulo,omitempty" doc:"Vendedor: as lojas em que ele tem meta"`
	Meta        string `json:"meta"`
	Realizado   string `json:"realizado"`
	Pct         string `json:"pct" doc:"Realizado sobre a meta, em %, uma casa"`
	Esperado    string `json:"esperado" doc:"Quanto já deveria ter sido vendido hoje, pelo ritmo linear do mês"`
	Situacao    string `json:"situacao" enum:"atingida,no_ritmo,abaixo"`
	Comissao    string `json:"comissao,omitempty" doc:"Apenas vendedor, e apenas com permissão de comissões: comissão do mês (relatório de comissões)" sensivel:"comissao"`
	FaltaPorDia string `json:"falta_por_dia,omitempty" doc:"Valor de venda necessário por dia restante do mês para atingir a meta (apenas mês corrente e meta não atingida)"`
}

type PainelMetas struct {
	Mes         string            `json:"mes" doc:"AAAA-MM"`
	DiasMes     int               `json:"dias_mes"`
	DiasPassou  int               `json:"dias_passados" doc:"Dias do mês já transcorridos (inclui hoje)"`
	EsperadoPct string            `json:"esperado_pct" doc:"Onde a venda deveria estar hoje, em % da meta"`
	Linhas      []PainelMetaLinha `json:"linhas"`
}

// MetasEntrada pede o progresso das metas pelo mesmo caminho do widget (HTTP do painel e MCP dão o mesmo resultado).
type MetasEntrada struct {
	Mes   string
	Lojas []string
}

// Metas devolve o progresso das metas do mês (vazio = mês atual). Exige vendas.metas.ver; quem não vê as vendas de
// todos (vendas.comissoes.todos) só recebe as próprias linhas de vendedor.
func (s *Service) Metas(ctx context.Context, in MetasEntrada) (PainelMetas, error) {
	f := apperr.Fields{}
	de, ate := "", ""
	if in.Mes != "" {
		t, err := time.Parse("2006-01", in.Mes)
		if err != nil {
			f.Add("mes", "Use o formato AAAA-MM.")
		} else {
			de, ate = t.Format("2006-01-02"), br.FimMes(t).Format("2006-01-02")
		}
	}
	if err := f.Err(); err != nil {
		return PainelMetas{}, err
	}
	r, err := s.Dados(ctx, PainelDadosEntrada{De: de, Ate: ate, Lojas: in.Lojas, Widgets: []PainelWidgetPedido{{UID: "metas", Tipo: "metas"}}})
	if err != nil {
		return PainelMetas{}, err
	}
	res := r["metas"]
	switch res.Status {
	case "ok":
		if m, ok := res.Dados.(PainelMetas); ok {
			return m, nil
		}
		return PainelMetas{Linhas: []PainelMetaLinha{}}, nil
	case "proibido":
		return PainelMetas{}, apperr.SemPermissao()
	}
	return PainelMetas{}, apperr.InvalidMsg(res.Mensagem)
}

// mesDoPeriodo escolhe o mês das metas: o do fim do período, sem passar de hoje.
func mesDoPeriodo(ate string) (ini, fim time.Time, passados int, esperado decimal.Decimal) {
	ref := parseData(ate)
	h := hoje()
	if ref.After(h) {
		ref = h
	}
	ini = br.InicioMesEm(ref, time.UTC)
	fim = br.FimMes(ini)
	dias := fim.Day()
	switch {
	case ini.Equal(br.InicioMesEm(h, time.UTC)):
		passados = h.Day()
	default:
		passados = dias // mês passado: o mês inteiro
	}
	esperado = decimal.NewFromInt(int64(passados)).Div(decimal.NewFromInt(int64(dias))).Mul(decimal.NewFromInt(100))
	return
}

// devolvidoPor soma o valor das devoluções e trocas concluídas no mês, na mesma chave loja|vendedor da venda original.
func (s *Service) devolvidoPor(c *contexto, ini, fim time.Time, vendedor *uuid.UUID) (map[string]decimal.Decimal, error) {
	out := map[string]decimal.Decimal{}
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(c.ctx, `SELECT p.loja_id::text || '|' || coalesce(p.vendedor_id::text, ''), coalesce(sum(d.valor),0)::text
			FROM devolucoes d JOIN pedidos p ON p.id = d.pedido_id
			WHERE d.situacao = 'concluida' AND d.created_at::date BETWEEN $1 AND $2
			AND ($3::uuid[] IS NULL OR p.loja_id = ANY($3)) AND ($4::uuid IS NULL OR p.vendedor_id = $4)
			GROUP BY 1`, ini, fim, c.lojasArg(), vendedor)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err != nil {
				return err
			}
			out[k] = num.DecOuZero(v)
		}
		return rows.Err()
	})
	return out, err
}

type metaLinhaBD struct {
	id, loja, vendedor uuid.UUID
	temVend            bool
	lojaNome, vendNome string
	valor              decimal.Decimal
}

type acumVendedor struct {
	nome       string
	lojas      []string
	meta, real decimal.Decimal
	jaNaLista  map[string]bool
}

func runMetas(s *Service, c *contexto) (any, error) {
	ini, fim, passados, esperadoPct := mesDoPeriodo(c.ate)
	out := PainelMetas{Mes: ini.Format("2006-01"), DiasMes: fim.Day(), DiasPassou: passados, EsperadoPct: esperadoPct.StringFixed(1), Linhas: []PainelMetaLinha{}}

	var proprio *uuid.UUID
	if v := c.vendedor(); v != "" {
		id := uuid.MustParse(v)
		proprio = &id
	}
	var metas []metaLinhaBD
	err := s.db.Tx(c.ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(c.ctx, `SELECT m.id, m.loja_id, lj.nome, m.vendedor_id, coalesce(f.nome, ''), m.valor::text
			FROM metas_venda m JOIN lojas lj ON lj.id = m.loja_id LEFT JOIN funcionarios f ON f.id = m.vendedor_id
			WHERE m.mes = $1 AND ($2::uuid[] IS NULL OR m.loja_id = ANY($2)) AND ($3::uuid IS NULL OR m.vendedor_id = $3)
			ORDER BY lj.nome, f.nome`, ini, c.lojasArg(), proprio)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m metaLinhaBD
			var vend *uuid.UUID
			var valor string
			if err := rows.Scan(&m.id, &m.loja, &m.lojaNome, &vend, &m.vendNome, &valor); err != nil {
				return err
			}
			if vend != nil {
				m.vendedor, m.temVend = *vend, true
			}
			m.valor = num.DecOuZero(valor)
			metas = append(metas, m)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	if len(metas) == 0 {
		return out, nil
	}

	// realizado do mês por loja e vendedor (as vendas de quem só vê as próprias já vêm filtradas em filtrosVendas)
	vendas, err := s.vendasPor(c, ini.Format("2006-01-02"), fim.Format("2006-01-02"), fichaLoja+`::text || '|' || coalesce(`+fichaVendedor+`::text, '')`, "")
	if err != nil {
		return nil, err
	}
	// devoluções e trocas concluídas no mês abatem o realizado, como abatem a base da comissão (V-06)
	devolvido, err := s.devolvidoPor(c, ini, fim, proprio)
	if err != nil {
		return nil, err
	}
	for k, v := range devolvido {
		a := vendas[k]
		a.valor = a.valor.Sub(v)
		vendas[k] = a
	}
	porLoja := map[uuid.UUID]decimal.Decimal{}
	porLojaVend := map[[2]uuid.UUID]decimal.Decimal{}
	for k, a := range vendas {
		l, v, _ := strings.Cut(k, "|")
		lid, err := uuid.Parse(l)
		if err != nil {
			continue
		}
		porLoja[lid] = porLoja[lid].Add(a.valor)
		if vid, err := uuid.Parse(v); err == nil {
			porLojaVend[[2]uuid.UUID{lid, vid}] = a.valor
		}
	}

	comissoes := map[uuid.UUID]decimal.Decimal{}
	verComissao := (perms.Has(c.ctx, "vendas.comissoes.ver") || perms.Has(c.ctx, "vendas.comissoes.todos")) && !acesso.Restrito(c.ctx, acesso.ClasseComissao)
	if verComissao {
		var vend uuid.UUID
		if proprio != nil {
			vend = *proprio
		}
		ate := fim
		if h := hoje(); h.Before(ate) {
			ate = h
		}
		porVend, _, err := s.comissoes(c, ini.Format("2006-01-02"), ate.Format("2006-01-02"), vend)
		if err != nil {
			return nil, err
		}
		for id, a := range porVend {
			comissoes[id] = a.comissao
		}
	}

	montar := func(id, tipo, rotulo, sub string, meta, real decimal.Decimal) PainelMetaLinha {
		l := PainelMetaLinha{ID: id, Tipo: tipo, Rotulo: rotulo, Subtitulo: sub, Meta: s2(meta), Realizado: s2(real)}
		pct := real.Div(meta).Mul(decimal.NewFromInt(100))
		l.Pct = pct.StringFixed(1)
		esperado := meta.Mul(esperadoPct).Div(decimal.NewFromInt(100))
		l.Esperado = s2(esperado)
		switch {
		case real.GreaterThanOrEqual(meta):
			l.Situacao = "atingida"
		case real.GreaterThanOrEqual(esperado):
			l.Situacao = "no_ritmo"
		default:
			l.Situacao = "abaixo"
		}
		if l.Situacao != "atingida" && passados < fim.Day() {
			l.FaltaPorDia = s2(meta.Sub(real).Div(decimal.NewFromInt(int64(fim.Day() - passados))))
		}
		return l
	}

	var empresaMeta, empresaReal decimal.Decimal
	var lojasL, vendL []PainelMetaLinha
	vend := map[uuid.UUID]*acumVendedor{}
	for _, m := range metas {
		if !m.temVend {
			real := porLoja[m.loja]
			empresaMeta, empresaReal = empresaMeta.Add(m.valor), empresaReal.Add(real)
			if proprio == nil {
				lojasL = append(lojasL, montar(m.loja.String(), "loja", m.lojaNome, "", m.valor, real))
			}
			continue
		}
		v := vend[m.vendedor]
		if v == nil {
			v = &acumVendedor{nome: m.vendNome, jaNaLista: map[string]bool{}}
			vend[m.vendedor] = v
		}
		v.meta, v.real = v.meta.Add(m.valor), v.real.Add(porLojaVend[[2]uuid.UUID{m.loja, m.vendedor}])
		if !v.jaNaLista[m.lojaNome] {
			v.jaNaLista[m.lojaNome] = true
			v.lojas = append(v.lojas, m.lojaNome)
		}
	}
	for id, v := range vend {
		l := montar(id.String(), "vendedor", v.nome, strings.Join(v.lojas, ", "), v.meta, v.real)
		if verComissao {
			l.Comissao = s2(comissoes[id])
		}
		vendL = append(vendL, l)
	}
	sort.Slice(lojasL, func(i, j int) bool { return br.CompararNome(lojasL[i].Rotulo, lojasL[j].Rotulo) < 0 })
	sort.Slice(vendL, func(i, j int) bool {
		a, b := num.DecOuZero(vendL[i].Realizado), num.DecOuZero(vendL[j].Realizado)
		if !a.Equal(b) {
			return a.GreaterThan(b)
		}
		return br.CompararNome(vendL[i].Rotulo, vendL[j].Rotulo) < 0
	})
	if proprio == nil && len(lojasL) > 1 {
		out.Linhas = append(out.Linhas, montar("", "empresa", "Empresa", "", empresaMeta, empresaReal))
	}
	out.Linhas = append(out.Linhas, lojasL...)
	out.Linhas = append(out.Linhas, vendL...)
	return out, nil
}
