package app_test

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type destinatarioFalso struct {
	manifestarFn func(context.Context, fiscal.Evento, string) (fiscal.Retorno, error)
	distribuirFn func(context.Context, string, string) (fiscal.Distribuicao, error)
	fiscal.Simulado
	codigo   int
	xml      []byte
	chamadas []string
	eventos  []string
}

func (f *destinatarioFalso) Manifestar(ctx context.Context, e fiscal.Evento, tipo string) (fiscal.Retorno, error) {
	if f.manifestarFn != nil {
		return f.manifestarFn(ctx, e, tipo)
	}
	f.eventos = append(f.eventos, tipo)
	if f.codigo != 0 {
		return fiscal.Retorno{CStat: f.codigo, XMotivo: "Rejeição de teste"}, nil
	}
	return f.Simulado.Manifestar(ctx, e, tipo)
}
func (f *destinatarioFalso) Distribuir(ctx context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
	if f.distribuirFn != nil {
		return f.distribuirFn(ctx, cnpj, nsu)
	}
	f.chamadas = append(f.chamadas, cnpj+":"+nsu)
	if nsu == "000000000000000" {
		k := chaveTeste("22333444000181", 55, 1, 7001)
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000001", MaxNSU: "000000000000002", Documentos: []fiscal.DocumentoDFe{{NSU: "000000000000001", Schema: "resNFe_v1.01.xsd", XML: []byte(fmt.Sprintf(`<resNFe><chNFe>%s</chNFe><CNPJ>22333444000181</CNPJ><xNome>Fornecedor teste</xNome><dhEmi>2026-11-01T12:00:00-03:00</dhEmi><vNF>20.00</vNF></resNFe>`, k))}}}, nil
	}
	return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000002", MaxNSU: "000000000000002", Documentos: []fiscal.DocumentoDFe{{NSU: "000000000000002", Schema: "procNFe_v4.00.xsd", XML: f.xml}}}, nil
}
func TestFiscalManifestacaoEventosEDistribuicao(t *testing.T) {
	f := &destinatarioFalso{xml: xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7001, true)}
	h, c, _ := cenarioEmissao(t, "Destinatario", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, r, 200)
	var lista struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("resumo: %+v", lista)
	}
	id := lista.Items[0]["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "ciencia"}), 200)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("duplicou resumo: %+v", lista)
	}
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 409)
	if len(f.chamadas) != 2 || f.chamadas[1] != cnpjLoja+":000000000000001" {
		t.Fatal(f.chamadas)
	}
	xml := c.do("GET", "/v1/fiscal/notas-compras/"+id+"/xml", nil)
	expect(t, xml, 200)
	if string(xml.Body) != string(f.xml) {
		t.Fatal("XML completo não substituiu resumo")
	}
	for i, tipo := range []string{"confirmacao", "desconhecimento", "nao_realizada"} {
		arquivo := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7100+i, true)
		r = c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", arquivo}})
		expect(t, r, 200)
		detalhes := r.M()["detalhes"].([]any)
		nid := detalhes[0].(map[string]any)["nota_id"].(string)
		r = c.do("POST", "/v1/fiscal/notas-compras/"+nid+"/manifestar", map[string]any{"tipo": tipo, "justificativa": "Mercadoria recusada pelo destinatário"})
		expect(t, r, 200)
		if r.M()["manifestacao_enviada"] != true {
			t.Fatal(string(r.Body))
		}
	}
	f.codigo = 999
	r = c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"erro.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7200, true)}})
	expect(t, r, 200)
	nid := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/"+nid+"/manifestar", map[string]any{"tipo": "ciencia"}), 409)
	r = c.do("GET", "/v1/fiscal/notas-compras/"+nid, nil)
	expect(t, r, 200)
	if r.M()["manifestacao_enviada"] != false {
		t.Fatal("rejeição marcada enviada")
	}
	outro, _ := h.empresa("Outro destinatario")
	expect(t, outro.do("POST", "/v1/fiscal/notas-compras/"+id+"/manifestar", map[string]any{"tipo": "ciencia"}), 404)
}

