package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/iam"
)

// grade com os dias e as faixas [de, ate) (faixa = meia hora, 0 = 00:00).
func gradeDe(dias []int, de, ate int) string {
	b := []byte(strings.Repeat("0", iam.GradeTotal))
	for _, d := range dias {
		for f := de; f < ate; f++ {
			b[d*iam.GradeFaixas+f] = '1'
		}
	}
	return string(b)
}

// editavel tira da ficha lida os campos que só existem na leitura.
func editavel(f map[string]any) map[string]any {
	for _, k := range []string{"id", "codigo", "criado_em", "atualizado_em", "codigo_gerente_definido"} {
		delete(f, k)
	}
	return f
}

func novoFuncionarioGrade(t *testing.T, admin *client, loja, nome, grade string, encerrar bool) (id, email string) {
	t.Helper()
	email = fmt.Sprintf("%s%d@nitrous.test", strings.ToLower(nome), seq.Add(1))
	grupo := grupoID(t, admin, "Administração")
	r := admin.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{loja},
		"grade_horario": grade, "encerrar_fora_horario": encerrar,
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "senha-da-grade-1"}})
	expect(t, r, 201)
	return r.M()["id"].(string), email
}

func TestHorarioGradeSalvaELeSemPerda(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Horario Grade")
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)

	g := gradeDe([]int{1, 2, 3, 4, 5}, 17, 24) // 08:30 às 12:00
	fid, _ := novoFuncionarioGrade(t, admin, loja, "Ana", g, false)
	var f map[string]any
	admin.do("GET", "/v1/funcionarios/"+fid, nil).JSON(&f)
	if f["grade_horario"] != g {
		t.Fatalf("a grade lida difere da gravada")
	}
	hr := f["horario"].(map[string]any)
	if hr["entrada"] != "08:30" || hr["saida"] != "12:00" || len(hr["dias"].([]any)) != 5 {
		t.Fatalf("resumo no formato antigo: %v", hr)
	}

	// grade inválida
	editavel(f)["grade_horario"] = "10"
	expect(t, admin.do("PUT", "/v1/funcionarios/"+fid, f), 422)

	// formato antigo ainda funciona e vira grade (08:30 às 18:00, almoço 12:00 às 13:00, seg a sex)
	delete(f, "grade_horario")
	f["horario"] = map[string]any{"entrada": "08:30", "inicio_almoco": "12:00", "fim_almoco": "13:00", "saida": "18:00", "dias": []int{1, 2, 3, 4, 5}}
	expect(t, admin.do("PUT", "/v1/funcionarios/"+fid, f), 200)
	admin.do("GET", "/v1/funcionarios/"+fid, nil).JSON(&f)
	editavel(f)
	if esperado := iam.GradeDeLegado(8*60+30, 12*60, 13*60, 18*60, 0b0111110); f["grade_horario"] != esperado {
		t.Fatalf("grade a partir do formato antigo difere")
	}

	// um cliente que devolve só o formato antigo, sem mexer nele, não apaga uma grade que o formato antigo não descreve
	pintada := gradeDe([]int{6}, 16, 24) + "" // sábado só de manhã
	pintada = gradeDe([]int{1}, 16, 20)[:iam.GradeFaixas*6] + pintada[iam.GradeFaixas*6:]
	delete(f, "horario")
	f["grade_horario"] = pintada
	expect(t, admin.do("PUT", "/v1/funcionarios/"+fid, f), 200)
	admin.do("GET", "/v1/funcionarios/"+fid, nil).JSON(&f)
	editavel(f)
	if f["grade_horario"] != pintada {
		t.Fatalf("grade pintada não voltou igual")
	}
	hor := f["horario"]
	delete(f, "grade_horario")
	f["horario"] = hor
	expect(t, admin.do("PUT", "/v1/funcionarios/"+fid, f), 200)
	var g2 map[string]any
	admin.do("GET", "/v1/funcionarios/"+fid, nil).JSON(&g2)
	if g2["grade_horario"] != pintada {
		t.Fatalf("o formato antigo devolvido sem mudança apagou a grade")
	}

	// quem não é administrador não altera a grade
	rh, _ := usuarioNoGrupo(t, h, admin, "RH Grade", []string{"cadastros.funcionarios.ver", "cadastros.funcionarios.editar"})
	var ficha map[string]any
	rh.do("GET", "/v1/funcionarios/"+fid, nil).JSON(&ficha)
	editavel(ficha)
	ficha["grade_horario"] = iam.GradeSempre
	expect(t, rh.do("PUT", "/v1/funcionarios/"+fid, ficha), 403)
	ficha["grade_horario"] = pintada
	ficha["encerrar_fora_horario"] = true
	expect(t, rh.do("PUT", "/v1/funcionarios/"+fid, ficha), 403)
}

