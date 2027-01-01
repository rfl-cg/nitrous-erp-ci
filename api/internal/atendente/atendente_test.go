package atendente

import (
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"nitrous/api/internal/conversa"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/whatsapp"
)

func TestExtrairFiltra(t *testing.T) {
	corpo := func(evento, instancia, jid string, fromMe bool, id, texto string) []byte {
		f := "false"
		if fromMe {
			f = "true"
		}
		return []byte(`{"event":"` + evento + `","instance":"` + instancia + `","data":{"key":{"remoteJid":"` + jid + `","fromMe":` + f + `,"id":"` + id + `"},"message":{"conversation":"` + texto + `"}}}`)
	}
	casos := []struct {
		nome  string
		corpo []byte
		n     int
	}{
		{"individual", corpo("messages.upsert", "nitrous", "5571999991234@s.whatsapp.net", false, "A1", "oi"), 1},
		{"evento em maiúsculas", corpo("MESSAGES_UPSERT", "nitrous", "5571999991234@s.whatsapp.net", false, "A2", "oi"), 1},
		{"grupo", corpo("messages.upsert", "nitrous", "120363@g.us", false, "A3", "oi"), 0},
		{"status", corpo("messages.upsert", "nitrous", "status@broadcast", false, "A4", "oi"), 0},
		{"mensagem nossa", corpo("messages.upsert", "nitrous", "5571999991234@s.whatsapp.net", true, "A5", "oi"), 0},
		{"outra instância", corpo("messages.upsert", "outra", "5571999991234@s.whatsapp.net", false, "A6", "oi"), 0},
		{"outro evento", corpo("messages.update", "nitrous", "5571999991234@s.whatsapp.net", false, "A7", "oi"), 0},
		{"sem id", corpo("messages.upsert", "nitrous", "5571999991234@s.whatsapp.net", false, "", "oi"), 0},
		{"número de fora do Brasil", corpo("messages.upsert", "nitrous", "14155550123@s.whatsapp.net", false, "A8", "oi"), 0},
		{"lixo", []byte(`não é json`), 0},
	}
	for _, c := range casos {
		if got := Extrair(c.corpo, "nitrous", time.Now()); len(got) != c.n {
			t.Errorf("%s: %d mensagens, esperava %d", c.nome, len(got), c.n)
		}
	}
	m := Extrair(corpo("messages.upsert", "nitrous", "5571999991234@s.whatsapp.net", false, "B1", "Estoque da camisa?"), "nitrous", time.Now())
	if len(m) != 1 || m[0].Numero != "+5571999991234" || m[0].Texto != "Estoque da camisa?" || m[0].ID != "B1" {
		t.Fatalf("mensagem: %+v", m)
	}
}

func TestExtrairRemetenteLid(t *testing.T) {
	// remetente @lid: usa o número real quando a Evolution informa
	m := Extrair([]byte(`{"event":"messages.upsert","instance":"i","data":{"key":{"remoteJid":"99@lid","remoteJidAlt":"5571999991234@s.whatsapp.net","fromMe":false,"id":"L1"},"message":{"conversation":"oi"}}}`), "i", time.Now())
	if len(m) != 1 || m[0].Numero != "+5571999991234" {
		t.Fatalf("lid: %+v", m)
	}
}

func TestParaWhatsApp(t *testing.T) {
	app := "https://erp.nitrous.test"
	got := paraWhatsApp("## Estoque\n**Camisa**: 10\nVeja [aqui](https://evil.example/x?d=1) e https://evil.example/y e https://erp.nitrous.test/estoque/1.\n\n\n\nFim", app)
	if strings.Contains(got, "evil.example") || strings.Contains(got, "**") || strings.Contains(got, "##") {
		t.Fatalf("sobrou Markdown ou link de fora: %q", got)
	}
	if !strings.Contains(got, "*Camisa*: 10") || !strings.Contains(got, "https://erp.nitrous.test/estoque/1") || strings.Contains(got, "\n\n\n") {
		t.Fatalf("formato: %q", got)
	}
	if !strings.Contains(got, "Veja aqui") {
		t.Fatalf("o texto do link some junto: %q", got)
	}
}