func TestFiscalManifestacaoRecuperacaoAposResposta(t *testing.T) {
	for _, codigo := range []int{580, 573, 999, 108, 135} {
		t.Run(fmt.Sprint(codigo), func(t *testing.T) {
			f := &destinatarioFalso{codigo: codigo}
			_, c, _ := cenarioEmissao(t, "Recuperacao destinatario", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
			r := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7300, true)}})
			expect(t, r, 200)
			id := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
			url := "/v1/fiscal/notas-compras/" + id + "/manifestar"
			expect(t, c.do("POST", url, map[string]any{"tipo": "ciencia"}), 409)
			f.codigo = 0
			r = c.do("POST", url, map[string]any{"tipo": "confirmacao"})
			if codigo == 580 {
				expect(t, r, 200)
				if r.M()["manifestacao_enviada"] != true || len(f.eventos) != 2 || f.eventos[1] != "210200" {
					t.Fatalf("confirmação não enviada após rejeição: %s, eventos=%v", r.Body, f.eventos)
				}
			} else {
				expect(t, r, 409)
				if len(f.eventos) != 1 {
					t.Fatalf("trocou evento ainda incerto: %v", f.eventos)
				}
				expect(t, c.do("POST", url, map[string]any{"tipo": "ciencia"}), 200)
				expect(t, c.do("POST", url, map[string]any{"tipo": "confirmacao"}), 200)
			}
		})
	}
}

func TestFiscalDestinatarioPermissoes(t *testing.T) {
	h := setup(t)
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"fiscal.compras.ver"}})
	_, err := h.app.Fiscal.ConsultarComprasSEFAZ(ctx)
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("consulta: %v", err)
	}
	_, err = h.app.Fiscal.Manifestar(ctx, uuid.Nil, notas.ManifestacaoInput{Tipo: "ciencia"})
	e, ok = apperr.As(err)
	if !ok || e.Kind != apperr.KindForbidden {
		t.Fatalf("manifestação: %v", err)
	}
}

func TestMCPDestinatario(t *testing.T) {
	_, c, _ := cenarioEmissao(t, "MCP Destinatario", nil, true)
	sess := c.h.sessaoMCP(t, c)
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_compras_sefaz", Arguments: map[string]any{}})
	if err != nil || !res.IsError {
		t.Fatalf("leitura consultou: %+v %v", res, err)
	}
	sess2 := c.h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err = sess2.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_compras_sefaz", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("escrita não consultou: %+v %v", res, err)
	}
}

func TestDistribuicaoDuasLojasBahia(t *testing.T) {
	h := setup(t)
	h.empresa("Duas lojas BA")
	var tenant string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome='Duas lojas BA'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: true})
	for i, cnpj := range []string{"11222333000181", "11444777000161"} {
		loja := uuid.Must(uuid.NewV7())
		ctx := authctx.With(context.Background(), authctx.Principal{TenantID: uuid.MustParse(tenant), LojaID: loja, Perms: []string{"*"}})
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO lojas(id,tenant_id,nome,cnpj) VALUES($1,$2,$3,$4)`, loja, tenant, fmt.Sprintf("Loja BA %d", i), cnpj)
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.app.Fiscal.ObterConfig(ctx, loja)
		if err != nil {
			t.Fatal(err)
		}
		crt := 1
		if i == 1 {
			crt = 3
		}
		_, err = h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET uf='BA',crt=$2 WHERE loja_id=$1`, loja, crt)
		if err != nil {
			t.Fatal(err)
		}
		r, err := h.app.Fiscal.ConsultarComprasSEFAZ(ctx)
		if err != nil || r.NSU != "000000000000001" {
			t.Fatalf("loja %s: %+v %v", cnpj, r, err)
		}
		var id uuid.UUID
		if err = h.db.Sys.QueryRow(ctx, `SELECT id FROM notas_compras WHERE loja_id=$1`, loja).Scan(&id); err != nil {
			t.Fatal(err)
		}
		n, err := h.app.Fiscal.Manifestar(ctx, id, notas.ManifestacaoInput{Tipo: "ciencia"})
		if err != nil || !n.ManifestacaoEnviada || n.ManifestacaoProtocolo == "" {
			t.Fatalf("ciência %s: %+v %v", cnpj, n, err)
		}
		r, err = h.app.Fiscal.ConsultarComprasSEFAZ(ctx)
		if err != nil || r.NSU != "000000000000002" {
			t.Fatalf("XML %s: %+v %v", cnpj, r, err)
		}
		if _, err = h.app.Fiscal.ConsultarComprasSEFAZ(ctx); err == nil {
			t.Fatal("não respeitou intervalo")
		}
	}
}

