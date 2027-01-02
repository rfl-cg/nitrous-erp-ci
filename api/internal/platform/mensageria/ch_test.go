package mensageria

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSilencioAtravessaAMeiaNoite(t *testing.T) {
	r := regrasCanal{inicio: "21:00", fim: "08:00"}
	brt := time.FixedZone("BRT", -3*3600)
	casos := []struct {
		hora   string
		dentro bool
		fim    string // quando termina, se dentro
	}{
		{"2026-12-01 20:59", false, ""},
		{"2026-12-01 21:00", true, "2026-12-02 08:00"},
		{"2026-12-01 23:30", true, "2026-12-02 08:00"},
		{"2026-12-02 00:10", true, "2026-12-02 08:00"},
		{"2026-12-02 07:59", true, "2026-12-02 08:00"},
		{"2026-12-02 08:00", false, ""},
		{"2026-12-02 12:00", false, ""},
	}
	for _, c := range casos {
		now, _ := time.ParseInLocation("2006-01-02 15:04", c.hora, brt)
		dentro, fim := r.emSilencio(now)
		if dentro != c.dentro {
			t.Errorf("%s: dentro=%v, esperava %v", c.hora, dentro, c.dentro)
		}
		if dentro {
			if want, _ := time.ParseInLocation("2006-01-02 15:04", c.fim, brt); !fim.Equal(want) {
				t.Errorf("%s: termina %v, esperava %v", c.hora, fim, want)
			}
		}
	}
	// no mesmo dia (12:00 às 13:00) e sem silêncio
	if d, _ := (regrasCanal{inicio: "12:00", fim: "13:00"}).emSilencio(time.Date(2026, 12, 1, 15, 30, 0, 0, time.UTC)); !d { // 12:30 em Brasília
		t.Error("12:30 BRT está dentro de 12:00-13:00")
	}
	if d, _ := (regrasCanal{}).emSilencio(time.Now()); d {
		t.Error("sem horário não há silêncio")
	}
}

func TestAplicarRegras(t *testing.T) {
	s := func(v string) *string { return &v }
	r := regrasPadrao()
	r.aplicar(CanalMensagemInput{SilencioInicio: s("21:00"), SilencioFim: s("08:00")})
	if r.inicio != "21:00" || r.fim != "08:00" || r.dia != 300 || r.contato != 3 {
		t.Fatalf("%+v", r)
	}
	r.aplicar(CanalMensagemInput{}) // omitido mantém
	if r.inicio != "21:00" {
		t.Fatal("omitido deve manter")
	}
	r.aplicar(CanalMensagemInput{SilencioFim: s("")}) // só um lado: vira sem silêncio
	if r.inicio != "" || r.fim != "" {
		t.Fatalf("meio silêncio não vale: %+v", r)
	}
	r.aplicar(CanalMensagemInput{SilencioInicio: s("10:00"), SilencioFim: s("10:00")})
	if r.inicio != "" {
		t.Fatal("janela vazia = sem silêncio")
	}
	if validarRegras(&CanalMensagemInput{SilencioInicio: s("9h")}) == nil {
		t.Fatal("formato inválido deveria falhar")
	}
}

func TestRenderizarAcrescentaAvisoDeSaida(t *testing.T) {
	got := Renderizar("Oi {cliente}, seu {numero} {x}", map[string]string{"cliente": "Maria", "numero": "10"})
	if !strings.HasPrefix(got, "Oi Maria, seu 10 {x}") || !strings.HasSuffix(got, RodapeSair) {
		t.Fatalf("%q", got)
	}
	if strings.Count(Renderizar("Para parar, responda sair.", nil), "SAIR") != 0 && strings.Contains(Renderizar("Para parar, responda SAIR.", nil), RodapeSair) {
		t.Fatal("não repete o aviso quando o texto já traz a saída")
	}
}