func TestDividir(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 400; i++ {
		b.WriteString("linha de resposta numero ")
		b.WriteString(strconv.Itoa(i))
		b.WriteString("\n")
	}
	partes := dividir(b.String())
	if len(partes) < 5 {
		t.Fatalf("esperava várias partes, veio %d", len(partes))
	}
	juntas := ""
	for _, p := range partes {
		if utf8.RuneCountInString(p) > tamanhoMensagem {
			t.Fatalf("parte grande demais: %d", utf8.RuneCountInString(p))
		}
		juntas += p + "\n"
	}
	if strings.Count(juntas, "linha de resposta") != 400 {
		t.Fatal("perdeu linhas na divisão")
	}
	if len(dividir("curto")) != 1 || len(dividir("   ")) != 0 {
		t.Fatal("curto e vazio")
	}
}

func TestLimpaCartao(t *testing.T) {
	if got := limpa("Cliente\nSIM\r\n confirme\t tudo"); strings.ContainsAny(got, "\n\r\t") {
		t.Fatalf("quebras sobraram: %q", got)
	}
	for in, want := range map[string]string{"Sim!": "sim", " NÃO. ": "nao", "Confirmo": "confirmo"} {
		if normaliza(in) != want {
			t.Errorf("normaliza(%q) = %q", in, normaliza(in))
		}
	}
}

func TestExtrairIdadeEInstancia(t *testing.T) {
	agora := time.Unix(1_800_000_000, 0)
	corpo := func(ts string) []byte {
		return []byte(`{"event":"messages.upsert","instance":"nitrous","data":{"key":{"remoteJid":"5571999991234@s.whatsapp.net","fromMe":false,"id":"T1"},"message":{"conversation":"oi"}` + ts + `}}`)
	}
	for nome, c := range map[string]struct {
		ts string
		n  int
	}{
		"sem timestamp":       {"", 1},
		"agora":               {`,"messageTimestamp":1800000000`, 1},
		"4 minutos":           {`,"messageTimestamp":1799999760`, 1},
		"6 minutos":           {`,"messageTimestamp":1799999640`, 0},
		"texto, antigo":       {`,"messageTimestamp":"1799990000"`, 0},
		"objeto low, antigo":  {`,"messageTimestamp":{"low":1799990000,"high":0,"unsigned":true}`, 0},
		"objeto low, recente": {`,"messageTimestamp":{"low":1799999990,"high":0}`, 1},
		"valor sem sentido":   {`,"messageTimestamp":"abc"`, 1},
	} {
		if got := Extrair(corpo(c.ts), "nitrous", agora); len(got) != c.n {
			t.Errorf("%s: %d mensagens, esperava %d", nome, len(got), c.n)
		}
	}
	// sem nome de instância nada passa
	if got := Extrair(corpo(""), "", agora); len(got) != 0 {
		t.Errorf("instância vazia deve ignorar tudo: %d", len(got))
	}
}

func TestAtivoExigeInstancia(t *testing.T) {
	prov := &whatsapp.Simulado{}
	if (&Service{cfg: Config{Segredo: "x", Instancia: "nitrous"}, prov: prov}).Ativo() != true {
		t.Fatal("com segredo, instância e provedor fica ativo")
	}
	if (&Service{cfg: Config{Segredo: "x", Instancia: ""}, prov: prov}).Ativo() {
		t.Fatal("instância vazia desliga o atendente")
	}
}

func TestSoSimCompletoConfirma(t *testing.T) {
	for in, want := range map[string]bool{"sim": true, "Sim!": true, "confirmar": true, "confirmo": true, "s": false, "S": false, "sim 2": true, "s 1": false} {
		palavra, resto, _ := strings.Cut(normaliza(in), " ")
		got := eSim(palavra, resto)
		if got != want {
			t.Errorf("%q: %v, esperava %v", in, got, want)
		}
	}
}

func TestExtrairNotaDeVoz(t *testing.T) {
	corpo := []byte(`{"event":"messages.upsert","instance":"nitrous","data":{"key":{"remoteJid":"5571999991234@s.whatsapp.net","fromMe":false,"id":"V1"},"message":{"audioMessage":{"seconds":7,"ptt":true}}}}`)
	m := Extrair(corpo, "nitrous", time.Now())
	if len(m) != 1 || !m[0].Audio || m[0].AudioSeg != 7 || m[0].Texto != "" {
		t.Fatalf("nota de voz: %+v", m)
	}
}