func TestFiscalManifestacaoJustificativaAposRejeicao(t *testing.T) {
	f := &destinatarioFalso{codigo: 595}
	_, c, _ := cenarioEmissao(t, "Corrigir justificativa", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7400, true)}})
	expect(t, r, 200)
	id := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
	url := "/v1/fiscal/notas-compras/" + id + "/manifestar"
	expect(t, c.do("POST", url, map[string]any{"tipo": "nao_realizada", "justificativa": "Mercadoria recusada na entrega"}), 409)
	f.codigo = 0
	r = c.do("POST", url, map[string]any{"tipo": "nao_realizada", "justificativa": "Entrega cancelada pelo fornecedor"})
	expect(t, r, 200)
	if r.M()["manifestacao_justificativa"] != "Entrega cancelada pelo fornecedor" || r.M()["manifestacao_enviada"] != true {
		t.Fatal(string(r.Body))
	}
}
func TestFiscalManifestacaoConcorrenciaTimeoutEDuplicidade(t *testing.T) {
	entrou := make(chan struct{})
	liberar := make(chan struct{})
	var chamadas atomic.Int32
	var original fiscal.Evento
	f := &destinatarioFalso{}
	f.manifestarFn = func(ctx context.Context, e fiscal.Evento, tipo string) (fiscal.Retorno, error) {
		chamadas.Add(1)
		original = e
		close(entrou)
		<-liberar
		return fiscal.Retorno{}, context.DeadlineExceeded
	}
	h, c, _ := cenarioEmissao(t, "Evento incerto", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7401, true)}})
	expect(t, r, 200)
	id := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
	url := "/v1/fiscal/notas-compras/" + id + "/manifestar"
	body := map[string]any{"tipo": "nao_realizada", "justificativa": "Mercadoria recusada na entrega"}
	resultado := make(chan resp, 1)
	go func() { resultado <- c.do("POST", url, body) }()
	select {
	case <-entrou:
	case <-time.After(10 * time.Second):
		t.Fatal("não iniciou envio")
	}
	expect(t, c.do("POST", url, body), 409)
	if chamadas.Load() != 1 {
		t.Fatal("envio concorrente duplicado")
	}
	close(liberar)
	expect(t, <-resultado, 409)
	expect(t, c.do("POST", url, map[string]any{"tipo": "confirmacao"}), 409)
	expect(t, c.do("POST", url, map[string]any{"tipo": "nao_realizada", "justificativa": "Outra justificativa para a operação"}), 409)
	var dadosAntes, dadosDepois string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT manifestacao_evento::text FROM notas_compras WHERE id=$1`, id).Scan(&dadosAntes); err != nil {
		t.Fatal(err)
	}
	f.manifestarFn = func(ctx context.Context, e fiscal.Evento, tipo string) (fiscal.Retorno, error) {
		chamadas.Add(1)
		if e.Chave != original.Chave || e.CNPJ != original.CNPJ || e.Sequencia != original.Sequencia || e.Justificativa != original.Justificativa || !e.Data.Equal(original.Data) {
			t.Error("timeout alterou o evento original")
		}
		return fiscal.Retorno{CStat: 573}, nil
	}
	expect(t, c.do("POST", url, body), 409)
	expect(t, c.do("POST", url, map[string]any{"tipo": "confirmacao"}), 409)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT manifestacao_evento::text FROM notas_compras WHERE id=$1`, id).Scan(&dadosDepois); err != nil {
		t.Fatal(err)
	}
	if dadosAntes != dadosDepois {
		t.Fatal("perdeu os dados do evento incerto")
	}
	f.manifestarFn = func(ctx context.Context, e fiscal.Evento, tipo string) (fiscal.Retorno, error) {
		chamadas.Add(1)
		if e.Chave != original.Chave || e.CNPJ != original.CNPJ || e.Sequencia != original.Sequencia || e.Justificativa != original.Justificativa || !e.Data.Equal(original.Data) {
			t.Error("duplicidade alterou evento original")
		}
		return fiscal.Retorno{CStat: 573, XMotivo: "Duplicidade de Evento [nProt:135260000000001]"}, nil
	}
	r = c.do("POST", url, body)
	expect(t, r, 200)
	if r.M()["manifestacao_protocolo"] != "135260000000001" || r.M()["manifestacao_enviada"] != true {
		t.Fatal(string(r.Body))
	}
	expect(t, c.do("POST", url, body), 409)
	if chamadas.Load() != 3 {
		t.Fatalf("chamadas: %d", chamadas.Load())
	}
}
func TestFiscalDistribuicaoCooldownAposResposta(t *testing.T) {
	for _, codigo := range []int{137, 656, 138} {
		t.Run(fmt.Sprint(codigo), func(t *testing.T) {
			entrou := make(chan struct{})
			liberar := make(chan struct{})
			var chamadas atomic.Int32
			var fimResposta time.Time
			f := &destinatarioFalso{distribuirFn: func(ctx context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
				chamadas.Add(1)
				close(entrou)
				<-liberar
				fimResposta = time.Now()
				return fiscal.Distribuicao{CStat: codigo, UltNSU: nsu, MaxNSU: nsu}, nil
			}}
			h, c, x := cenarioEmissao(t, "Consulta demorada", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
			resultado := make(chan resp, 1)
			go func() { resultado <- c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil) }()
			select {
			case <-entrou:
			case <-time.After(10 * time.Second):
				t.Fatal("não iniciou consulta")
			}
			expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 409)
			// Simula a reserva criada há 30 segundos durante uma resposta lenta, sem dormir.
			_, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET distribuicao_estado=jsonb_set(distribuicao_estado,ARRAY[$2::text,'proxima_consulta'],to_jsonb(now()+interval '59 minutes 30 seconds')) WHERE loja_id=$1`, x.b.loja, "2:"+cnpjLoja)
			if err != nil {
				t.Fatal(err)
			}
			close(liberar)
			r := <-resultado
			if codigo == 656 {
				expect(t, r, 409)
			} else {
				expect(t, r, 200)
			}
			var proxima time.Time
			err = h.db.Sys.QueryRow(context.Background(), `SELECT (distribuicao_estado->$2->>'proxima_consulta')::timestamptz FROM fiscal_lojas WHERE loja_id=$1`, x.b.loja, "2:"+cnpjLoja).Scan(&proxima)
			if err != nil {
				t.Fatal(err)
			}
			// o banco guarda microssegundos: compare na mesma precisão
			if proxima.Before(fimResposta.Truncate(time.Microsecond).Add(time.Hour)) {
				t.Fatalf("cooldown encurtado: resposta=%s próxima=%s", fimResposta, proxima)
			}
			expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 409)
			if chamadas.Load() != 1 {
				t.Fatal("consultou durante cooldown")
			}
		})
	}
}

func TestFiscalManifestacaoIncertezaHistoricaAposRejeicao(t *testing.T) {
	for _, primeiro := range []string{"timeout", "573"} {
		t.Run(primeiro, func(t *testing.T) {
			var chamadas int
			var original fiscal.Evento
			f := &destinatarioFalso{manifestarFn: func(ctx context.Context, e fiscal.Evento, tipo string) (fiscal.Retorno, error) {
				chamadas++
				if chamadas == 1 {
					original = e
					if primeiro == "timeout" {
						return fiscal.Retorno{}, context.DeadlineExceeded
					}
					return fiscal.Retorno{CStat: 573}, nil
				}
				if e.Chave != original.Chave || e.Justificativa != original.Justificativa || !e.Data.Equal(original.Data) || tipo != "210240" {
					t.Error("repetição mudou os dados do evento")
				}
				if chamadas == 2 {
					return fiscal.Retorno{CStat: 580, XMotivo: "Rejeição anterior à verificação de duplicidade"}, nil
				}
				return fiscal.Retorno{CStat: 573, XMotivo: "Duplicidade [nProt:135260000000001]"}, nil
			}}
			h, c, _ := cenarioEmissao(t, "Incerteza historica", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
			r := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7500, true)}})
			expect(t, r, 200)
			id := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
			url := "/v1/fiscal/notas-compras/" + id + "/manifestar"
			body := map[string]any{"tipo": "nao_realizada", "justificativa": "Mercadoria recusada na entrega"}
			expect(t, c.do("POST", url, body), 409)
			var antes, depois string
			if err := h.db.Sys.QueryRow(context.Background(), `SELECT manifestacao_evento::text FROM notas_compras WHERE id=$1`, id).Scan(&antes); err != nil {
				t.Fatal(err)
			}
			expect(t, c.do("POST", url, body), 409)
			expect(t, c.do("POST", url, map[string]any{"tipo": "confirmacao"}), 409)
			expect(t, c.do("POST", url, map[string]any{"tipo": "nao_realizada", "justificativa": "Justificativa diferente para a operação"}), 409)
			expect(t, c.do("DELETE", "/v1/fiscal/notas-compras/"+id, nil), 409)
			if err := h.db.Sys.QueryRow(context.Background(), `SELECT manifestacao_evento::text FROM notas_compras WHERE id=$1 AND manifestacao_pendente='nao_realizada'`, id).Scan(&depois); err != nil {
				t.Fatal(err)
			}
			if antes != depois || chamadas != 2 {
				t.Fatalf("incerteza histórica perdida, chamadas=%d", chamadas)
			}
			r = c.do("POST", url, body)
			expect(t, r, 200)
			if r.M()["manifestacao_protocolo"] != "135260000000001" || r.M()["manifestacao_enviada"] != true {
				t.Fatal(string(r.Body))
			}
			expect(t, c.do("POST", url, body), 409)
			expect(t, c.do("DELETE", "/v1/fiscal/notas-compras/"+id, nil), 204)
			expect(t, c.do("POST", url, body), 404)
			if chamadas != 3 {
				t.Fatal("enviou evento extra após confirmação ou exclusão")
			}
		})
	}
}
func TestFiscalManifestacaoExclusaoConcorrente(t *testing.T) {
	entrou := make(chan struct{})
	liberar := make(chan struct{})
	var chamadas atomic.Int32
	f := &destinatarioFalso{manifestarFn: func(context.Context, fiscal.Evento, string) (fiscal.Retorno, error) {
		chamadas.Add(1)
		close(entrou)
		<-liberar
		return fiscal.Retorno{CStat: 580}, nil
	}}
	_, c, _ := cenarioEmissao(t, "Excluir evento pendente", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7501, true)}})
	expect(t, r, 200)
	id := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
	base := "/v1/fiscal/notas-compras/" + id
	resultado := make(chan resp, 1)
	go func() { resultado <- c.do("POST", base+"/manifestar", map[string]any{"tipo": "ciencia"}) }()
	select {
	case <-entrou:
	case <-time.After(10 * time.Second):
		t.Fatal("não iniciou envio")
	}
	// Libera o servidor mesmo se a asserção de exclusão falhar.
	excluida := c.do("DELETE", base, nil)
	close(liberar)
	envio := <-resultado
	expect(t, excluida, 409)
	expect(t, envio, 409)
	// Rejeição conclusiva inicial libera a exclusão normal; depois não há novo envio.
	expect(t, c.do("DELETE", base, nil), 204)
	expect(t, c.do("POST", base+"/manifestar", map[string]any{"tipo": "ciencia"}), 404)
	if chamadas.Load() != 1 {
		t.Fatal("enviou nota excluída")
	}
}

func TestFiscalManifestacaoCCCLCCPermiteCorrigirPrimeiraRejeicao(t *testing.T) {
	for _, codigo := range []int{187, 170} {
		t.Run(fmt.Sprint(codigo), func(t *testing.T) {
			f := &destinatarioFalso{codigo: codigo}
			_, c, _ := cenarioEmissao(t, "Cadastro autor do evento", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
			r := c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7400, true)}})
			expect(t, r, 200)
			id := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)
			url := "/v1/fiscal/notas-compras/" + id + "/manifestar"
			r = c.do("POST", url, map[string]any{"tipo": "nao_realizada", "justificativa": "Mercadoria recusada na entrega"})
			expect(t, r, 409)
			if !strings.Contains(string(r.Body), "CNPJ da loja autora do evento") {
				t.Fatalf("rejeição sem orientação: %s", r.Body)
			}
			f.codigo = 0
			expect(t, c.do("POST", url, map[string]any{"tipo": "nao_realizada", "justificativa": "Entrega cancelada pelo fornecedor"}), 200)
		})
	}
}

// X-52: na distribuição real da LUXUS, um procNFe em que a loja não era a destinatária (transportadora, autXML) abortava a consulta
// inteira com 422 e o NSU não andava; a consulta de cada hora falhava sempre no mesmo documento.
func TestFiscalDistribuicaoPulaDocumentoDeOutroDestinatario(t *testing.T) {
	alheio := xmlNFeTeste("22333444000181", "Fornecedor teste", "99888777000166", "Outra empresa", 7401, true)
	nosso := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7402, true)
	resumo := chaveTeste("22333444000181", 55, 1, 7403)
	f := &destinatarioFalso{}
	f.distribuirFn = func(_ context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
		if nsu != "000000000000000" {
			return fiscal.Distribuicao{CStat: 137, UltNSU: nsu, MaxNSU: nsu}, nil
		}
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000004", MaxNSU: "000000000000004", Documentos: []fiscal.DocumentoDFe{
			{NSU: "000000000000001", Schema: "procNFe_v4.00.xsd", XML: alheio},
			{NSU: "000000000000002", Schema: "procNFe_v4.00.xsd", XML: nosso},
			{NSU: "000000000000003", Schema: "procNFe_v4.00.xsd", XML: []byte("<nfeProc>quebrado")},
			{NSU: "000000000000004", Schema: "resNFe_v1.01.xsd", XML: []byte(fmt.Sprintf(`<resNFe><chNFe>%s</chNFe><CNPJ>22333444000181</CNPJ><xNome>Fornecedor teste</xNome><dhEmi>2026-11-01T12:00:00-03:00</dhEmi><vNF>30.00</vNF></resNFe>`, resumo))},
		}}, nil
	}
	_, c, _ := cenarioEmissao(t, "Distribuicao mista", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, r, 200)
	m := r.M()
	if m["nsu"] != "000000000000004" || !strings.Contains(m["mensagem"].(string), "2 documentos ignorados") {
		t.Fatalf("o NSU deveria avançar até o último documento e a resposta contar os ignorados: %s", r.Body)
	}
	var lista struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&lista)
	if lista.Total != 2 {
		t.Fatalf("deveria importar só a nota da loja e o resumo: %+v", lista)
	}
	for _, it := range lista.Items {
		if n := fmt.Sprint(it["numero"]); n == "7401" {
			t.Fatalf("importou a nota de outro destinatário: %v", it)
		}
	}
}

// Revisão da X-52: o procNFe da loja que a importação não lê fica guardado ao menos como resumo (a chave), para alguém recuperá-lo; o
// de outro destinatário segue só pulado.
func TestFiscalDistribuicaoGuardaResumoDoXMLIlegivelDaLoja(t *testing.T) {
	k := chaveTeste("22333444000181", 55, 1, 7501)
	quebrado := []byte(fmt.Sprintf(`<nfeProc><NFe><infNFe Id="NFe%s"><emit><CNPJ>22333444000181</CNPJ><xNome>Fornecedor ilegivel</xNome></emit><dest><CNPJ>%s</CNPJ></dest><total><ICMSTot><vNF>12.34</vNF>`, k, cnpjLoja))
	alheio := []byte(fmt.Sprintf(`<nfeProc><NFe><infNFe Id="NFe%s"><dest><CNPJ>99888777000166</CNPJ></dest>`, chaveTeste("22333444000181", 55, 1, 7502)))
	f := &destinatarioFalso{}
	f.distribuirFn = func(_ context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
		if nsu != "000000000000000" {
			return fiscal.Distribuicao{CStat: 137, UltNSU: nsu, MaxNSU: nsu}, nil
		}
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000002", MaxNSU: "000000000000002", Documentos: []fiscal.DocumentoDFe{
			{NSU: "000000000000001", Schema: "procNFe_v4.00.xsd", XML: quebrado},
			{NSU: "000000000000002", Schema: "procNFe_v4.00.xsd", XML: alheio},
		}}, nil
	}
	_, c, _ := cenarioEmissao(t, "Distribuicao ilegivel", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	r := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, r, 200)
	if m := r.M(); m["nsu"] != "000000000000002" || !strings.Contains(m["mensagem"].(string), "2 documentos ignorados") {
		t.Fatalf("o NSU deveria avançar e contar os dois pulados: %s", r.Body)
	}
	var lista struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&lista)
	if lista.Total != 1 || lista.Items[0]["chave"] != k || fmt.Sprint(lista.Items[0]["numero"]) != "7501" {
		t.Fatalf("o XML ilegível da loja deveria ficar como resumo com a chave %s: %+v", k, lista)
	}
}

// Revisão da X-52: um erro do banco no meio do lote interrompe a distribuição e o NSU não avança (o documento não foi gravado).
func TestFiscalDistribuicaoErroDoBancoNaoAvancaNSU(t *testing.T) {
	ok := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7601, true)
	falha := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 7602, true)
	chaveFalha := chaveTeste("22333444000181", 55, 1, 7602)
	f := &destinatarioFalso{}
	f.distribuirFn = func(_ context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000002", MaxNSU: "000000000000002", Documentos: []fiscal.DocumentoDFe{
			{NSU: "000000000000001", Schema: "procNFe_v4.00.xsd", XML: ok},
			{NSU: "000000000000002", Schema: "procNFe_v4.00.xsd", XML: falha},
		}}, nil
	}
	h, c, x := cenarioEmissao(t, "Distribuicao erro banco", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	ctx := context.Background()
	gatilho := "falha_x52_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := h.db.Sys.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.chave = '%[2]s' THEN RAISE EXCEPTION 'falha simulada do banco'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER %[1]s BEFORE INSERT ON notas_compras FOR EACH ROW EXECUTE FUNCTION %[1]s()`, gatilho, chaveFalha)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = h.db.Sys.Exec(ctx, fmt.Sprintf(`DROP TRIGGER IF EXISTS %[1]s ON notas_compras; DROP FUNCTION IF EXISTS %[1]s()`, gatilho))
	})
	r := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	if r.Status < 500 {
		t.Fatalf("o erro do banco deveria interromper a distribuição: %d %s", r.Status, r.Body)
	}
	var nsu *string
	if err := h.db.Sys.QueryRow(ctx, `SELECT distribuicao_estado->$2->>'nsu' FROM fiscal_lojas WHERE loja_id=$1`, x.b.loja, "2:"+cnpjLoja).Scan(&nsu); err != nil {
		t.Fatal(err)
	}
	if nsu != nil && *nsu != "000000000000000" && *nsu != "" {
		t.Fatalf("o NSU não pode avançar além de um documento que não foi gravado: %v", *nsu)
	}
}