// O administrador não pode zerar a grade do próprio cadastro (ficaria sem entrar); a de outra pessoa pode.
func TestHorarioGradeNaoZeraAProprio(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Horario Proprio")
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	admin.do("GET", "/v1/funcionarios", nil).JSON(&lista)
	if len(lista.Items) == 0 {
		t.Fatal("sem funcionário do administrador")
	}
	fid := lista.Items[0]["id"].(string)
	var f map[string]any
	admin.do("GET", "/v1/funcionarios/"+fid, nil).JSON(&f)
	if f["proprio"] != true {
		t.Fatalf("esperava o cadastro do próprio administrador: %v", f["proprio"])
	}
	delete(f, "proprio")
	editavel(f)
	f["grade_horario"] = strings.Repeat("0", iam.GradeTotal)
	r := admin.do("PUT", "/v1/funcionarios/"+fid, f)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "grade_horario") {
		t.Fatalf("o 422 deveria apontar grade_horario: %s", r.Body)
	}
	f["grade_horario"] = gradeDe([]int{1}, 16, 36)
	expect(t, admin.do("PUT", "/v1/funcionarios/"+fid, f), 200)
}

// A conversão da migration 0205 (SQL) e a do serviço (Go) dão a mesma grade.
func TestHorarioGradeMigracaoIgualAoGo(t *testing.T) {
	h := setup(t)
	casos := []struct {
		e, ia, fa, s string
		dias         int16
	}{
		{"00:00", "12:00", "12:00", "23:59", 127}, {"08:30", "12:00", "13:00", "18:00", 62}, {"08:15", "12:15", "13:15", "17:45", 0b1000001},
		{"09:00", "13:00", "12:00", "17:59", 62}, {"00:00", "00:00", "00:00", "00:01", 0}, {"07:00", "11:30", "13:00", "22:00", 127},
	}
	min := func(s string) int { var a, b int; fmt.Sscanf(s, "%d:%d", &a, &b); return a*60 + b }
	for _, c := range casos {
		var sql string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT app_grade_legado($1::time, $2::time, $3::time, $4::time, $5::smallint)`, c.e, c.ia, c.fa, c.s, c.dias).Scan(&sql); err != nil {
			t.Fatal(err)
		}
		if go_ := iam.GradeDeLegado(min(c.e), min(c.ia), min(c.fa), min(c.s), c.dias); sql != go_ {
			t.Errorf("%+v: SQL e Go divergem", c)
		}
	}
}

func TestHorarioGradeAplicaEEncerraSessoes(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Horario Encerra")
	var me map[string]any
	admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	g := gradeDe([]int{1}, 17, 24) // segunda, 08:30 às 12:00
	_, ana := novoFuncionarioGrade(t, admin, loja, "AnaSem", g, false)
	_, beto := novoFuncionarioGrade(t, admin, loja, "BetoEnc", g, true)

	brt := time.FixedZone("BRT", -3*3600)
	// Segunda-feira bem no futuro: o banco compara a validade das sessões com o relógio dele, e uma data fixa próxima venceria sozinha.
	seg := func(hh, mm int) time.Time { return time.Date(2036, 12, 1, hh, mm, 0, 0, brt) }
	relogio := func(at time.Time) { h.app.IAM.Now = func() time.Time { return at } }
	entrar := func(email string) resp {
		return h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-da-grade-1"})
	}
	renovar := func(rt any) resp {
		return h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt})
	}

	// a regra: a faixa de meia hora decide, sem arredondar (08:30 abre; 08:29 não; 11:59 vale; 12:00 fecha)
	for _, c := range []struct {
		at time.Time
		st int
	}{{seg(8, 29), 401}, {seg(8, 30), 200}, {seg(11, 59), 200}, {seg(12, 0), 401}, {time.Date(2036, 12, 2, 9, 0, 0, 0, brt), 401}} {
		relogio(c.at)
		if r := entrar(ana); r.Status != c.st {
			t.Errorf("login às %s: %d, esperava %d (%s)", c.at.Format("Mon 15:04"), r.Status, c.st, r.Body)
		} else if c.st == 401 && !strings.Contains(string(r.Body), "dia ou horário") {
			t.Errorf("mensagem de horário: %s", r.Body)
		}
	}

	// sem a opção, a sessão fica de pé: fora do horário só recusa; dentro, volta a renovar
	relogio(seg(11, 50))
	rt := entrar(ana).M()["refresh_token"]
	relogio(seg(12, 5))
	expect(t, renovar(rt), 401)
	relogio(seg(11, 55))
	expect(t, renovar(rt), 200)

	// com a opção, o aviso vem no /auth/me (fim da janela) e sair do horário derruba a sessão
	relogio(seg(11, 40))
	r := entrar(beto)
	expect(t, r, 200)
	b := &client{h: h, token: r.M()["access_token"].(string)}
	var meb map[string]any
	b.do("GET", "/v1/auth/me", nil).JSON(&meb)
	if meb["horario_encerra_em"] != seg(12, 0).UTC().Format(time.RFC3339) && meb["horario_encerra_em"] != seg(12, 0).Format(time.RFC3339) {
		t.Errorf("horario_encerra_em = %v", meb["horario_encerra_em"])
	}
	var mea map[string]any
	relogio(seg(11, 40))
	ra := entrar(ana)
	expect(t, ra, 200)
	(&client{h: h, token: ra.M()["access_token"].(string)}).do("GET", "/v1/auth/me", nil).JSON(&mea)
	if _, tem := mea["horario_encerra_em"]; tem {
		t.Errorf("sem a opção não há aviso de fim de horário")
	}

	// 1) requisição fora do horário: recusada e revoga
	relogio(seg(11, 50))
	rt1 := entrar(beto).M()["refresh_token"]
	tok1 := &client{h: h, token: entrar(beto).M()["access_token"].(string)}
	relogio(seg(12, 2)) // o token de acesso dura 15 minutos
	expect(t, tok1.do("GET", "/v1/auth/me", nil), 401)
	relogio(seg(11, 55))
	expect(t, renovar(rt1), 401)

	// 2) renovação fora do horário: recusada e revoga, mesmo quando o horário volta
	relogio(seg(11, 50))
	rt2 := entrar(beto).M()["refresh_token"]
	relogio(seg(12, 5))
	expect(t, renovar(rt2), 401)
	relogio(seg(11, 55))
	expect(t, renovar(rt2), 401)

	// 3) rotina de minuto em minuto: encerra sem ninguém pedir nada
	relogio(seg(11, 50))
	rt3 := entrar(beto).M()["refresh_token"]
	relogio(seg(11, 59))
	if n, err := h.app.IAM.EncerrarForaDoHorario(context.Background()); err != nil || n != 0 {
		t.Fatalf("dentro do horário a rotina não encerra nada: n=%d err=%v", n, err)
	}
	relogio(seg(12, 1))
	if n, err := h.app.IAM.EncerrarForaDoHorario(context.Background()); err != nil || n == 0 {
		t.Fatalf("a rotina deveria encerrar as sessões do Beto: n=%d err=%v", n, err)
	}
	relogio(seg(11, 55))
	expect(t, renovar(rt3), 401)
	// a sem opção (Ana) segue com a sessão
	relogio(seg(11, 50))
	rtAna := entrar(ana).M()["refresh_token"]
	relogio(seg(12, 1))
	if _, err := h.app.IAM.EncerrarForaDoHorario(context.Background()); err != nil {
		t.Fatal(err)
	}
	relogio(seg(11, 55))
	expect(t, renovar(rtAna), 200)
}
