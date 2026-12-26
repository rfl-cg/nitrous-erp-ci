package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/fidelidade"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// FID-02: o aviso de pontos a vencer pelo caminho das promoções (janela, cota, bloqueios, uma vez por chave). O provedor é de memória.
func TestFidelidadeAvisoPelaFilaDePromocoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade Fila")
	x := montarVendas(t, c)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Loja Fidelidade Fila'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	cli := uuid.MustParse(x.cliente)
	h.sysExec(t, `UPDATE pessoas SET promo_email_consentimento = true WHERE id = $1`, x.cliente)

	var mandadas []mail.Promocao
	var falha error
	h.app.Marketing.ConfigurarEnvio(provedorCampanhaTeste(func(m mail.Promocao) (string, error) {
		if falha != nil {
			return "", falha
		}
		mandadas = append(mandadas, m)
		return "msg-1", nil
	}), "https://api.nitrous.test")

	agora := relogioFixo(t) // meio-dia de Brasília
	cons := fidelidade.New(h.api, nil, nil, nil).ComFila(func(ctx context.Context, chave string, cliente uuid.UUID, msg mail.Msg) error {
		return h.app.Marketing.EnviarAviso(ctx, agora, chave, cliente, msg)
	}).Consumidor()
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tenant})
	novo := func() eventos.EventoSistema {
		e := eventos.EventoSistema{ID: uuid.New(), TenantID: tenant, Tipo: eventos.FidelidadePontosVencendo, AgregadoID: cli}
		e.Carga, _ = json.Marshal(map[string]any{"loja_id": x.b.loja, "pontos": 156, "vence_em": diaRelogio(10)})
		return e
	}
	adiado := func(err error) time.Time {
		t.Helper()
		var a eventos.Adiamento
		if !errors.As(err, &a) {
			t.Fatalf("esperava adiamento: %v", err)
		}
		return a.Ate
	}

	// fora da janela: adia para as 8h, sem mandar
	meio := agora
	agora = time.Date(meio.Year(), meio.Month(), meio.Day(), 23, 0, 0, 0, br.Local())
	if ate := adiado(cons.Tratar(ctx, novo())).In(br.Local()); ate.Hour() != 8 || !ate.After(agora) || len(mandadas) != 0 {
		t.Fatalf("janela: %v %d", ate, len(mandadas))
	}
	agora = meio

	// cota do dia esgotada: adia sem marcar, e manda quando houver cota
	e := novo()
	h.sysExec(t, `INSERT INTO mk_cota_diaria(dia, enviados_promocao) VALUES ($1::text::date, 300)
		ON CONFLICT (dia) DO UPDATE SET enviados_promocao = 300, pausa_ate = NULL, ultima_tentativa = NULL`, agora.UTC().Format(time.DateOnly))
	adiado(cons.Tratar(ctx, e))
	h.sysExec(t, `UPDATE mk_cota_diaria SET enviados_promocao = 0`)

	// falha do provedor desfaz a marca; a repetição manda uma vez só
	falha = errors.New("provedor fora do ar")
	if err := cons.Tratar(ctx, e); err == nil {
		t.Fatal("a falha do provedor deve voltar para a fila")
	}
	falha = nil
	for range 2 {
		if err := cons.Tratar(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if len(mandadas) != 1 || mandadas[0].Para != "compras@serra.nitrous.test" || !strings.Contains(mandadas[0].Corpo, "156 pontos") ||
		!strings.Contains(mandadas[0].Corpo, "/d/") || !strings.Contains(mandadas[0].Descadastro, "/v1/publico/descadastro/") || mandadas[0].HTML == "" {
		t.Fatalf("envio: %+v", mandadas)
	}

	// o descadastro pelo provedor (webhook) retira o consentimento e bloqueia o endereço, sem linha em mk_envios
	tratado, err := h.app.Marketing.RegistrarEventoBrevo(context.Background(), mail.BrevoWebhookEvento{Evento: "unsubscribed", Email: "compras@serra.nitrous.test", Custom: mandadas[0].Marca, MessageID: "msg-1"})
	if err != nil || !tratado {
		t.Fatalf("webhook: %v %v", tratado, err)
	}
	var consente bool
	var bloqueios int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT promo_email_consentimento, (SELECT count(*) FROM mk_bloqueios WHERE tenant_id = $2 AND motivo = 'descadastro') FROM pessoas WHERE id = $1`, x.cliente, tenant).Scan(&consente, &bloqueios); err != nil {
		t.Fatal(err)
	}
	if consente || bloqueios != 1 {
		t.Fatalf("descadastro: consente %v, bloqueios %d", consente, bloqueios)
	}
	// endereço bloqueado não recebe
	h.sysExec(t, `UPDATE pessoas SET promo_email_consentimento = true WHERE id = $1`, x.cliente)
	if err := cons.Tratar(ctx, novo()); err != nil || len(mandadas) != 1 {
		t.Fatalf("bloqueado: %v %d", err, len(mandadas))
	}
}
