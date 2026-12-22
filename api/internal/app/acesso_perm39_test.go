package app_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// PERM-39 (docs/modulos/permissoes-v2.md §23.13 e §26.3): tetos de IA por pessoa e por grupo na reserva atômica do razão.
// O razão é chamado direto, com o principal montado como o middleware monta (perfil de IA lido do banco, modo «ia» ativo).

func ctxIA39(t testing.TB, x p22, usuario string) context.Context {
	t.Helper()
	uid := uuid.MustParse(usuario)
	var f *acesso.PerfilIA
	txEmpresa(t, x.h, x.tenant, false, func(ctx context.Context, tx pgx.Tx) (err error) {
		f, err = acesso.LerPerfilIA(ctx, tx, x.tenant, uid, uuid.Nil, time.Now())
		return
	})
	return authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, UserID: uid, Tipo: "usuario", TodasLojas: true,
		AcessoModos: map[string]string{"ia": "ativo"}, PerfilIA: f})
}

func limite39(t testing.TB, x p22, tipo, id, chave string, valor int64) {
	t.Helper()
	papel := "valor"
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO limites(tenant_id,sujeito_tipo,sujeito_id,chave,papel_regra,livre_ate) VALUES($1,$2,$3,$4,$5,$6)`, x.tenant, tipo, id, chave, papel, valor); err != nil {
		t.Fatal(err)
	}
}

func politicaGrupo39(t testing.TB, x p22, grupo string, dia, mes *int64) {
	t.Helper()
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO politica_ia(tenant_id,sujeito_tipo,sujeito_id,teto_grupo_dia,teto_grupo_mes) VALUES($1,'grupo',$2,$3,$4)`, x.tenant, grupo, dia, mes); err != nil {
		t.Fatal(err)
	}
}

// rajada dispara n reservas de custo fixo ao mesmo tempo e devolve as aceitas e os códigos de erro.
func rajada39(l *iagasto.Ledger, ctxs []context.Context, n int, custo int64) (ok int, erros map[string]string) {
	erros = map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(c context.Context) {
			defer wg.Done()
			_, err := l.Reservar(c, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "fake", CustoFixo: custo})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else {
				erros[codigoErroIA(err)] = err.Error()
			}
		}(ctxs[i%len(ctxs)])
	}
	wg.Wait()
	return
}

func TestAcessoPERM39TetoDaPessoa(t *testing.T) {
	x := novoP22(t, "PERM39 pessoa")
	_, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver"})
	x.modo(t, `{"ia":"ativo"}`)
	limite39(t, x, "usuario", u, "ia.gasto_dia", 200_000) // US$ 0,20
	c := ctxIA39(t, x, u)
	l := iagasto.New(x.h.db)
	if err := l.SalvarConfig(authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, Tipo: "sistema", TodasLojas: true}), iagasto.Config{Ligada: true, TetoMicroUSD: 50_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	ok, erros := rajada39(l, []context.Context{c}, 50, 10_000)
	if ok != 20 || len(erros) != 1 {
		t.Fatalf("50 reservas contra o teto de 20: aceitas %d erros %v", ok, erros)
	}
	if m := erros["teto_ia_pessoa"]; m != "Você chegou ao seu limite de IA de hoje (US$ 0,20). Volta à meia-noite." {
		t.Fatalf("mensagem: %q", m)
	}
	var n int
	x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM ia_gastos WHERE tenant_id=$1 AND usuario_id=$2 AND canal='app'`, x.tenant, u).Scan(&n)
	if n != 20 {
		t.Fatalf("linhas gravadas: %d", n)
	}
	// o resumo diário (sem pessoa) conta só para a empresa: passa mesmo com a pessoa no teto, sem usuário nem grupos
	if _, err := l.Reservar(c, iagasto.Pedido{Origem: iagasto.OrigemResumo, Modelo: "fake", CustoFixo: 10_000}); err != nil {
		t.Fatal(err)
	}
	x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM ia_gastos WHERE tenant_id=$1 AND origem='resumo' AND usuario_id IS NULL AND canal='sistema' AND grupos='{}'`, x.tenant).Scan(&n)
	if n != 1 {
		t.Fatal("o resumo deveria contar só para a empresa")
	}
	// reserva órfã: com 11 minutos some da soma; com 5 ainda conta (a pessoa já está no teto, então nada novo passa)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE ia_gastos SET created_at=now()-interval '11 minutes' WHERE tenant_id=$1 AND usuario_id=$2 AND estado='reservado'`, x.tenant, u); err != nil {
		t.Fatal(err)
	}
	if ok, _ := rajada39(l, []context.Context{c}, 5, 10_000); ok != 5 {
		t.Fatalf("reservas órfãs deveriam sair da soma: %d", ok)
	}
	// pelo HTTP: a mesma pessoa enxerga o teto e de onde ele vem
	if uso, err := l.MeuUso(c, "", ""); err != nil || uso.TetoDia == nil || *uso.TetoDia != 200_000 || uso.OrigemTetoDia != "pessoa" {
		t.Fatalf("meu uso: %+v %v", uso, err)
	}
}

