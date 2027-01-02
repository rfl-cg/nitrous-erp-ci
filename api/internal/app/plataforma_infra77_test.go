package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/mail"
)

// Achados da revisão do INFRA-77.

// B2: um reinício não encerra o alerta do domínio antes de o item ser conferido de novo.
func TestInfra77AlertaDoDominioSobreviveAoReinicio(t *testing.T) {
	dns := &dnsFalso{semRede: map[string]bool{"exemplo-nitrous.com": true}}
	h, _ := setupDominio(t, true, dns)
	ctx := context.Background()
	execSys(t, h, `TRUNCATE plataforma_alertas`)
	execSys(t, h, `DELETE FROM plataforma_config WHERE chave IN ('resumo', 'resumo_ultimo')`)
	execSys(t, h, `INSERT INTO plataforma_alertas (chave, nivel, area, titulo, primeiro_em, ultimo_envio)
		VALUES ('dominio|email:spf', 'atencao', 'dominio', 'SPF do domínio de e-mail ausente', now(), now())`)
	s := h.app.Plataforma
	memoria := h.app.Mail.(*mail.Memoria)
	base := s.Now
	t.Cleanup(func() { s.Now = base })
	avisar := func(depois time.Duration) bool {
		t.Helper()
		s.Now = func() time.Time { return base().Add(depois) }
		defer func() { s.Now = base }()
		if err := s.Avisar(ctx); err != nil {
			t.Fatal(err)
		}
		var resolvido bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT resolvido_em IS NOT NULL FROM plataforma_alertas WHERE chave = 'dominio|email:spf'`).Scan(&resolvido); err != nil {
			t.Fatal(err)
		}
		return resolvido
	}
	conferir := func(depois time.Duration) {
		t.Helper()
		s.Now = func() time.Time { return base().Add(depois) }
		defer func() { s.Now = base }()
		if err := s.VerificarDominio(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if avisar(0) {
		t.Fatal("antes da primeira conferência, o alerta continua aberto")
	}
	conferir(time.Hour)
	if avisar(time.Hour) {
		t.Fatal("sem resposta do DNS, o alerta continua aberto")
	}
	delete(dns.semRede, "exemplo-nitrous.com")
	conferir(3 * time.Hour) // respondeu: continua sem SPF, e não é um episódio novo
	if avisar(3 * time.Hour) {
		t.Fatal("o problema continua")
	}
	for _, m := range memoria.Todas() {
		if m.Para == emailDono && strings.Contains(m.Corpo, "SPF do domínio") {
			t.Fatalf("o alerta já enviado não vai de novo: %s", m.Corpo)
		}
	}
	dns.txt = map[string][]string{"exemplo-nitrous.com": {"v=spf1 include:envio.test -all"}}
	conferir(5 * time.Hour)
	if !avisar(5 * time.Hour) {
		t.Fatal("o SPF conferido e correto encerra o alerta")
	}
}

// N9: «all» e «?all» também autorizam qualquer servidor.
func TestInfra77DominioSPFPermissivo(t *testing.T) {
	dns := &dnsFalso{txt: map[string][]string{}}
	h, dono := setupDominio(t, true, dns)
	s := h.app.Plataforma
	base := s.Now
	t.Cleanup(func() { s.Now = base })
	for i, c := range []struct{ final, quer string }{{"-all", "ok"}, {"~all", "ok"}, {"+all", "atencao"}, {"all", "atencao"}, {"?all", "atencao"}} {
		dns.txt["exemplo-nitrous.com"] = []string{"v=spf1 include:envio.test " + c.final}
		s.Now = func() time.Time { return base().Add(time.Duration(2*i) * time.Hour) }
		err := s.VerificarDominio(context.Background())
		s.Now = base
		if err != nil {
			t.Fatal(err)
		}
		var d plataforma.DominioConsole
		dono.do("GET", "/v1/plataforma/dominio", nil).JSON(&d)
		if len(d.Email) == 0 || d.Email[0].Situacao != c.quer {
			t.Errorf("%s: %+v, esperado %s", c.final, d.Email, c.quer)
		}
	}
}

// N8: a data do registro substitui a informada à mão.
func TestInfra77DominioUmaSoDataDeVencimento(t *testing.T) {
	h, dono := setupDominio(t, true, &dnsFalso{})
	execSys(t, h, `INSERT INTO plataforma_config (chave, valor) VALUES ('dominio_vence_em', '2020-01-01') ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor`)
	t.Cleanup(func() { execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'dominio_vence_em'`) })
	if err := h.app.Plataforma.VerificarDominio(context.Background()); err != nil {
		t.Fatal(err)
	}
	var v plataforma.VPS
	dono.do("GET", "/v1/plataforma/vps", nil).JSON(&v)
	achou := false
	for _, e := range v.Vencimentos {
		if e.Chave == "dominio" {
			achou = e.Dias != nil && *e.Dias == 10
		}
	}
	if !achou {
		t.Fatalf("vencimentos: %+v", v.Vencimentos)
	}
	var visao plataforma.VisaoGeral
	dono.do("GET", "/v1/plataforma/visao-geral", nil).JSON(&visao)
	doDominio := []string{}
	for _, a := range visao.Alertas {
		if strings.HasPrefix(a.Titulo, "Domínio ") || strings.HasPrefix(a.Titulo, "Registro do domínio") {
			doDominio = append(doDominio, a.Titulo)
		}
	}
	if len(doDominio) != 1 || doDominio[0] != "Registro do domínio próximo do vencimento" {
		t.Fatalf("alertas de vencimento do domínio: %v", doDominio)
	}
}