func TestExtrairEntrada(t *testing.T) {
	agora := time.Now()
	corpo := func(m map[string]any) []byte { b, _ := json.Marshal(m); return b }
	up := func(jid, id string, fromMe bool, ts int64, msg map[string]any) []byte {
		return corpo(map[string]any{"event": "MESSAGES_UPSERT", "instance": "nx1", "data": map[string]any{
			"key": map[string]any{"remoteJid": jid, "id": id, "fromMe": fromMe}, "message": msg, "messageTimestamp": ts, "pushName": "Fulano"}})
	}
	inst, msgs, _ := ExtrairEntrada(up("557599999000@s.whatsapp.net", "a", false, agora.Unix(), map[string]any{"extendedTextMessage": map[string]any{"text": " oi "}}), agora)
	if inst != "nx1" || len(msgs) != 1 || msgs[0].Contato != "5575999999000" || msgs[0].Texto != "oi" || msgs[0].Nome != "Fulano" {
		t.Fatalf("texto estendido e nono dígito: %q %+v", inst, msgs)
	}
	for nome, c := range map[string][]byte{
		"grupo":         up("120363@g.us", "b", false, agora.Unix(), map[string]any{"conversation": "x"}),
		"status":        up("status@broadcast", "c", false, agora.Unix(), map[string]any{"conversation": "x"}),
		"nossa":         up("5575999990001@s.whatsapp.net", "d", true, agora.Unix(), map[string]any{"conversation": "x"}),
		"velha":         up("5575999990001@s.whatsapp.net", "e", false, agora.Add(-48*time.Hour).Unix(), map[string]any{"conversation": "x"}),
		"fora":          up("14155550100@s.whatsapp.net", "f", false, agora.Unix(), map[string]any{"conversation": "x"}),
		"sem id":        up("5575999990001@s.whatsapp.net", "", false, agora.Unix(), map[string]any{"conversation": "x"}),
		"lixo":          []byte("{"),
		"sem instancia": corpo(map[string]any{"event": "messages.upsert", "data": map[string]any{}}),
	} {
		if _, m, _ := ExtrairEntrada(c, agora); len(m) != 0 {
			t.Errorf("%s: deveria ser ignorada: %+v", nome, m)
		}
	}
	// @lid com o número real em remoteJidAlt
	b := corpo(map[string]any{"event": "messages.upsert", "instance": "nx1", "data": []any{map[string]any{
		"key": map[string]any{"remoteJid": "999@lid", "remoteJidAlt": "5575999990002@s.whatsapp.net", "id": "g"}, "message": map[string]any{"conversation": "oi"}}}})
	if _, m, _ := ExtrairEntrada(b, agora); len(m) != 1 || m[0].Contato != "5575999990002" {
		t.Fatalf("lid: %+v", m)
	}
	// recibos
	b = corpo(map[string]any{"event": "messages.update", "instance": "nx1", "data": []any{
		map[string]any{"keyId": "k1", "status": "DELIVERY_ACK"}, map[string]any{"keyId": "k2", "status": "READ"}, map[string]any{"keyId": "k3", "status": "SERVER_ACK"}}})
	if _, _, rc := ExtrairEntrada(b, agora); len(rc) != 2 || rc[0].Status != StatusEntregue || rc[1].Status != StatusLida {
		t.Fatalf("recibos: %+v", rc)
	}
}

