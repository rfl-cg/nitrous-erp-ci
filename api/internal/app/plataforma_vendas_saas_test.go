package app_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/config"
)

// CD-39 e CD-40: implantação guiada, interessados, origem dos clientes e a chave do cadastro público.

func TestPlataformaVendasSaaSSoDoDono(t *testing.T) {
	h := setupConsole(t)
	donoComDuasEtapas(t, h)
	outro, _ := h.empresa("Empresa Comum Vendas")
	id := uuid.NewString()
	rotas := []struct {
		metodo, caminho string
		corpo           any
	}{
		{"GET", "/v1/plataforma/clientes/implantacao", nil},
		{"GET", "/v1/plataforma/vendas/interessados", nil},
		{"GET", "/v1/plataforma/vendas/origens", nil},
		{"GET", "/v1/plataforma/vendas/interessados/" + id, nil},
		{"GET", "/v1/plataforma/cadastro-publico", nil},
		{"POST", "/v1/plataforma/vendas/interessados", map[string]any{"nome": "Loja Interessada", "origem": "site", "estagio": "novo"}},
		{"PUT", "/v1/plataforma/vendas/interessados/" + id, map[string]any{"nome": "Loja Interessada", "origem": "site", "estagio": "novo"}},
		{"POST", "/v1/plataforma/vendas/interessados/" + id + "/excluir", map[string]any{"motivo": "cadastro_duplicado"}},
		{"PUT", "/v1/plataforma/cadastro-publico", map[string]any{"aberto": false, "motivo": "tentando sem ser o dono"}},
	}
	for _, r := range rotas {
		expect(t, h.anon().do(r.metodo, r.caminho, r.corpo), 401)
		expect(t, outro.do(r.metodo, r.caminho, r.corpo), 404)
	}
}

