package app_test

import (
	"context"
	"fmt"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNFCeVendaEmissaoERepeticao(t *testing.T) {
	for _, crt := range []int{1, 3} {
		t.Run(fmt.Sprint(crt), func(t *testing.T) {
			f := &sefazFalsa{}
			h, c, x := cenarioEmissao(t, fmt.Sprintf("NFC-e Bahia CRT %d", crt), comFalsa(f), false)
			cfg := configBody(map[string]any{"crt": crt, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			if crt == 3 {
				g := c.do("GET", "/v1/fiscal/tributacoes/"+x.grupo["Venda balcão"], nil).M()
				for _, raw := range g["regras"].([]any) {
					regra := raw.(map[string]any)
					regra["icms"].(map[string]any)["situacao"] = "00"
					regra["icms"].(map[string]any)["aliquota"] = "20.5"
				}
				expect(t, c.do("PUT", "/v1/fiscal/tributacoes/"+x.grupo["Venda balcão"], map[string]any{"nome": g["nome"], "regras": g["regras"]}), 200)
			}

			var formas []map[string]any
			c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
			var dinheiro string
			for _, forma := range formas {
				if forma["tipo"] == "dinheiro" {
					dinheiro = forma["id"].(string)
				}
			}
			in := map[string]any{"chave": "nfce-venda", "emitir_nfce": true, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "pagamentos": []map[string]any{{"forma_id": dinheiro, "valor": "20"}}}
			r := vendaNFCe(t, h, c, x, in)
			expect(t, r, 201)
			if r.M()["aviso_fiscal"] != nil && r.M()["aviso_fiscal"] != "" {
				t.Fatalf("emissão: %s", r.Body)
			}
			if r.M()["nfce_token"] == nil {
				t.Fatalf("sem DANFE: %s", r.Body)
			}
			repetida := vendaNFCe(t, h, c, x, in)
			expect(t, repetida, 201)
			if repetida.M()["id"] != r.M()["id"] || repetida.M()["nfce_token"] != r.M()["nfce_token"] || f.autorizar.Load() != 1 {
				t.Fatalf("repetição: %s; envios=%d", repetida.Body, f.autorizar.Load())
			}
			f.cai.Store(true)
			in["chave"] = "nfce-timeout"
			falha := vendaNFCe(t, h, c, x, in)
			expect(t, falha, 201)
			if falha.M()["aviso_fiscal"] == nil {
				t.Fatalf("falha deve preservar venda e avisar: %s", falha.Body)
			}
			// Nota pendente sem XML não tem DANFE: o link do cupom daria 404.
			if falha.M()["nfce_token"] != nil {
				t.Fatalf("o cupom só aparece com a nota autorizada ou em contingência com XML: %s", falha.Body)
			}
			f.cai.Store(false)
			retomada := vendaNFCe(t, h, c, x, in)
			expect(t, retomada, 201)
			if retomada.M()["id"] != falha.M()["id"] || f.autorizar.Load() != 2 || f.consultar.Load() != 2 {
				t.Fatalf("retomada deve consultar sem reenviar: %s", retomada.Body)
			}
			if retomada.M()["nfce_token"] == nil {
				t.Fatalf("autorizada, a nota deve devolver o cupom: %s", retomada.Body)
			}

		})
	}
}

func TestNFCeVendaContingenciaBahia(t *testing.T) {
	for _, crt := range []int{1, 3} {
		t.Run(fmt.Sprint(crt), func(t *testing.T) {
			h, c, x := cenarioEmissao(t, fmt.Sprintf("Offline BA %d", crt), nil, true)
			cfg := configBody(map[string]any{"razao_social": "SIMULAR INDISPONIBILIDADE", "crt": crt, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			if crt == 3 {
				g := c.do("GET", "/v1/fiscal/tributacoes/"+x.grupo["Venda balc\u00e3o"], nil).M()
				for _, raw := range g["regras"].([]any) {
					raw.(map[string]any)["icms"].(map[string]any)["situacao"] = "00"
				}
				expect(t, c.do("PUT", "/v1/fiscal/tributacoes/"+x.grupo["Venda balc\u00e3o"], map[string]any{"nome": g["nome"], "regras": g["regras"]}), 200)
			}
			var formas []map[string]any
			c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
			var dinheiro string
			for _, f := range formas {
				if f["tipo"] == "dinheiro" {
					dinheiro = f["id"].(string)
				}
			}
			in := map[string]any{"chave": "offline", "emitir_nfce": true, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "pagamentos": []map[string]any{{"forma_id": dinheiro, "valor": "20"}}}
			r := vendaNFCe(t, h, c, x, in)
			expect(t, r, 201)
			var fila struct {
				Items []map[string]any
				Total int
			}
			c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
			if fila.Total != 1 {
				t.Fatalf("sem contingencia: %s", r.Body)
			}
			id := fila.Items[0]["id"].(string)
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET contingencia_em=now()-interval '10 days' WHERE id=$1`, id); err != nil {
				t.Fatal(err)
			}
			c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
			// X-58: na Bahia o prazo é o fim do 1º dia útil seguinte (não mais 24 h): 10 dias atrás está vencido, então o alerta acende.
			if fila.Items[0]["alerta"] != true {
				t.Fatal("prazo proximo sem alerta")
			}
			pag := c.do("GET", "/v1/fiscal/nfce/contingencias?page=2&per_page=1", nil)
			expect(t, pag, 200)
			if pag.M()["total"] != float64(1) || len(pag.M()["items"].([]any)) != 0 || pag.M()["page"] != float64(2) {
				t.Fatalf("paginacao: %s", pag.Body)
			}

			nota := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()
			chave := nota["chave"].(string)
			if chave[34] != '9' {
				t.Fatalf("chave normal: %s", chave)
			}
			d := c.do("GET", "/v1/fiscal/nfce/"+id+"/danfe", nil)
			expect(t, d, 200)
			if !strings.Contains(d.M()["aviso"].(string), "EMITIDA EM CONTING") || d.M()["qrcode"] == "" {
				t.Fatalf("cupom incompleto: %s", d.Body)
			}
			rep := vendaNFCe(t, h, c, x, in)
			expect(t, rep, 201)
			if rep.M()["id"] != r.M()["id"] {
				t.Fatal("venda duplicada")
			}
			cfg["razao_social"] = "Loja Bahia"
			cfg["nfce"].(map[string]any)["ambiente"] = 1
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			emit := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
			expect(t, emit, 200)
			if emit.M()["status"] != "autorizada" || emit.M()["chave"] != chave || emit.M()["protocolo"] == "" {
				t.Fatalf("transmissao: %s", emit.Body)
			}
			if emit.M()["ambiente"] != float64(2) {
				t.Fatal("ambiente original da contingencia foi alterado")
			}
			cfg["nfce"].(map[string]any)["ambiente"] = 2
			c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
			if fila.Total != 0 {
				t.Fatal("fila nao baixou")
			}
			cfg["razao_social"] = "SIMULAR INDISPONIBILIDADE"
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			in["chave"] = "offline-rejeitada"
			expect(t, vendaNFCe(t, h, c, x, in), 201)
			c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
			id = fila.Items[0]["id"].(string)
			cfg["razao_social"] = "SIMULAR REJEICAO OFFLINE"
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			rejeitada := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
			expect(t, rejeitada, 200)
			if rejeitada.M()["status"] != "rejeitada" || rejeitada.M()["motivo"] == "" {
				t.Fatalf("rejeicao: %s", rejeitada.Body)
			}
			cfg["razao_social"] = "SIMULAR INDISPONIBILIDADE"
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil), 409)
			c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
			if fila.Total != 1 {
				t.Fatal("reenvio incerto perdeu fila")
			}
			cfg["razao_social"] = "Loja Bahia"
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil), 200)

			cfg["razao_social"] = "SIMULAR INDISPONIBILIDADE"
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			in["chave"] = "offline-auto"
			expect(t, vendaNFCe(t, h, c, x, in), 201)
			cfg["razao_social"] = "Loja Bahia"
			expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
			in["chave"] = "normal-auto"
			expect(t, vendaNFCe(t, h, c, x, in), 201)
			c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
			if fila.Total != 0 {
				t.Fatal("reenvio automatico nao baixou pendente")
			}

		})
	}
}

// Uma prepara??o offline atrasada n?o pode trocar a chave da nova tentativa que assumiu a reserva.
type sefazOfflineConcorrente struct {
	sefazFalsa
	statusCalls                            atomic.Int32
	preparando, liberaPreparo, autorizando chan struct{}
}

func (f *sefazOfflineConcorrente) StatusServico(ctx context.Context) (fiscal.Retorno, error) {
	if f.statusCalls.Add(1) == 1 {
		return fiscal.Retorno{}, fmt.Errorf("rede indisponivel")
	}
	return f.sefazFalsa.StatusServico(ctx)
}
func (f *sefazOfflineConcorrente) Consultar(context.Context, string) (fiscal.Retorno, error) {
	return fiscal.Retorno{CStat: 217}, nil
}
func (f *sefazOfflineConcorrente) PrepararOffline(ctx context.Context, n fiscal.Nota) (fiscal.DocumentoContingencia, error) {
	close(f.preparando)
	select {
	case <-f.liberaPreparo:
	case <-ctx.Done():
		return fiscal.DocumentoContingencia{}, ctx.Err()
	}
	b, k, err := sefaz.GerarXML(n)
	return fiscal.DocumentoContingencia{XML: b, Chave: k, Simulado: true}, err
}
func (f *sefazOfflineConcorrente) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	close(f.autorizando)
	return f.sefazFalsa.Autorizar(ctx, n)
}
func TestNFCeVendaContingenciaReservaAntigaNaoTrocaChave(t *testing.T) {
	f := &sefazOfflineConcorrente{preparando: make(chan struct{}), liberaPreparo: make(chan struct{}), autorizando: make(chan struct{})}
	f.segura = make(chan struct{})
	h, c, x := cenarioEmissao(t, "Offline Concorrente", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	var preparoOnce, redeOnce sync.Once
	t.Cleanup(func() { preparoOnce.Do(func() { close(f.liberaPreparo) }); redeOnce.Do(func() { close(f.segura) }) })
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": "12345678901234567890123456789012"})), 200)
	corpo := notaBody(x, "Venda balc\u00e3o", nil, "1", "20")
	corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20"}}
	criada := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, criada, 201)
	id := criada.M()["id"].(string)
	a, b := make(chan resp, 1), make(chan resp, 1)
	go func() { a <- c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil) }()
	select {
	case <-f.preparando:
	case <-time.After(30 * time.Second):
		t.Fatal("preparacao nao iniciou")
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET transmitindo_desde=now()-interval '4 minutes' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	go func() { b <- c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil) }()
	select {
	case <-f.autorizando:
	case r := <-b:
		t.Fatalf("nova tentativa terminou antes do envio: %s", r.Body)
	case <-time.After(30 * time.Second):
		t.Fatal("nova tentativa nao iniciou")
	}
	preparoOnce.Do(func() { close(f.liberaPreparo) })
	select {
	case r := <-a:
		expect(t, r, 409)
	case <-time.After(30 * time.Second):
		t.Fatal("preparacao nao terminou")
	}
	atual := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()
	if atual["forma_emissao"] != float64(1) {
		t.Fatal("preparacao antiga trocou chave durante outro envio")
	}
	redeOnce.Do(func() { close(f.segura) })
	select {
	case r := <-b:
		expect(t, r, 200)
		if r.M()["status"] != "autorizada" {
			t.Fatalf("nova tentativa: %s", r.Body)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("envio nao terminou")
	}
}

// A NFC-e gerada de uma venda leva o destinatário quando o cliente tem CPF/CNPJ e sai para consumidor final quando não tem.
func TestNFCeDaVendaDestinatarioSoComDocumento(t *testing.T) {
	_, c, x := cenarioEmissao(t, "NFC-e Destinatario", comFalsa(&sefazFalsa{}), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": "12345678901234567890123456789012"})), 200)
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	dinheiro := ""
	for _, f := range formas {
		if f["tipo"] == "dinheiro" {
			dinheiro = f["id"].(string)
		}
	}
	gerar := func(cliente map[string]any) map[string]any {
		r := c.do("POST", "/v1/clientes", cliente)
		expect(t, r, 201)
		v := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": r.M()["id"], "data": "2026-11-11", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
			"condicao": "avista", "parcelas": []map[string]any{{"vencimento": "2026-11-11", "valor": "15,60", "forma_id": dinheiro}}})
		expect(t, v, 201)
		n := c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": v.M()["id"]})
		expect(t, n, 201)
		return n.M()
	}
	com := gerar(map[string]any{"tipo_pessoa": "PF", "nome": "Maria Com CPF", "documento": "52998224725"})
	d, _ := com["destinatario"].(map[string]any)
	if d == nil || d["documento"] != "52998224725" {
		t.Fatalf("cliente com CPF deve ir como destinatário: %v", com["destinatario"])
	}
	sem := gerar(map[string]any{"tipo_pessoa": "PF", "nome": "Consumidor sem documento"})
	if sem["destinatario"] != nil {
		t.Fatalf("cliente sem documento sai como consumidor final: %v", sem["destinatario"])
	}
}