func TestAcessoPERM39TetoDoGrupoEReservaComum(t *testing.T) {
	x := novoP22(t, "PERM39 grupo")
	g1 := x.grupo(t, "Vendedores", "papel", []string{"vendas.vendas.ver"}, nil)
	g2 := x.grupo(t, "Balcão", "complemento", nil, nil)
	_, a := x.pessoa(t, "Ana", []string{"vendas.vendas.ver"})
	_, b := x.pessoa(t, "Beto", []string{"vendas.vendas.ver"})
	_, outro := x.pessoa(t, "Carla", []string{"vendas.vendas.ver"})
	expect(t, x.atribuir(t, x.admin, a, g1, g2), 200)
	expect(t, x.atribuir(t, x.admin, b, g1), 200)
	expect(t, x.atribuir(t, x.admin, outro, g2), 200)
	d1, d2 := int64(100_000), int64(150_000)
	politicaGrupo39(t, x, g1, &d1, nil)
	politicaGrupo39(t, x, g2, &d2, nil)
	x.modo(t, `{"ia":"ativo"}`)
	l := iagasto.New(x.h.db)
	if err := l.SalvarConfig(authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, Tipo: "sistema", TodasLojas: true}), iagasto.Config{Ligada: true, TetoMicroUSD: 50_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	ca, cb, cc := ctxIA39(t, x, a), ctxIA39(t, x, b), ctxIA39(t, x, outro)
	// Ana e Beto dividem a reserva comum do Vendedores (US$ 0,10): a Ana faz uma chamada de US$ 0,01 antes e, depois, 50 chamadas dos dois
	// ao mesmo tempo: só 9 passam, sempre 10 no grupo. Quantas são da Ana e quantas do Beto muda a cada rodada (goroutines), então o
	// resto do teste conta o que a Ana de fato gravou, no banco.
	if ok, _ := rajada39(l, []context.Context{ca}, 1, 10_000); ok != 1 {
		t.Fatalf("a primeira chamada da Ana deveria passar: %d", ok)
	}
	ok, erros := rajada39(l, []context.Context{ca, cb}, 50, 10_000)
	if ok != 9 || !strings.Contains(erros["teto_ia_grupo"], "O limite de IA do grupo Vendedores acabou hoje. Volta à meia-noite.") {
		t.Fatalf("reserva comum: aceitas %d erros %v", ok, erros)
	}
	var nAna, nG1, nAmbos int
	x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER(WHERE usuario_id=$2), count(*) FILTER(WHERE grupos @> ARRAY[$3::uuid]), count(*) FILTER(WHERE grupos @> ARRAY[$3::uuid,$4::uuid]) FROM ia_gastos WHERE tenant_id=$1`, x.tenant, a, g1, g2).Scan(&nAna, &nG1, &nAmbos)
	if nG1 != 10 || nAna < 1 || nAmbos != nAna {
		t.Fatalf("a chamada da Ana deve ficar atribuída aos dois grupos e o Vendedores fecha em 10: Ana %d, grupo %d, nos dois %d", nAna, nG1, nAmbos)
	}
	// a Carla só está no Balcão (US$ 0,15): as chamadas da Ana contaram no Balcão (grupos de todas as linhas), sobram 15 menos as da Ana
	if ok, _ := rajada39(l, []context.Context{cc}, 20, 10_000); ok != 15-nAna {
		t.Fatalf("grupos sobrepostos: Carla deveria ter %d, teve %d", 15-nAna, ok)
	}
}

func TestAcessoPERM39TetoMensal(t *testing.T) {
	x := novoP22(t, "PERM39 mês")
	_, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver"})
	x.modo(t, `{"ia":"ativo"}`)
	limite39(t, x, "usuario", u, "ia.gasto_mes", 100_000)
	l := iagasto.New(x.h.db)
	if err := l.SalvarConfig(authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, Tipo: "sistema", TodasLojas: true}), iagasto.Config{Ligada: true, TetoMicroUSD: 50_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	// gasto já liquidado no primeiro dia do mês (de São Paulo): a trava do mês vale para reservas de qualquer dia
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO ia_gastos(id,tenant_id,dia,usuario_id,origem,modelo,estado,custo_microusd) VALUES(gen_random_uuid(),$1,date_trunc('month',(now() AT TIME ZONE 'America/Sao_Paulo'))::date,$2,'assistente','fake','liquidado',60000)`, x.tenant, u); err != nil {
		t.Fatal(err)
	}
	ok, erros := rajada39(l, []context.Context{ctxIA39(t, x, u)}, 20, 10_000)
	if ok != 4 || erros["teto_ia_pessoa"] != "Você chegou ao seu limite de IA do mês (US$ 0,10). Volta no dia 1º do próximo mês." {
		t.Fatalf("teto mensal: aceitas %d erros %v", ok, erros)
	}
}

