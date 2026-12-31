package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
)

func TestRelatoriosCadastrosR07(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "R07")
	c := x.admin
	outro, _ := h.empresa("R07 outra empresa")
	for _, cli := range []*client{c, outro} {
		for _, rota := range []string{"fornecedores", "transportadoras"} {
			expect(t, cli.do("POST", "/v1/"+rota, clientePF("52998224725", "Pessoa R07", "Salvador")), 201)
		}
		for _, rota := range []string{"produtos", "servicos"} {
			expect(t, cli.do("POST", "/v1/"+rota, map[string]any{"nome": "Item R07", "custo": "10,00", "lojas": []map[string]any{{"loja_id": lojaAtual(cli)}}}), 201)
		}
	}
	for _, id := range []string{"fornecedores", "transportadoras", "produtos", "servicos", "funcionarios"} {
		t.Run(id, func(t *testing.T) {
			g := gerarRel(t, c, "/v1/relatorios/"+id+"?colunas=nome")
			if g.Total < 1 {
				t.Fatal("cadastro ausente", g)
			}
			if id != "funcionarios" && g.Total != 1 {
				t.Fatal("isolamento", g.Total)
			}
			if vazio := gerarRel(t, c, "/v1/relatorios/"+id+"?nome=inexistente"); vazio.Total != 0 {
				t.Fatal("filtro nome", vazio)
			}
			expect(t, c.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&colunas=nome", nil), 200)
			if id == "fornecedores" || id == "transportadoras" || id == "funcionarios" {
				if g := gerarRel(t, c, "/v1/relatorios/"+id+"?de=2099-01-01"); g.Total != 0 {
					t.Fatal("cadastrado em", g)
				}
			}
		})
	}
	// Situação cadastral e saldo restrito reutilizam as regras das listas.
	for _, rota := range []string{"fornecedores", "transportadoras"} {
		p := clientePF("11144477735", "Inativo R07", "Salvador")
		p["ativo"] = false
		expect(t, c.do("POST", "/v1/"+rota, p), 201)
		g := gerarRel(t, c, "/v1/relatorios/"+rota+"?situacao=inativo&colunas=nome,situacao")
		if g.Total != 1 {
			t.Fatal("inativos", g)
		}
	}
	rprod := c.do("POST", "/v1/produtos", map[string]any{"nome": "Saldo R07", "custo": "12,00", "lojas": []map[string]any{{"loja_id": x.lojaA, "atual": "8"}}})
	expect(t, rprod, 201)
	expect(t, x.adminB.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": rprod.M()["id"], "quantidade": "4"}}}), 201)
	leitor := usuarioComLojas(t, h, c, "R07 saldo", []string{"relatorios.cadastros.ver", "itens.produtos.ver"}, []string{x.lojaA})
	gsaldo := gerarRel(t, leitor, "/v1/relatorios/produtos?nome=Saldo&loja_id=todas&colunas=nome,estoque")
	if gsaldo.Total != 1 || gsaldo.linhas()[0][1] != "8.000" {
		t.Fatal("saldo por loja", gsaldo)
	}

	base := carregarBase(t, c)
	_, errPreco := h.db.Sys.Exec(context.Background(), `INSERT INTO item_precos(tenant_id,item_id,tabela_id,valor) SELECT tenant_id,id,$2,19.90 FROM itens WHERE id=$1 ON CONFLICT(item_id,tabela_id) DO UPDATE SET valor=EXCLUDED.valor`, rprod.M()["id"], base.tabela)
	if errPreco != nil {
		t.Fatal(errPreco)
	}
	colPreco := "preco_" + strings.ReplaceAll(base.tabela, "-", "")
	precos := gerarRel(t, c, "/v1/relatorios/produtos?nome=Saldo&colunas=nome,"+colPreco)
	if precos.Total != 1 || precos.linhas()[0][1] != "19.90" {
		t.Fatal("coluna por tabela", precos)
	}

	// Datas são comparadas por mês e dia: 29/02 não depende do ano atual.
	for i, data := range []string{"2000-02-29", "1990-12-31", "1990-01-01"} {
		p := clientePF([]string{"11144477735", "52998224725", "12345678909"}[i], fmt.Sprintf("Aniversário %d", i), "Salvador")
		p["data_nascimento"] = data
		expect(t, c.do("POST", "/v1/clientes", p), 201)
	}
	primeiro := clientePF("39053344705", "Primeiro de fevereiro", "Salvador")
	primeiro["data_nascimento"] = "2001-02-01"
	primeiro["ativo"] = false
	expect(t, c.do("POST", "/v1/clientes", primeiro), 201)

	expect(t, c.do("GET", "/v1/relatorios/aniversariantes", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/aniversariantes?mes=13", nil), 422)
	csv := c.do("GET", "/v1/relatorios/aniversariantes/exportar?mes=2&tipo=cliente&formato=csv&colunas=nome,nascimento", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "29/02/2000") {
		t.Fatal("CSV de aniversariantes", string(csv.Body))
	}
	for _, mes := range []string{"1", "2", "12"} {
		g := gerarRel(t, c, "/v1/relatorios/aniversariantes?mes="+mes+"&tipo=cliente&colunas=nome,nascimento")
		quer := 1
		if mes == "2" {
			quer = 2
		}
		if g.Total != quer {
			t.Fatalf("mês %s: %v", mes, g)
		}
	}
	fevereiro := gerarRel(t, c, "/v1/relatorios/aniversariantes?mes=2&tipo=cliente&colunas=nome,nascimento")
	if fevereiro.linhas()[0][0] != "Primeiro de fevereiro" || fevereiro.linhas()[1][1] != "29/02/2000" {
		t.Fatal("ordem por dia", fevereiro)
	}
	inativos := gerarRel(t, c, "/v1/relatorios/aniversariantes?mes=2&tipo=cliente&situacao=inativo")
	if inativos.Total != 1 {
		t.Fatal("aniversariantes inativos", inativos)
	}
	for _, cli := range []*client{c, outro} {
		me := cli.do("GET", "/v1/auth/me", nil).M()
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET data_nascimento='1990-02-02' WHERE id=$1`, me["funcionario_id"]); err != nil {
			t.Fatal(err)
		}
	}
	funcionarios := gerarRel(t, c, "/v1/relatorios/funcionarios?colunas=nome,nascimento")
	for _, l := range funcionarios.linhas() {
		if l[1] != "" && l[1] != "02/02/1990" {
			t.Fatal("nascimento funcionario", l)
		}
	}
	aniversariosFunc := gerarRel(t, c, "/v1/relatorios/aniversariantes?mes=2&tipo=funcionario")
	if aniversariosFunc.Total != 1 {
		t.Fatal("isolamento funcionarios", aniversariosFunc)
	}

	if g := gerarRel(t, outro, "/v1/relatorios/aniversariantes?mes=2&tipo=cliente"); g.Total != 0 {
		t.Fatal("isolamento aniversariantes", g)
	}
	expect(t, c.do("GET", "/v1/relatorios/aniversariantes?mes="+strings.TrimLeft(br.Hoje()[5:7], "0"), nil), 200)
	u := usuarioComLojas(t, h, c, "R07 restrito", []string{"relatorios.cadastros.ver", "itens.produtos.ver", "itens.servicos.ver", "cadastros.funcionarios.ver", "cadastros.clientes.ver"}, []string{x.lojaA})
	// Custo só para quem tem relatorios.custos.ver: coluna ausente e ordenação recusada.
	semCusto := usuarioComLojas(t, h, c, "R07 sem custo", []string{"relatorios.cadastros.ver", "itens.produtos.ver", "itens.servicos.ver"}, []string{x.lojaA})
	for _, id := range []string{"produtos", "servicos"} {
		if com := gerarRel(t, c, "/v1/relatorios/"+id+"?colunas=nome,custo"); com.Total < 1 || len(com.linhas()[0]) != 2 {
			t.Fatal("administrador vê o custo", id, com)
		}
		padrao := gerarRel(t, semCusto, "/v1/relatorios/"+id)
		for _, col := range padrao.Blocos[0].Colunas {
			if col.ID == "custo" {
				t.Fatal("custo exposto sem permissão", id)
			}
		}
		expect(t, semCusto.do("GET", "/v1/relatorios/"+id+"?colunas=nome,custo", nil), 422)
		expect(t, semCusto.do("GET", "/v1/relatorios/"+id+"?sort=custo", nil), 422)
		expect(t, semCusto.do("GET", "/v1/relatorios/"+id+"/exportar?formato=csv&colunas=nome,custo", nil), 422)
	}
	// Funcionário só da loja B não aparece para quem só enxerga a loja A.
	funcB := usuarioComLojas(t, h, c, "R07 so B", []string{"relatorios.cadastros.ver"}, []string{x.lojaB})
	_ = funcB
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE funcionarios SET data_nascimento='1985-12-12' WHERE nome='Usuário R07 so B'`); err != nil {
		t.Fatal(err)
	}
	if g := gerarRel(t, c, "/v1/relatorios/funcionarios?nome=R07%20so%20B&loja_id=todas"); g.Total != 1 {
		t.Fatal("administrador vê o funcionário da loja B", g)
	}
	if g := gerarRel(t, u, "/v1/relatorios/funcionarios?nome=R07%20so%20B"); g.Total != 0 || len(g.linhas()) != 0 {
		t.Fatal("funcionário da loja B visível na loja A", g)
	}
	if g := gerarRel(t, c, "/v1/relatorios/aniversariantes?mes=12&tipo=funcionario&loja_id=todas&colunas=nome"); g.Total != 1 || g.linhas()[0][0] != "Usuário R07 so B" {
		t.Fatal("administrador vê o aniversariante da loja B", g)
	}
	if g := gerarRel(t, u, "/v1/relatorios/aniversariantes?mes=12&tipo=funcionario&colunas=nome"); g.Total != 0 {
		t.Fatal("aniversariante da loja B visível na loja A", g)
	}
	expect(t, u.do("GET", "/v1/relatorios/aniversariantes?mes=2&tipo=fornecedor", nil), 403)
	// Datas ordenam cronologicamente, não pelo texto DD/MM/AAAA.
	cron := gerarRel(t, c, "/v1/relatorios/funcionarios?loja_id=todas&colunas=nome,nascimento&sort=nascimento&order=asc")
	if l := cron.linhas(); len(l) < 2 || l[0][1] != "12/12/1985" || l[1][1] != "02/02/1990" {
		t.Fatal("ordem cronológica de nascimento", cron)
	}
	for _, id := range []string{"produtos", "servicos", "funcionarios", "aniversariantes"} {
		expect(t, u.do("GET", "/v1/relatorios/"+id+"?loja_id="+x.lojaB+map[bool]string{true: "&mes=2"}[id == "aniversariantes"], nil), 403)
	}
	expect(t, u.do("GET", "/v1/relatorios/fornecedores", nil), 403)
	s := h.sessaoMCPNome(t, c, "R07", "mcp:read")
	for _, id := range []string{"fornecedores", "transportadoras", "funcionarios", "produtos", "servicos", "aniversariantes"} {
		f := map[string]string{}
		if id == "aniversariantes" {
			f["mes"] = "2"
		}
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": id, "filtros": f}})
		if err != nil {
			t.Fatalf("MCP %s: %v", id, err)
		}
		// SEG-19: cadastros.funcionarios.ver saiu do mcp:read, então a chave de leitura não gera os relatórios que a exigem:
		// funcionários e aniversariantes (que lista clientes e funcionários)
		if res.IsError != (id == "funcionarios" || id == "aniversariantes") {
			t.Fatalf("MCP %s: IsError=%v %s", id, res.IsError, textoMCP(res))
		}
	}
}