func TestPlataformaInteressadosEOrigemDosClientes(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Zzvendas Indicadora")
	_, emailB := h.empresa("Zzvendas Nova")
	indicadora, nova := tenantDe(t, h, emailA).String(), tenantDe(t, h, emailB).String()
	url := "/v1/plataforma/vendas/interessados"

	expect(t, dono.do("POST", url, map[string]any{"nome": "X", "origem": "site", "estagio": "novo"}), 422)
	expect(t, dono.do("POST", url, map[string]any{"nome": "Loja Nova", "origem": "radio", "estagio": "novo"}), 422)
	expect(t, dono.do("POST", url, map[string]any{"nome": "Loja Nova", "origem": "site", "estagio": "novo", "email": "errado"}), 422)
	expect(t, dono.do("POST", url, map[string]any{"nome": "Loja Nova", "origem": "site", "estagio": "novo", "valor_proposta": "10.555"}), 422)
	expect(t, dono.do("POST", url, map[string]any{"nome": "Loja Nova", "origem": "indicacao", "estagio": "novo", "indicado_por_empresa_id": uuid.NewString()}), 422)

	envio := map[string]any{"id": uuid.NewString(), "nome": "Loja da Praça", "contato": "Pessoa de Teste", "email": "Interessado@Nitrous.test",
		"telefone": "(11) 90000-0000", "origem": "indicacao", "indicado_por_empresa_id": indicadora, "estagio": "proposta",
		"valor_proposta": "199.9", "observacao": "Pediu proposta.", "proximo_contato": "2031-02-10"}
	r := dono.do("POST", url, envio)
	expect(t, r, http.StatusCreated)
	if x := r.M(); x["email"] != "interessado@nitrous.test" || x["valor_proposta"] != "199.90" || x["indicado_por_nome"] != "Zzvendas Indicadora" {
		t.Fatalf("gravado: %s", r.Body)
	}
	// o mesmo envio repetido (toque duplo, resposta perdida) não grava duas vezes; outro conteúdo é recusado
	expect(t, dono.do("POST", url, envio), http.StatusCreated)
	outroCorpo := map[string]any{"id": envio["id"], "nome": "Outro Nome", "origem": "site", "estagio": "novo"}
	expect(t, dono.do("POST", url, outroCorpo), http.StatusConflict)
	if n := contar(t, h, `SELECT count(*) FROM plataforma_interessados`); n != 1 {
		t.Fatalf("gravados: %d", n)
	}
	// a auditoria não guarda nome, telefone nem e-mail
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'cliente.interessado_criado'`); n != 1 {
		t.Fatalf("auditoria: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE coalesce(alvo_nome,'') || coalesce(motivo,'') || coalesce(dados::text,'') ILIKE ANY(ARRAY['%Praça%', '%interessado@%', '%90000%'])`); n != 0 {
		t.Fatalf("dado pessoal na auditoria: %d", n)
	}

	um := dono.do("GET", url+"/"+envio["id"].(string), nil)
	expect(t, um, 200)
	expect(t, dono.do("GET", url+"/"+uuid.NewString(), nil), 404)
	lista := dono.do("GET", url+"?q=praca", nil)
	expect(t, lista, 200)
	if lista.M()["total"] != float64(1) {
		t.Fatalf("busca sem acento: %s", lista.Body)
	}
	if x := dono.do("GET", url+"?estagio=fechado", nil); x.M()["total"] != float64(0) {
		t.Fatalf("filtro de estágio: %s", x.Body)
	}

	// o estágio muda até virar cliente; uma tela antiga não sobrescreve
	id := envio["id"].(string)
	versao := r.M()["atualizado_em"].(string)
	fechar := map[string]any{"nome": "Loja da Praça", "origem": "indicacao", "indicado_por_empresa_id": indicadora, "estagio": "fechado", "empresa_id": nova, "versao": versao}
	expect(t, dono.do("PUT", url+"/"+id, fechar), 200)
	r = dono.do("PUT", url+"/"+id, fechar)
	expect(t, r, http.StatusConflict)
	if !strings.Contains(string(r.Body), "versao_desatualizada") {
		t.Fatalf("conflito de versão: %s", r.Body)
	}
	// a empresa já está ligada a outro cadastro
	expect(t, dono.do("POST", url, map[string]any{"nome": "Duplicado", "origem": "site", "estagio": "fechado", "empresa_id": nova}), 422)
	expect(t, dono.do("PUT", url+"/"+uuid.NewString(), map[string]any{"nome": "Sumido", "origem": "site", "estagio": "novo"}), 404)

	origens := dono.do("GET", "/v1/plataforma/vendas/origens?q=zzvendas", nil)
	expect(t, origens, 200)
	var o struct {
		Total int
		Items []struct {
			Empresa     string
			Origem      string
			IndicadoPor string `json:"indicado_por"`
			Indicacoes  int
		}
	}
	origens.JSON(&o)
	if o.Total != 2 || o.Items[0].Empresa != "Zzvendas Nova" || o.Items[0].Origem != "indicacao" || o.Items[0].IndicadoPor != "Zzvendas Indicadora" ||
		o.Items[1].Origem != "" || o.Items[1].Indicacoes != 1 {
		t.Fatalf("origem dos clientes: %s", origens.Body)
	}

	expect(t, dono.do("POST", url+"/"+id+"/excluir", map[string]any{"motivo": "Loja da Praça, (00) 90000-0000"}), 422)
	expect(t, dono.do("POST", url+"/"+id+"/excluir", map[string]any{"motivo": "pedido_do_interessado"}), http.StatusNoContent)
	expect(t, dono.do("POST", url+"/"+id+"/excluir", map[string]any{"motivo": "pedido_do_interessado"}), 404)
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'cliente.interessado_excluido' AND motivo = 'Pedido do interessado'`); n != 1 {
		t.Fatalf("motivo fixo na auditoria: %d", n)
	}
	// excluído o cadastro, a auditoria inteira continua sem os dados pessoais dele
	if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE coalesce(alvo_nome,'') || coalesce(motivo,'') || coalesce(dados::text,'') ILIKE ANY(ARRAY['%Praça%', '%interessado@%', '%90000%'])`); n != 0 {
		t.Fatalf("dado pessoal na auditoria depois da exclusão: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM plataforma_interessados`); n != 0 {
		t.Fatalf("excluído: %d", n)
	}

	// apagar a empresa apaga o cadastro dela; uma empresa sem loja, para a remoção não depender das outras tabelas
	avulsa := uuid.NewString()
	execSys(t, h, `INSERT INTO tenants (id, nome) VALUES ($1, 'Zzvendas Avulsa')`, avulsa)
	expect(t, dono.do("POST", url, map[string]any{"nome": "Some junto", "origem": "site", "estagio": "fechado", "empresa_id": avulsa}), http.StatusCreated)
	execSys(t, h, `DELETE FROM tenants WHERE id = $1`, avulsa)
	if n := contar(t, h, `SELECT count(*) FROM plataforma_interessados`); n != 0 {
		t.Fatalf("o cadastro some com a empresa: %d", n)
	}
}