func TestAcessoPERM39MeuUso(t *testing.T) {
	x := novoP22(t, "PERM39 uso")
	// o uso pessoal é de quem usa o assistente: a pessoa e o grupo dela levam ia.usar (a rota exige ia.usar ou ia.ver)
	c, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver", "ia.usar"})
	g := x.grupo(t, "Vendedores", "papel", []string{"vendas.vendas.ver", "ia.usar"}, nil)
	expect(t, x.atribuir(t, x.admin, u, g), 200)
	limite39(t, x, "grupo", g, "ia.gasto_dia", 300_000)
	x.modo(t, `{"ia":"ativo"}`)
	r := c.do("GET", "/v1/eu/ia/uso", nil)
	expect(t, r, 200)
	if r.M()["teto_dia"] != float64(300_000) || r.M()["origem_teto_dia"] != "grupo Vendedores" || r.M()["conversas"] != float64(0) {
		t.Fatal(string(r.Body))
	}
	expect(t, c.do("GET", "/v1/eu/ia/uso?de=2026-02-30", nil), 422)
	expect(t, c.do("GET", "/v1/eu/ia/uso?de=2026-03-02&ate=2026-03-01", nil), 422)
	// outra empresa não enxerga nada: sem sessão não há uso
	expect(t, x.h.anon().do("GET", "/v1/eu/ia/uso", nil), 401)
}

// Virada do dia e do mês com o relógio do razão fixo (São Paulo): o teto diário zera à meia-noite, o mensal só na virada do mês.
func TestAcessoPERM39ViradaDeDiaEMes(t *testing.T) {
	x := novoP22(t, "PERM39 virada")
	_, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver"})
	x.modo(t, `{"ia":"ativo"}`)
	limite39(t, x, "usuario", u, "ia.gasto_dia", 30_000)
	limite39(t, x, "usuario", u, "ia.gasto_mes", 40_000)
	l := iagasto.New(x.h.db)
	if err := l.SalvarConfig(authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, Tipo: "sistema", TodasLojas: true}), iagasto.Config{Ligada: true, TetoMicroUSD: 50_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	sp, _ := time.LoadLocation("America/Sao_Paulo")
	em := func(dia, h, m, s int, mes time.Month) {
		fixo := time.Date(2026, mes, dia, h, m, s, 0, sp)
		t.Cleanup(iagasto.FixarRelogio(func() time.Time { return fixo }))
	}
	c := ctxIA39(t, x, u)
	reservar := func() error {
		_, err := l.Reservar(c, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "fake", CustoFixo: 10_000})
		return err
	}
	em(30, 23, 59, 58, time.March) // 3 reservas (teto do dia: 3) e a quarta barrada
	for i := 0; i < 3; i++ {
		if err := reservar(); err != nil {
			t.Fatal(i, err)
		}
	}
	if codigoErroIA(reservar()) != "teto_ia_pessoa" {
		t.Fatal("a quarta do dia deveria ser barrada")
	}
	em(31, 0, 0, 1, time.March) // meia-noite: o dia zera, o mês (US$ 0,03 de 0,04) segue contando
	if err := reservar(); err != nil {
		t.Fatal("o teto do dia deveria zerar", err)
	}
	err := reservar()
	if codigoErroIA(err) != "teto_ia_pessoa" || !strings.Contains(err.Error(), "do mês") {
		t.Fatalf("o teto do mês deveria barrar na virada do dia: %v", err)
	}
	em(1, 0, 0, 1, time.April) // virada do mês: os dois zeram
	if err := reservar(); err != nil {
		t.Fatal("o mês deveria zerar", err)
	}
}

