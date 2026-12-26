package app_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFiscalCancelamentoPorSubstituicao(t *testing.T) {
	h, c, f, _, _, originalID, substitutaID, _ := substituicaoPerdida(t, "Cancelamento por substituição")
	original := "/v1/fiscal/nfce/" + originalID
	substituta := "/v1/fiscal/nfce/" + substitutaID
	f.processouLote.Store(true)
	expect(t, c.do("POST", original+"/consultar", nil), 200)
	nota := c.do("GET", original, nil).M()
	ref := c.do("GET", substituta, nil).M()
	autorizada, err := time.Parse(time.RFC3339Nano, nota["autorizada_em"].(string))
	if err != nil {
		t.Fatal(err)
	}
	limite, err := time.Parse(time.RFC3339Nano, nota["prazo_cancelamento_substituicao"].(string))
	if err != nil || limite.Sub(autorizada) != 168*time.Hour {
		t.Fatalf("prazo de substituição: %v, %v", limite.Sub(autorizada), err)
	}

	ctx := context.Background()
	ajusta := func(delta string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET autorizada_em=now()-$2::interval WHERE id=$1", originalID, delta); err != nil {
			t.Fatal(err)
		}
	}
	ajusta("1 hour")
	body := map[string]any{"justificativa": "A mesma venda foi coberta pelo cupom emitido em contingência."}
	normal := c.do("POST", original+"/cancelar", body)
	expect(t, normal, 422)
	if !strings.Contains(string(normal.Body), "Cancelar por substituição") {
		t.Fatalf("cancelamento comum não orientou sobre substituição: %s", normal.Body)
	}

	endpoint := original + "/cancelar-por-substituicao"
	estranho, _ := h.empresa("Outra empresa")
	expect(t, estranho.do("POST", endpoint, map[string]any{"substituta_id": substitutaID, "justificativa": body["justificativa"]}), 404)
	body["substituta_id"] = originalID
	expect(t, c.do("POST", endpoint, body), 422)
	body["substituta_id"] = substitutaID
	ajusta("169 hours")
	expect(t, c.do("POST", endpoint, body), 422)
	ajusta("1 hour")
	if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET emissao=emissao-interval '1 hour' WHERE id=$1", substitutaID); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", endpoint, body), 422)
	if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET emissao=emissao+interval '1 hour' WHERE id=$1", substitutaID); err != nil {
		t.Fatal(err)
	}
	// A mesma operação também exige igualdade dos dados fiscais enviados.
	for _, campo := range []string{"total", "total_icms"} {
		if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET "+campo+"="+campo+"+1 WHERE id=$1", substitutaID); err != nil {
			t.Fatal(err)
		}
		expect(t, c.do("POST", endpoint, body), 422)
		if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET "+campo+"="+campo+"-1 WHERE id=$1", substitutaID); err != nil {
			t.Fatal(err)
		}
	}
	var lista struct {
		Total int
		Items []struct{ ID string }
	}
	candidatas := c.do("GET", "/v1/fiscal/nfce?substituta_de="+originalID+"&q="+ref["chave"].(string), nil)
	expect(t, candidatas, 200)
	candidatas.JSON(&lista)
	if lista.Total != 1 || len(lista.Items) != 1 || lista.Items[0].ID != substitutaID {
		t.Fatalf("busca de candidatas: %s", candidatas.Body)
	}
	outra := c.do("POST", original+"/duplicar", nil)
	expect(t, outra, 201)
	outraID := outra.M()["id"].(string)
	if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET contingencia_substituta_id=$2 WHERE id=$1", outraID, substitutaID); err != nil {
		t.Fatal(err)
	}
	recusada := c.do("GET", "/v1/fiscal/nfce?substituta_de="+originalID, nil)
	expect(t, recusada, 200)
	recusada.JSON(&lista)
	if lista.Total != 0 || len(lista.Items) != 0 {
		t.Fatalf("substituta vinculada a outra nota ficou disponível: %s", recusada.Body)
	}
	expect(t, c.do("POST", endpoint, body), 422)
	if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET contingencia_substituta_id=NULL WHERE id=$1", outraID); err != nil {
		t.Fatal(err)
	}
	if f.cancelar.Load() != 0 {
		t.Fatal("requisição inválida chegou à SEFAZ")
	}

	// Uma rejeição mantém a original autorizada e permite nova tentativa.
	f.eventoCStat.Store(915)
	expect(t, c.do("POST", endpoint, body), 422)
	if got := c.do("GET", original, nil).M()["status"]; got != "autorizada" {
		t.Fatalf("rejeição alterou a nota: %v", got)
	}
	f.eventoCStat.Store(135)
	r := c.do("POST", endpoint, body)
	expect(t, r, 200)
	if r.M()["status"] != "cancelada" || c.do("GET", substituta, nil).M()["status"] != "autorizada" {
		t.Fatalf("estado incorreto após o cancelamento: %s", r.Body)
	}
	if ev := f.ultimoCancelamento.Load(); ev == nil || ev.Chave != nota["chave"] || ev.ChaveSubstituta != ref["chave"] || ev.Protocolo != nota["protocolo"] {
		t.Fatalf("evento recebido pela SEFAZ: %+v", ev)
	}
	var protocolo, registrada string
	if err := h.db.Sys.QueryRow(ctx, `SELECT protocolo, substituta_id::text FROM nota_eventos WHERE nota_id=$1
		AND tipo='cancelamento_substituicao' AND status='registrado' AND cstat=135`, originalID).Scan(&protocolo, &registrada); err != nil || protocolo != "135260100001" || registrada != substitutaID {
		t.Fatalf("protocolo e substituta do evento: %q, %q, %v", protocolo, registrada, err)
	}
	expect(t, c.do("POST", endpoint, body), 409)
	// Mesmo que a original volte a aparecer como autorizada, o registro fiscal reserva a substituta.
	if _, err := h.db.Sys.Exec(ctx, "UPDATE notas_fiscais SET status='autorizada' WHERE id=$1", originalID); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", endpoint, body), 422)
	if f.cancelar.Load() != 2 {
		t.Fatalf("envios de cancelamento à SEFAZ: %d", f.cancelar.Load())
	}
}

func TestFiscalCancelamentoPorSubstituicaoMCPAprovacao(t *testing.T) {
	h, c, f, _, _, originalID, substitutaID, _ := substituicaoPerdida(t, "Aprovação de cancelamento por substituição")
	original := "/v1/fiscal/nfce/" + originalID
	f.processouLote.Store(true)
	expect(t, c.do("POST", original+"/consultar", nil), 200)
	ag, _ := novoAgente(t, h, c, "Agente fiscal", "mcp:write")
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	pid := pendenteDe(t, ag.chama("cancelar_nfce_por_substituicao", map[string]any{
		"id": originalID, "substituta_id": substitutaID,
		"justificativa": "A operação foi coberta pela NFC-e de contingência.",
	}))
	expect(t, c.do("GET", "/v1/aprovacoes-mcp/"+pid, nil), 200)
	if f.cancelar.Load() != 0 {
		t.Fatal("evento enviado antes da aprovação")
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if status := c.do("GET", original, nil).M()["status"]; status != "cancelada" || f.cancelar.Load() != 1 {
		t.Fatalf("aprovação não executou o cancelamento: status=%v, envios=%d", status, f.cancelar.Load())
	}
}