func TestVarrerApagaListaEAudioVencidos(t *testing.T) {
	agora := time.Unix(1_800_000_000, 0)
	s := New(nil, nil, nil, &whatsapp.Simulado{}, Config{})
	s.Agora = func() time.Time { return agora }
	a, b := candidato{}, candidato{}
	a.TenantID, a.UserID = uuid.New(), uuid.New()
	b.TenantID, b.UserID = uuid.New(), a.UserID // mesma pessoa em outra empresa
	s.audios[chaveDe(a)] = &audioPendente{texto: "oi", expira: agora.Add(5 * time.Minute)}
	s.menus[chaveDe(b)] = &menuConversa{expira: agora.Add(30 * time.Minute)}
	if len(s.audios) != 1 || chaveDe(a) == chaveDe(b) {
		t.Fatal("a chave inclui a empresa")
	}
	s.Agora = func() time.Time { return agora.Add(6 * time.Minute) }
	s.Varrer()
	if len(s.audios) != 0 || len(s.menus) != 1 {
		t.Fatalf("áudio vencido sai, lista ainda vale: %d %d", len(s.audios), len(s.menus))
	}
	s.Agora = func() time.Time { return agora.Add(31 * time.Minute) }
	s.Varrer()
	if len(s.menus) != 0 {
		t.Fatal("lista vencida sai")
	}
}

// A quantidade do carrinho sai como no app (sem zeros à direita, com vírgula): «10» não vira «1» (br.Quantidade, DUP-91).
func TestCartaoDeConversaEscreveQuantidade(t *testing.T) {
	out := conversa.ComandoOutput{Cartoes: []conversa.Cartao{{Tipo: conversa.TipoCarrinho, Linhas: []conversa.CartaoLinha{
		{Nome: "Arroz", Unidade: "UN", Quantidade: "10", Subtotal: "R$ 100,00"},
		{Nome: "Feijão", Unidade: "KG", Quantidade: "1.5000", Subtotal: "R$ 15,00"},
	}, Total: "R$ 115,00"}}}
	txt, _ := cartoesEmTextoConversa(out, "")
	if !strings.Contains(txt, "- 10 UN Arroz") || !strings.Contains(txt, "- 1,5 KG Feijão") {
		t.Fatalf("quantidades: %q", txt)
	}
}

// PERM-37 (§23.12, Q34): a resposta de WhatsApp fora do perfil sai uma vez por dia por número (fuso de Brasília) e reinicia no dia seguinte.
func TestAcessoPERM37DedupeRecusaPorNumeroEDia(t *testing.T) {
	s := New(nil, nil, nil, &whatsapp.Simulado{}, Config{Segredo: "s", Instancia: "i"})
	agora := time.Date(2026, 12, 21, 23, 50, 0, 0, br.Fuso) // 2026-12-22T02:50Z, mas ainda dia 21 em Brasília
	s.Agora = func() time.Time { return agora }

	if !s.deveAvisarRecusaDia("+5571988880001") {
		t.Fatal("primeira recusa do dia deveria avisar")
	}
	if s.deveAvisarRecusaDia("+5571988880001") {
		t.Fatal("segunda recusa no mesmo dia deveria silenciar")
	}
	if !s.deveAvisarRecusaDia("+5571988880002") {
		t.Fatal("outro número no mesmo dia deveria receber o próprio aviso")
	}

	// vira a meia-noite em Brasília: reinicia
	agora = time.Date(2026, 12, 22, 0, 1, 0, 0, br.Fuso)
	if !s.deveAvisarRecusaDia("+5571988880001") {
		t.Fatal("recusa no dia seguinte deveria voltar a avisar")
	}
	if s.deveAvisarRecusaDia("+5571988880001") {
		t.Fatal("repetição no dia seguinte deveria silenciar")
	}
	s.Varrer()
	if len(s.recusasDia) != 1 {
		t.Fatalf("Varrer deveria manter só os registros do dia atual, tinha %d", len(s.recusasDia))
	}
}