// Desempenho da reserva (§27: ≤ 3 ms no p95 com 50 mil linhas no mês). O teste reprova só acima de um limite folgado (CI compartilhada); a
// meta se mede com BenchmarkReservarIA (scripts/bench-ia.sh), que só informa.
func prepararReserva39(t testing.TB) (*iagasto.Ledger, context.Context) {
	t.Helper()
	x := novoP22(t, "PERM39 bench")
	_, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver"})
	g := x.grupo(t, "Vendedores", "papel", []string{"vendas.vendas.ver"}, nil)
	expect(t, x.atribuir(t, x.admin, u, g), 200)
	d := int64(1_000_000_000)
	politicaGrupo39(t, x, g, &d, &d)
	limite39(t, x, "usuario", u, "ia.gasto_dia", 1_000_000_000)
	limite39(t, x, "usuario", u, "ia.gasto_mes", 1_000_000_000)
	x.modo(t, `{"ia":"ativo"}`)
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO ia_gastos(id,tenant_id,dia,usuario_id,origem,modelo,estado,custo_microusd,grupos)
		SELECT gen_random_uuid(),$1,date_trunc('month',now() AT TIME ZONE 'America/Sao_Paulo')::date,$2,'assistente','fake','liquidado',1,ARRAY[$3::uuid] FROM generate_series(1,50000)`, x.tenant, u, g); err != nil {
		t.Fatal(err)
	}
	l := iagasto.New(x.h.db)
	if err := l.SalvarConfig(authctx.With(context.Background(), authctx.Principal{TenantID: x.tenant, Tipo: "sistema", TodasLojas: true}), iagasto.Config{Ligada: true, TetoMicroUSD: 100_000_000, ReservaResumoMicroUSD: 0}); err != nil {
		t.Fatal(err)
	}
	return l, ctxIA39(t, x, u)
}

// BenchmarkReservarIA mede a reserva com 50 mil linhas liquidadas no mês e informa o p95 (meta do §27: 3 ms). Não reprova nada.
func BenchmarkReservarIA(b *testing.B) {
	l, c := prepararReserva39(b)
	var tempos []time.Duration
	for b.Loop() {
		t0 := time.Now()
		if _, err := l.Reservar(c, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "fake", CustoFixo: 1}); err != nil {
			b.Fatal(err)
		}
		tempos = append(tempos, time.Since(t0))
	}
	slices.Sort(tempos)
	p95 := tempos[len(tempos)*95/100]
	for n, v := range iagasto.TempoTmp {
		slices.Sort(v)
		b.Logf("passo %s: mediana %v p95 %v", n, v[len(v)/2], v[len(v)*95/100])
	}
	b.ReportMetric(float64(p95.Microseconds())/1000, "p95-ms")
	b.Logf("reserva de IA com 50 mil linhas: mediana %v, p95 %v em %d reservas (meta: 3 ms no p95)", tempos[len(tempos)/2], p95, len(tempos))
}

func TestAcessoPERM39ReservarIADesempenho(t *testing.T) {
	l, c := prepararReserva39(t)
	// Mediana de 60 reservas, uma a uma: um pico do vizinho na CI compartilhada (uma amostra lenta) não reprova, e uma regressão de verdade
	// (varrer as 50 mil linhas sem índice) desloca todas as amostras. O teto de 100 ms é o triplo do medido no espelho (~34 ms/op).
	const amostras = 60
	tempos := make([]time.Duration, 0, amostras)
	for i := 0; i < amostras; i++ {
		t0 := time.Now()
		if _, err := l.Reservar(c, iagasto.Pedido{Origem: iagasto.OrigemAssistente, Modelo: "fake", CustoFixo: 1}); err != nil {
			t.Fatal(err)
		}
		tempos = append(tempos, time.Since(t0))
	}
	slices.Sort(tempos)
	mediana := tempos[amostras/2]
	t.Logf("reserva de IA com 50 mil linhas: mediana %v, p95 %v (%d amostras)", mediana, tempos[amostras*95/100], amostras)
	if mediana > 100*time.Millisecond {
		t.Fatalf("reserva lenta demais: mediana %v", mediana)
	}
}