func TestEvolutionProvedor(t *testing.T) {
	var chamadas atomic.Int32
	var ultimo map[string]any
	var caminho, chave string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas.Add(1)
		caminho, chave = r.URL.Path, r.Header.Get("apikey")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &ultimo)
		if strings.Contains(r.URL.Path, "recusa") {
			http.Error(w, `{"number":"5575999990001","exists":false}`, http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"key":{"id":"WA123"}}`))
	}))
	defer srv.Close()
	e := &Evolution{URL: srv.URL, Chave: "chave-global-secreta", Arquivos: func(context.Context, string) ([]byte, error) { return []byte("%PDF-1.4 teste"), nil }}
	conta := Conta{Tipo: CanalWhatsApp, Instancia: "nxabc"}
	res, err := e.Enviar(context.Background(), conta, Mensagem{Tipo: TipoTexto, Destino: "5575999990001", Texto: "Olá", Chave: "k1"})
	if err != nil || res.IDExterno != "WA123" || caminho != "/message/sendText/nxabc" || chave != "chave-global-secreta" || ultimo["number"] != "5575999990001" || ultimo["text"] != "Olá" {
		t.Fatalf("texto: %+v %v %s %v", res, err, caminho, ultimo)
	}
	// a mesma Chave não chama de novo (deduplicação obrigatória)
	res, err = e.Enviar(context.Background(), conta, Mensagem{Tipo: TipoTexto, Destino: "5575999990001", Texto: "Olá", Chave: "k1", PossivelDuplicata: true})
	if err != nil || res.IDExterno != "WA123" || chamadas.Load() != 1 {
		t.Fatalf("dedup: %+v %v chamadas=%d", res, err, chamadas.Load())
	}
	res, err = e.Enviar(context.Background(), conta, Mensagem{Tipo: TipoDocumento, Destino: "5575999990001", Texto: "Segue", ArquivoRef: "x", ArquivoNome: "pedido-1.pdf", ArquivoTipo: "application/pdf", Chave: "k2"})
	if err != nil || caminho != "/message/sendMedia/nxabc" || ultimo["mediatype"] != "document" || ultimo["fileName"] != "pedido-1.pdf" || ultimo["caption"] != "Segue" || ultimo["media"] == "" {
		t.Fatalf("documento: %+v %v %s %v", res, err, caminho, ultimo)
	}
	// o erro nunca carrega a chave, a URL nem o número
	_, err = e.Enviar(context.Background(), Conta{Instancia: "nxrecusa"}, Mensagem{Tipo: TipoTexto, Destino: "5575999990001", Texto: "x", Chave: "k3"})
	if err == nil {
		t.Fatal("esperava erro")
	}
	if s := ErroSeguro(err); strings.Contains(s, "5575") || strings.Contains(s, "chave-global") || strings.Contains(s, srv.URL) || !strings.HasPrefix(s, "recusado_pelo_whatsapp") {
		t.Fatalf("erro seguro: %q", s)
	}
	for _, v := range []string{err.Error()} {
		if strings.Contains(v, "chave-global") || strings.Contains(v, srv.URL) {
			t.Fatalf("o erro vazou segredo: %q", v)
		}
	}
	if _, err = e.Enviar(context.Background(), Conta{}, Mensagem{Tipo: TipoTexto, Destino: "5575999990001", Texto: "x", Chave: "k4"}); err == nil {
		t.Fatal("sem instância não envia")
	} else if _, ok := err.(ErroPermanente); !ok {
		t.Fatalf("sem instância é erro definitivo: %T", err)
	}
}

func TestEvolutionRemoverInstancia(t *testing.T) {
	var metodo, caminho string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		metodo, caminho = r.Method, r.URL.Path
		w.WriteHeader(status)
	}))
	defer srv.Close()
	e := &Evolution{URL: srv.URL, Chave: "chave-global-secreta"}
	if err := e.RemoverInstancia(context.Background(), "nxabc"); err != nil || metodo != "DELETE" || caminho != "/instance/delete/nxabc" {
		t.Fatalf("remover: %v %s %s", err, metodo, caminho)
	}
	status = http.StatusNotFound // já não existe: conta como apagada
	if err := e.RemoverInstancia(context.Background(), "nxabc"); err != nil {
		t.Fatalf("404: %v", err)
	}
	status = http.StatusInternalServerError
	if err := e.RemoverInstancia(context.Background(), "nxabc"); err == nil {
		t.Fatal("erro do servidor deve voltar")
	}
}