func TestPlataformaImplantacaoGuiada(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	cliente, email := h.empresa("Zzimplanta Comércio")
	id := tenantDe(t, h, email).String()
	type linha struct {
		EmpresaID string `json:"empresa_id"`
		Empresa   string
		Feitos    int
		Total     int
		ParouEm   string `json:"parou_em"`
		ParouEmID string `json:"parou_em_id"`
		Passos    []struct {
			ID    string
			Feito bool
		}
	}
	ler := func(consulta string) []linha {
		t.Helper()
		r := dono.do("GET", "/v1/plataforma/clientes/implantacao?"+consulta, nil)
		expect(t, r, 200)
		var out struct{ Items []linha }
		r.JSON(&out)
		return out.Items
	}
	l := ler("q=zzimplanta")
	if len(l) != 1 || l[0].ParouEmID != "empresa" || l[0].ParouEm != "Dados da empresa" || l[0].Total != 8 || len(l[0].Passos) != 8 {
		t.Fatalf("empresa nova: %+v", l)
	}
	// duas empresas com andamentos diferentes: ler os dados de uma no lugar da outra não passa
	montarVendas(t, cliente) // primeiro produto e primeiro cliente
	expect(t, cliente.do("POST", "/v1/painel/implantacao/plano_contas/revisar", nil), 200)
	outra, emailOutra := h.empresa("Zzimplanta Segunda")
	expect(t, outra.do("POST", "/v1/painel/implantacao/formas_pagamento/revisar", nil), 200)
	idOutra := tenantDe(t, h, emailOutra).String()
	porEmpresa := map[string]linha{}
	for _, x := range ler("q=zzimplanta") {
		porEmpresa[x.EmpresaID] = x
	}
	if len(porEmpresa) != 2 {
		t.Fatalf("duas empresas: %+v", porEmpresa)
	}
	for _, caso := range []struct {
		empresa string
		pessoa  *client
		feitos  []string
	}{{id, cliente, []string{"plano_contas", "produtos", "clientes"}}, {idOutra, outra, []string{"formas_pagamento"}}} {
		x := porEmpresa[caso.empresa]
		// os mesmos passos do checklist do ERP, na mesma ordem
		erp := caso.pessoa.do("GET", "/v1/painel/implantacao", nil)
		expect(t, erp, 200)
		var p struct {
			Passos []struct {
				ID    string
				Feito bool
			}
		}
		erp.JSON(&p)
		if len(x.Passos) != len(p.Passos) {
			t.Fatalf("passos: console %+v, ERP %+v", x.Passos, p.Passos)
		}
		feitos, parou := 0, ""
		for i, passo := range p.Passos {
			if x.Passos[i].ID != passo.ID || x.Passos[i].Feito != passo.Feito {
				t.Fatalf("%s, passo %d: console %+v, ERP %+v", x.Empresa, i, x.Passos[i], passo)
			}
			if passo.Feito {
				feitos++
			} else if parou == "" {
				parou = passo.ID
			}
		}
		marcados := map[string]bool{}
		for _, passo := range x.Passos {
			marcados[passo.ID] = passo.Feito
		}
		for _, nome := range []string{"plano_contas", "formas_pagamento", "produtos", "clientes", "venda"} {
			if marcados[nome] != slices.Contains(caso.feitos, nome) {
				t.Fatalf("%s, %s: %+v", x.Empresa, nome, x.Passos)
			}
		}
		if x.Feitos != feitos || x.ParouEmID != parou {
			t.Fatalf("%s: feitos %d (ERP %d), parou em %q (ERP %q)", x.Empresa, x.Feitos, feitos, x.ParouEmID, parou)
		}
	}
	if len(ler("passo=empresa&q=zzimplanta")) != 2 || len(ler("passo=venda&q=zzimplanta")) != 0 || len(ler("filtro=concluidas&q=zzimplanta")) != 0 {
		t.Fatal("filtros por passo e situação")
	}
	// a empresa pedida pelo endereço aparece mesmo fora do filtro
	if x := ler("filtro=concluidas&empresa=" + id); len(x) != 1 || x[0].EmpresaID != id {
		t.Fatalf("por empresa: %+v", x)
	}
	expect(t, dono.do("GET", "/v1/plataforma/clientes/implantacao?empresa=abc", nil), 422)
	// a ajuda dada é o contato da saúde dos clientes
	expect(t, dono.do("POST", "/v1/plataforma/clientes/"+id+"/contatos", map[string]any{"resumo": "Ajuda com o cadastro da empresa."}), http.StatusCreated)
	r := dono.do("GET", "/v1/plataforma/clientes/implantacao?empresa="+id, nil)
	if !strings.Contains(string(r.Body), "ultimo_contato_em") {
		t.Fatalf("último contato: %s", r.Body)
	}
	// suspensa sai da implantação
	execSys(t, h, `UPDATE tenants SET situacao = 'suspensa' WHERE id = $1`, id)
	if x := ler("filtro=todas&q=zzimplanta"); len(x) != 1 || x[0].EmpresaID != idOutra {
		t.Fatalf("suspensa não aparece: %+v", x)
	}
}