// manutencaoDeTeste cria uma manutenção que começou um minuto antes de t0 e devolve a rota dela e o medidor no relógio dado.
func manutencaoDeTeste(t *testing.T) (h *harness, dono *client, t0 time.Time, rota string, medir func(int), fora func(int) int) {
	t.Helper()
	h, dono = setupStatus(t)
	execSys(t, h, `TRUNCATE plataforma_disponibilidade`)
	execSys(t, h, `DELETE FROM plataforma_avisos`)
	s := h.app.Plataforma
	base := s.Now
	t.Cleanup(func() { s.Now = base })
	t0 = base().Truncate(time.Minute) // os meses são somados: a virada do mês não muda o resultado
	var st plataforma.StatusConsole
	r := dono.do("POST", "/v1/plataforma/status/incidentes", map[string]any{"tipo": "manutencao", "titulo": "Atualização do banco", "texto": "O sistema ficará em consulta.",
		"componentes": []string{"sistema"}, "inicio": t0.Add(-time.Minute).In(br.Local()).Format("2006-01-02T15:04"), "motivo": "janela combinada"})
	expect(t, r, 201)
	r.JSON(&st)
	rota = "/v1/plataforma/status/incidentes/" + st.Incidentes[0].ID.String()
	medir = func(minuto int) {
		t.Helper()
		s.Now = func() time.Time { return t0.Add(time.Duration(minuto) * time.Minute) }
		defer func() { s.Now = base }()
		if err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// minutos fora, somados os meses, com o relógio no minuto dado
	fora = func(minuto int) (n int) {
		t.Helper()
		s.Now = func() time.Time { return t0.Add(time.Duration(minuto) * time.Minute) }
		defer func() { s.Now = base }()
		var st plataforma.StatusConsole
		r := dono.do("GET", "/v1/plataforma/status", nil)
		expect(t, r, 200)
		r.JSON(&st)
		for _, m := range st.Disponibilidade {
			n += m.MinutosFora
		}
		return n
	}
	return
}

// B3: excluir uma manutenção registrada por engano não transforma o tempo medido em indisponibilidade. N12: e retira a faixa.
func TestInfra77ManutencaoExcluidaNaoViraIndisponibilidade(t *testing.T) {
	h, dono, t0, rota, medir, fora := manutencaoDeTeste(t)
	for m := range 3 {
		medir(m)
	}
	outro, _ := h.empresa("Empresa Comum Excluida")
	expect(t, dono.do("POST", rota+"/aviso", map[string]any{"termina_em": t0.Add(24 * time.Hour).In(br.Local()).Format("2006-01-02T15:04"), "motivo": "avisar as empresas"}), 200)
	expect(t, dono.do("POST", rota+"/apagar", map[string]any{"motivo": "registrada por engano"}), 200)
	var a []plataforma.AvisoERP
	outro.do("GET", "/v1/avisos-plataforma", nil).JSON(&a)
	if len(a) != 0 {
		t.Fatalf("faixa depois de excluir: %+v", a)
	}
	if n := fora(2); n != 0 {
		t.Fatalf("minutos fora depois de excluir: %d", n)
	}
	// N12: três minutos depois, os dois sem medição contam
	medir(5)
	if n := fora(5); n != 2 {
		t.Fatalf("intervalo de 3 minutos: %d minutos fora, esperado 2", n)
	}
}

// N4: a manutenção deixa de cobrir falha depois do fim anunciado na faixa.
func TestInfra77ManutencaoTerminaNoFimDaFaixa(t *testing.T) {
	_, dono, t0, rota, medir, fora := manutencaoDeTeste(t)
	expect(t, dono.do("POST", rota+"/aviso", map[string]any{"termina_em": t0.Add(30 * time.Minute).In(br.Local()).Format("2006-01-02T15:04"), "motivo": "avisar as empresas"}), 200)
	medir(0)
	medir(60) // uma hora sem medição: os primeiros 30 minutos estão na manutenção
	if n := fora(60); n < 29 || n > 31 {
		t.Fatalf("minutos fora depois do fim anunciado: %d, esperado 30", n)
	}
}

// N5: atualizar a manutenção sem encerrar atualiza o texto da faixa.
func TestInfra77AtualizacaoDaManutencaoChegaAFaixa(t *testing.T) {
	h, dono, t0, rota, _, _ := manutencaoDeTeste(t)
	outro, _ := h.empresa("Empresa Comum Faixa")
	expect(t, dono.do("POST", rota+"/aviso", map[string]any{"termina_em": t0.Add(48 * time.Hour).In(br.Local()).Format("2006-01-02T15:04"), "motivo": "avisar as empresas"}), 200)
	expect(t, dono.do("POST", rota+"/atualizacoes", map[string]any{"texto": "Adiada para amanhã.", "motivo": "mudança de data"}), 200)
	var a []plataforma.AvisoERP
	outro.do("GET", "/v1/avisos-plataforma", nil).JSON(&a)
	if len(a) != 1 || !strings.HasPrefix(a[0].Texto, "Manutenção programada com início em ") || !strings.HasSuffix(a[0].Texto, "Adiada para amanhã.") {
		t.Fatalf("faixa: %+v", a)
	}
}

// B1: depois de um backup sob demanda, o próximo pedido só vale passados 30 minutos.
func TestInfra77BackupSobDemandaTemIntervalo(t *testing.T) {
	pasta := pastaDePedidos(t)
	h, dono := setupBanco(t, pasta)
	agora := h.app.Plataforma.Now()
	corpo := map[string]any{"tipo": "backup", "motivo": "antes de uma mudança grande"}
	gravarRetorno(t, pasta, "rotina", agora, true)
	gravarRetorno(t, pasta, "resultado-backup", agora.Add(-29*time.Minute), true)
	r := dono.do("POST", "/v1/plataforma/banco/pedidos", corpo)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "30 minutos") {
		t.Fatalf("%s", r.Body)
	}
	gravarRetorno(t, pasta, "resultado-backup", agora.Add(-31*time.Minute), true)
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", corpo), 202)
}

