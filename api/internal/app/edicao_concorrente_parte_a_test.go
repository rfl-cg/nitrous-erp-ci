package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/numeracao"
)

func TestEdicaoConcorrenteParteA(t *testing.T) {
	h := setup(t)
	conta := func(nome, email string) *client {
		r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{
			"empresa": nome, "nome": "Admin Versão", "email": email, "senha": "senha-forte-123",
		})
		expect(t, r, 200)
		return &client{h: h, token: r.M()["access_token"].(string)}
	}
	c := conta("Edição concorrente parte A", "versao-parte-a@nitrous.test")
	base := carregarBase(t, c)
	loja := "/v1/lojas/" + base.loja
	ler := func(t *testing.T, rota string) map[string]any {
		t.Helper()
		r := c.do("GET", rota, nil)
		expect(t, r, 200)
		return r.M()
	}
	token := func(t *testing.T, rota string) string {
		t.Helper()
		versao, ok := ler(t, rota)["atualizado_em"].(string)
		if !ok || versao == "" {
			t.Fatalf("%s sem versão", rota)
		}
		return versao
	}
	conflito := func(t *testing.T, r resp) {
		t.Helper()
		expect(t, r, 409)
		if r.Header.Get("Content-Type") != "application/problem+json" || r.M()["type"] != "/problemas/versao_desatualizada" ||
			r.M()["detail"] != "Este registro mudou desde que você abriu. Recarregue para ver a versão atual." {
			t.Fatalf("tipo do problema: %s", r.Body)
		}
	}
	editar := func(t *testing.T, put, get string, corpo map[string]any) {
		t.Helper()
		versao := token(t, get)
		corpo["versao"] = versao
		expect(t, c.do("PUT", put, corpo), 200)
		if token(t, get) == versao {
			t.Fatal("gravação não avançou a versão")
		}
		conflito(t, c.do("PUT", put, corpo))
		delete(corpo, "versao")
		expect(t, c.do("PUT", put, corpo), 200)
	}

	t.Run("funcionário e foto", func(t *testing.T) {
		corpo := map[string]any{"nome": "Funcionária teste", "lojas": []string{base.loja}, "acesso": map[string]any{"permitir": false}}
		r := c.do("POST", "/v1/funcionarios", corpo)
		expect(t, r, 201)
		rota := "/v1/funcionarios/" + r.M()["id"].(string)
		corpo["nome"] = "Funcionária editada"
		editar(t, rota, rota, corpo)

		versao := token(t, rota)
		png := pngEdicaoParteA(t)
		expect(t, c.upload(rota+"/foto?versao="+url.QueryEscape(versao), "foto.png", png), 200)
		conflito(t, c.upload(rota+"/foto?versao="+url.QueryEscape(versao), "foto.png", png))
		expect(t, c.upload(rota+"/foto", "foto.png", png), 200)
	})

	t.Run("loja e fiscal", func(t *testing.T) {
		fiscal := "/v1/fiscal/config"
		versao := token(t, fiscal)
		corpo := map[string]any{"nome": "Loja editada", "versao": versao}
		expect(t, c.do("PUT", loja, corpo), 200)
		conflito(t, c.do("PUT", loja, corpo))
		conflito(t, c.do("PUT", fiscal, configBody(map[string]any{"versao": versao})))
		delete(corpo, "versao")
		expect(t, c.do("PUT", loja, corpo), 200)
		editar(t, fiscal, fiscal, configBody(nil))
		empresa := ler(t, loja+"/empresa")
		delete(empresa, "atualizado_em")
		editar(t, loja+"/empresa", loja+"/empresa", empresa)
		editar(t, loja+"/aliquotas", loja+"/aliquotas", map[string]any{"itens": []map[string]any{{"nome": "ICMS", "percentual": "10"}}})
		nfse := "/v1/fiscal/nfse/config"
		editar(t, nfse, nfse, configNFSe(nil))

		logo := loja + "/logo"
		versao = token(t, logo)
		png := pngEdicaoParteA(t)
		expect(t, c.upload(logo+"?versao="+url.QueryEscape(versao), "logo.png", png), 200)
		conflito(t, c.upload(logo+"?versao="+url.QueryEscape(versao), "logo.png", png))
		expect(t, c.upload(logo, "logo.png", png), 200)

		versao = token(t, fiscal)
		senha := "senha-certificado-teste"
		pfx := certificadoA1(t, cnpjLoja, senha)
		cert := map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": senha, "versao": versao}
		enviado := c.do("PUT", "/v1/fiscal/certificado", cert)
		expect(t, enviado, 200)
		conflito(t, c.do("PUT", "/v1/fiscal/certificado", cert))
		versaoCert := enviado.M()["atualizado_em"].(string)
		salvo := c.do("PUT", fiscal, configBody(map[string]any{"versao": versaoCert}))
		expect(t, salvo, 200)
		remover := func(v string) resp {
			return c.do("DELETE", "/v1/fiscal/certificado?versao="+url.QueryEscape(v), nil)
		}
		conflito(t, remover(versaoCert))
		removido := remover(salvo.M()["atualizado_em"].(string))
		expect(t, removido, 204)
		versaoRemocao := removido.Header.Get("X-Atualizado-Em")
		if versaoRemocao == "" {
			t.Fatal("remoção do certificado sem versão no cabeçalho")
		}
		expect(t, c.do("PUT", fiscal, configBody(map[string]any{"versao": versaoRemocao})), 200)
		delete(cert, "versao")
		expect(t, c.do("PUT", "/v1/fiscal/certificado", cert), 200)
	})

	t.Run("config fiscal preserva números reservados após abrir a ficha", func(t *testing.T) {
		cliente := conta("Sequência fiscal", "versao-sequencia-fiscal@nitrous.test")
		x := montarFiscal(t, cliente)
		fiscal := "/v1/fiscal/config"
		aberta := cliente.do("GET", fiscal, nil)
		expect(t, aberta, 200)
		nfe := cliente.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "10"))
		expect(t, nfe, 201)
		nfce := cliente.do("POST", "/v1/fiscal/nfce", notaBody(x, "Venda de mercadoria", nil, "1", "10"))
		expect(t, nfce, 201)
		corpo := configBody(map[string]any{"versao": aberta.M()["atualizado_em"], "nfe_ultimo_original": 0, "nfce_ultimo_original": 0})
		salva := cliente.do("PUT", fiscal, corpo)
		expect(t, salva, 200)
		for campo, nota := range map[string]resp{"nfe": nfe, "nfce": nfce} {
			if ultimo := salva.M()[campo].(map[string]any)["ultimo"]; ultimo != nota.M()["numero"] {
				t.Fatalf("%s recuou o contador para %v, reservado %v", campo, ultimo, nota.M()["numero"])
			}
		}
		corpo["versao"] = salva.M()["atualizado_em"]
		corpo["nfe_ultimo_original"] = nfe.M()["numero"]
		r := cliente.do("PUT", fiscal, corpo)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "O último número não pode ser menor") {
			t.Fatalf("mensagem de redução do contador: %s", r.Body)
		}
	})

	t.Run("ajuste de numeração usa apenas o escopo do editor", func(t *testing.T) {
		const empresa = "Escopo da numeração"
		lojas := novoCenarioLojas(t, h, empresa)
		outra := lojas.admin
		x := montarVendas(t, outra)
		estoque, vendas := "/v1/estoque/numeracao", "/v1/vendas-numeracao"
		e, v := outra.do("GET", estoque, nil), outra.do("GET", vendas, nil)
		expect(t, e, 200)
		expect(t, v, 200)
		expect(t, outra.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente com novo código"}), 201)
		reservar(t, h, empresa, uuid.MustParse(lojas.lojaB), numeracao.Venda)
		corpoVendas := map[string]any{"versao": v.M()["atualizado_em"], "orcamentos": 4, "vendas": 5}
		expect(t, outra.do("PUT", vendas, corpoVendas), 200)
		expect(t, outra.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08",
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)
		corpoEstoque := map[string]any{"versao": e.M()["atualizado_em"], "cotacoes": 11, "compras": 12, "ajustes": 13, "transferencias": 14}
		salva := outra.do("PUT", estoque, corpoEstoque)
		expect(t, salva, 200)
		conflito(t, outra.do("PUT", estoque, corpoEstoque))
		corpoEstoque["versao"] = salva.M()["atualizado_em"]
		corpoEstoque["cotacoes"] = 15
		expect(t, outra.do("PUT", estoque, corpoEstoque), 200)
	})

	t.Run("notas e atividades", func(t *testing.T) {
		x := montarNFSe(t, c)
		atividade := map[string]any{"nome": "Instalação", "codigo_tributacao": "010101"}
		nfe := notaBody(x, "Venda de mercadoria", map[string]any{"pessoa_id": x.cliente}, "1", "10")
		nfce := notaBody(x, "Venda de mercadoria", nil, "1", "10")
		for _, caso := range []struct {
			rota, tabela, status string
			corpo                map[string]any
		}{
			{"/v1/fiscal/nfe", "notas_fiscais", "rejeitada", nfe},
			{"/v1/fiscal/nfce", "notas_fiscais", "rejeitada", nfce},
			{"/v1/fiscal/nfse", "notas_servico", "reprovada", notaServicoBody(x, nil)},
			{"/v1/fiscal/nfse/atividades", "", "", atividade},
		} {
			t.Run(caso.rota, func(t *testing.T) {
				r := c.do("POST", caso.rota, caso.corpo)
				expect(t, r, 201)
				id := r.M()["id"].(string)
				rota := caso.rota + "/" + id
				editar(t, rota, rota, caso.corpo)
				if caso.tabela == "" {
					return
				}
				versao := token(t, rota)
				if _, err := h.db.Sys.Exec(context.Background(), "UPDATE "+caso.tabela+" SET status=$1 WHERE id=$2", caso.status, id); err != nil {
					t.Fatal(err)
				}
				caso.corpo["versao"] = versao
				conflito(t, c.do("PUT", rota, caso.corpo))
			})
		}
	})

	t.Run("configurações", func(t *testing.T) {
		for _, caso := range []struct {
			rota  string
			corpo map[string]any
		}{
			{"/configuracoes/gerais", map[string]any{"registros_por_pagina": 30, "bloquear_documento_repetido": true}},
			{"/config/avisos-email", map[string]any{"avisos": []map[string]any{{"tipo": "certificado", "ativo": false, "antecedencia": 7, "destinatarios": []string{}}}}},
			{"/config/emails", map[string]any{"modo": "sistema"}},
			{"/config/fechamento", map[string]any{"area": "vendas", "bloqueado_ate": ""}},
			{"/config/mcp", map[string]any{"expira_horas": 48, "dono_aprova": true, "regras": []any{}}},
			{"/estoque/numeracao", map[string]any{"cotacoes": 170, "compras": 171, "ajustes": 172, "transferencias": 173}},
			{"/vendas-numeracao", map[string]any{"orcamentos": 174, "vendas": 175}},
			{"/financeiro/numeracao", map[string]any{"lancamentos": 176}},
			{"/config/numeracoes", map[string]any{"ultimos": []map[string]any{{"tipo": "lancamento", "ultimo": 177}}}},
		} {
			t.Run(caso.rota, func(t *testing.T) { editar(t, "/v1"+caso.rota, "/v1"+caso.rota, caso.corpo) })
		}
	})

	t.Run("MCP atualiza loja", func(t *testing.T) {
		regrasMCP(t, c, true, map[string]string{"sistema": "liberar"})
		agente, _ := novoAgente(t, h, c, "Concorrência da loja")
		versao := token(t, "/v1/fiscal/config")
		campos := map[string]any{"nome": "Loja alterada pelo agente", "versao": versao}
		args := map[string]any{"id": base.loja, "campos": campos}
		if r := agente.chama("atualizar_loja", args); r.IsError || !strings.Contains(textoMCP(r), campos["nome"].(string)) {
			t.Fatalf("edição com campos.versao: %s", textoMCP(r))
		}
		if r := agente.chama("atualizar_loja", args); !r.IsError || !strings.Contains(textoMCP(r), "Este registro mudou desde que você abriu.") {
			t.Fatalf("conflito pelo MCP: %s", textoMCP(r))
		}
		if r := agente.chama("atualizar_loja", map[string]any{"id": base.loja, "nome": "Loja legada pelo MCP"}); r.IsError {
			t.Fatalf("edição legada pelo MCP: %s", textoMCP(r))
		}
	})

	t.Run("alçada, modo e webhook", func(t *testing.T) {
		alcada := "/v1/config/alcada"
		regra := map[string]any{"tipo": "compra", "limite": "100.00", "ativo": true, "versao": "0001-01-01T00:00:00Z"}
		expect(t, c.do("PUT", alcada, regra), 200)
		conflito(t, c.do("PUT", alcada, regra))
		delete(regra, "versao")
		expect(t, c.do("PUT", alcada, regra), 200)
		outra := conta("Edição concorrente numeração", "versao-parte-a-numeracao@nitrous.test")
		conf := "/v1/config/numeracoes"
		r := outra.do("GET", conf, nil)
		expect(t, r, 200)
		modo := map[string]any{"modo": "unico", "versao": r.M()["atualizado_em"]}
		expect(t, outra.do("PUT", conf+"/modo", modo), 200)
		conflito(t, outra.do("PUT", conf+"/modo", modo))
		delete(modo, "versao")
		expect(t, outra.do("PUT", conf+"/modo", modo), 200)

		corpo := map[string]any{"nome": "Webhook teste", "url": "https://8.8.8.8/teste", "versao": 1, "eventos": []string{"*"}}
		r = c.do("POST", "/v1/webhooks", corpo)
		expect(t, r, 201)
		rota := "/v1/webhooks/" + r.M()["webhook"].(map[string]any)["id"].(string)
		comVersao := rota + "?versao=" + url.QueryEscape(token(t, rota))
		expect(t, c.do("PUT", comVersao, corpo), 200)
		conflito(t, c.do("PUT", comVersao, corpo))
		expect(t, c.do("PUT", rota, corpo), 200)
	})
}

func pngEdicaoParteA(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