func TestPlataformaCadastroPublicoPelaChaveEPeloAmbiente(t *testing.T) {
	h := setupConsole(t)
	// a chave é da plataforma e não é apagada entre os testes: sem isto o cadastro ficaria fechado para os demais
	t.Cleanup(func() { execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'cadastro_publico'`) })
	execSys(t, h, `DELETE FROM plataforma_config WHERE chave = 'cadastro_publico'`)
	dono := donoComDuasEtapas(t, h)
	cadastrar := func(email string) resp {
		return h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": "Loja " + email, "nome": "Admin", "email": email, "senha": "senha-forte-123"})
	}
	aberto := func() any { return h.anon().do("GET", "/v1/auth/opcoes", nil).M()["cadastro_aberto"] }
	estado := func() map[string]any {
		r := dono.do("GET", "/v1/plataforma/cadastro-publico", nil)
		expect(t, r, 200)
		return r.M()
	}
	// sem a chave: como sempre
	if e := estado(); e["aberto"] != true || e["chave_do_console"] != true || e["servidor_permite"] != true || aberto() != true {
		t.Fatalf("padrão: %v", e)
	}
	expect(t, dono.do("PUT", "/v1/plataforma/cadastro-publico", map[string]any{"aberto": false, "motivo": "curto"}), 422)
	r := dono.do("PUT", "/v1/plataforma/cadastro-publico", map[string]any{"aberto": false, "motivo": "Fechar até a próxima turma"})
	expect(t, r, 200)
	if r.M()["aberto"] != false || aberto() != false {
		t.Fatalf("fechado pelo console: %s", r.Body)
	}
	expect(t, cadastrar("fechado-console@nitrous.test"), 403)
	expect(t, h.anon().do("GET", "/v1/auth/planos", nil), 404)
	if contarSys(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'config.cadastro_publico'`) != 1 {
		t.Fatal("auditoria")
	}
	expect(t, dono.do("PUT", "/v1/plataforma/cadastro-publico", map[string]any{"aberto": true, "motivo": "Abrir o cadastro de novo"}), 200)
	expect(t, cadastrar("reaberto@nitrous.test"), 200)

	// o ambiente é o teto: com o cadastro fechado no servidor, a chave do console não abre
	fechado := setupCfg(t, func(c *config.Config) { consoleCfg(c); c.CadastroFechado = true })
	execSys(t, fechado, `DELETE FROM plataforma_config WHERE chave = 'cadastro_publico'`)
	r = fechado.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": "Loja Teto", "nome": "Admin", "email": "teto@nitrous.test", "senha": "senha-forte-123"})
	expect(t, r, 403)
	if fechado.anon().do("GET", "/v1/auth/opcoes", nil).M()["cadastro_aberto"] != false {
		t.Fatal("opções com o ambiente fechado")
	}
}

func TestMCPServicosDoPlano(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Servicos")
	agente := h.sessaoMCP(t, c)
	comparar := func(passo string) servicosDaConta {
		t.Helper()
		got, err := chamarMCP(agente, "consultar_servicos_do_plano", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		bruto, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			servicosDaConta
			BloqueioAtivo bool `json:"bloqueio_ativo"`
		}
		if err := json.Unmarshal(bruto, &m); err != nil {
			t.Fatal(err)
		}
		web := servicosDe(t, c)
		if m.BloqueioAtivo != web.Ativo || len(m.Servicos) != len(web.Servicos) || (len(web.Servicos) > 0 && !reflect.DeepEqual(m.Servicos, web.Servicos)) {
			t.Fatalf("%s: MCP %s, HTTP %+v", passo, bruto, web)
		}
		return web
	}
	comparar("bloqueio desativado")
	// com o bloqueio ativado e a empresa fora do plano, as listas têm conteúdo e continuam iguais
	foraDoPlano(t, h, empresaDe(t, h, "Loja MCP Servicos"))
	ligarBloqueio(t, h)
	web := comparar("bloqueio ativado")
	contratado := map[string]bool{}
	for _, x := range web.Servicos {
		contratado[x.Codigo] = x.Contratado
	}
	if tem, ok := contratado["fiscal"]; !web.Ativo || !ok || tem {
		t.Fatalf("serviço fora do plano: %+v", web)
	}
}