// N11: o crescimento mostra quem mais cresceu, mesmo fora das 8 maiores.
func TestInfra77CrescimentoIncluiEmpresaPequena(t *testing.T) {
	h, dono := setupBanco(t, "")
	ctx := context.Background()
	for i := range 10 {
		h.empresa(fmt.Sprintf("Empresa de Crescimento %d", i))
	}
	if err := h.app.Plataforma.FotografarTamanhos(ctx); err != nil {
		t.Fatal(err)
	}
	var b plataforma.Banco
	dono.do("GET", "/v1/plataforma/banco", nil).JSON(&b)
	maiores := map[string]bool{}
	for _, e := range b.PorEmpresa {
		maiores[e.ID.String()] = true
	}
	var alvo string
	// só empresas que existem: a estimativa também soma linhas cuja empresa já foi excluída, e essas não aparecem na tela
	rows, err := h.db.Sys.Query(ctx, `SELECT t.empresa_id::text FROM plataforma_empresa_tamanho t
		JOIN tenants e ON e.id = t.empresa_id ORDER BY t.bytes, t.empresa_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		if alvo == "" && !maiores[id] {
			alvo = id
		}
	}
	rows.Close()
	if alvo == "" {
		t.Fatal("faltou uma empresa fora das 8 maiores")
	}
	// ontem as outras eram maiores do que hoje e a pequena não tinha nada
	execSys(t, h, `UPDATE plataforma_empresa_tamanho SET dia = dia - 1, bytes = bytes * 2`)
	execSys(t, h, `UPDATE plataforma_empresa_tamanho SET bytes = 0 WHERE empresa_id = '`+alvo+`'`)
	dono.do("GET", "/v1/plataforma/banco", nil).JSON(&b)
	if len(b.Crescimento) == 0 || b.Crescimento[0].ID.String() != alvo {
		t.Fatalf("crescimento: %+v", b.Crescimento)
	}
}
